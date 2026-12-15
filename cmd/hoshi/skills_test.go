package main

import (
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfiguredSkillsAndDiagnostics(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	agent := filepath.Join(home, "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "")
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(agent, "settings.json"), `{"skills":["extra"],"enableSkillCommands":false}`)
	put(filepath.Join(agent, "extra", "standalone.md"), "---\ndescription: Standalone\n---\nInstructions")
	put(filepath.Join(agent, "extra", "broken.md"), "no frontmatter")
	put(filepath.Join(root, ".pi", "settings.json"), `{"skills":["custom.md"],"enableSkillCommands":true}`)
	put(filepath.Join(root, ".pi", "custom.md"), "---\nname: project\ndescription: Project\n---\nProject instructions")
	skills, diagnostics := scanSkills(root)
	if len(skills) != 1 || skills[0].Name != "standalone" || len(diagnostics) != 1 || skillCommandsEnabled(root) {
		t.Fatalf("untrusted: %+v diagnostics=%v", skills, diagnostics)
	}
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "1")
	skills, diagnostics = scanSkills(root)
	if len(skills) != 2 || !skillCommandsEnabled(root) || len(diagnostics) != 1 {
		t.Fatalf("trusted: %+v diagnostics=%v", skills, diagnostics)
	}
	put(filepath.Join(agent, "extra", "duplicate.md"), "---\nname: project\ndescription: Duplicate\n---\nOther")
	_, diagnostics = scanSkills(root)
	if len(diagnostics) != 2 || !strings.Contains(strings.Join(diagnostics, " "), "duplicate skill") {
		t.Fatalf("diagnostics: %v", diagnostics)
	}
}

func TestSkillExclusionsAndIncludes(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	agent := filepath.Join(home, "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "1")
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(root, ".git"), "")
	put(filepath.Join(agent, "settings.json"), `{"skills":["!skills/**/hidden*", "-skills/blocked", "+skills/blocked/keep", "+skills/group/hidden-keep/SKILL.md"]}`)
	put(filepath.Join(root, ".pi", "settings.json"), `{"skills":["!skills/**/skip*", "+skills/skip/keep"]}`)
	for _, item := range []struct{ base, path, name string }{
		{agent, "skills/visible/SKILL.md", "visible"},
		{agent, "skills/hidden/SKILL.md", "hidden"},
		{agent, "skills/group/hidden-deep/SKILL.md", "hidden-deep"},
		{agent, "skills/group/hidden-keep/SKILL.md", "hidden-keep"},
		{agent, "skills/blocked/keep/SKILL.md", "keep"},
		{agent, "skills/blocked/drop/SKILL.md", "drop"},
		{root, ".pi/skills/skip/keep/SKILL.md", "project-keep"},
		{root, ".pi/skills/skip/drop/SKILL.md", "project-drop"},
	} {
		put(filepath.Join(item.base, item.path), "---\nname: "+item.name+"\ndescription: Example\n---\nBody")
	}
	for _, confined := range []bool{false, true} {
		var skills []skill
		var diagnostics []string
		if confined {
			skills, diagnostics = scanSkillsInRoot(root, root)
		} else {
			skills, diagnostics = scanSkills(root)
		}
		if len(diagnostics) != 0 {
			t.Fatalf("confined=%v diagnostics=%v", confined, diagnostics)
		}
		got := map[string]bool{}
		for _, s := range skills {
			got[s.Name] = true
		}
		want := []string{"project-keep"}
		if !confined {
			want = append(want, "visible", "hidden-keep", "keep")
		}
		if len(got) != len(want) {
			t.Fatalf("confined=%v got=%v want=%v", confined, got, want)
		}
		for _, name := range want {
			if !got[name] {
				t.Fatalf("confined=%v missing %s: %v", confined, name, got)
			}
		}
	}
}

func TestSkillDispatchPreservesReadonly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, "agent"))
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "")
	path := filepath.Join(home, ".agents/skills/demo/SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: demo\ndescription: Demo work\n---\nDo the work."), 0600); err != nil {
		t.Fatal(err)
	}
	backend := &toolCapableTestBackend{}
	a := &app{cfg: store.Settings{Provider: "bedrock", Tools: true, Harness: store.HarnessReadOnly, ReadOutside: true}, session: store.Session{ID: "s", Model: "m"}, backend: backend, out: io.Discard}
	a.dispatch([]terminal.Part{{Text: "ordinary task"}})
	if len(backend.requests) != 1 || !strings.Contains(backend.requests[0].System, "Demo work") || strings.Contains(backend.requests[0].System, "Do the work.") {
		t.Fatalf("unexpected prompt: %+v", backend.requests)
	}
	a.dispatch([]terminal.Part{{Text: "/skill:demo input file"}})
	if len(backend.requests) != 2 || !strings.Contains(backend.requests[1].Text, "Do the work.") || !strings.Contains(backend.requests[1].Text, "input file") || len(backend.requests[1].Tools) != 5 {
		t.Fatalf("unexpected skill request: %+v", backend.requests)
	}
	a.dispatch([]terminal.Part{{Text: "/skill:not-found"}})
	if len(backend.requests) != 2 || !a.requestFailed {
		t.Fatal("unknown skill sent to model")
	}
	a.cfg.ReadOutside = false
	if len(a.availableSkills()) != 0 {
		t.Fatal("outside skill escaped no-read-outside")
	}
}

func TestSkillsDiscoveryTrustAndPrompt(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, "agent"))
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "")
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(home, ".agents/skills/global/SKILL.md"), "---\nname: global\ndescription: Global work\n---\nSECRET BODY")
	put(filepath.Join(root, ".pi/skills/local/SKILL.md"), "---\nname: local\ndescription: Local work\ndisable-model-invocation: true\n---\nLOCAL BODY")
	s := discoverSkills(root)
	if len(s) != 1 || s[0].Name != "global" {
		t.Fatalf("untrusted: %+v", s)
	}
	prompt := skillsPrompt(s)
	if !strings.Contains(prompt, "Global work") || strings.Contains(prompt, "SECRET BODY") {
		t.Fatal(prompt)
	}
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "1")
	s = discoverSkills(root)
	if len(s) != 2 {
		t.Fatalf("trusted: %+v", s)
	}
	if strings.Contains(skillsPrompt(s), "local") {
		t.Fatal("manual skill advertised")
	}
	expanded, ok, err := expandSkillCommand("/skill:local hello world", s)
	if err != nil || !ok || !strings.Contains(expanded, "LOCAL BODY") || !strings.Contains(expanded, "hello world") {
		t.Fatalf("%q %v %v", expanded, ok, err)
	}
	_, ok, err = expandSkillCommand("/skill:missing", s)
	if !ok || err == nil {
		t.Fatal("unknown skill must not reach model")
	}
}
