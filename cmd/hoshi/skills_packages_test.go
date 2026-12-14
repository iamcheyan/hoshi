package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillManagedPackageCaches(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"npm/node_modules/@scope/tools", "git/github.com/org/repo"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Join(path, "skills", "demo"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "package.json"), []byte(`{"version":"1.2.3","scripts":{"preinstall":"exit 1"}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "skills", "demo", "SKILL.md"), []byte("---\ndescription: demo\n---\nbody\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []string{"npm:@scope/tools@1.2.3", "git:github.com/org/repo@main", "https://github.com/org/repo.git@main"} {
		raw, _ := json.Marshal(source)
		roots, warnings := skillPackageRoots(dir, "", []json.RawMessage{raw})
		if len(roots) != 1 || len(warnings) != 0 {
			t.Fatalf("%s: roots=%v warnings=%v", source, roots, warnings)
		}
	}
	for _, source := range []string{"npm:@scope/tools@2.0.0", "npm:../../escape", "git:github.com/../escape", "npm:missing"} {
		raw, _ := json.Marshal(source)
		roots, warnings := skillPackageRoots(dir, "", []json.RawMessage{raw})
		if len(roots) != 0 || len(warnings) == 0 {
			t.Fatalf("%s: roots=%v warnings=%v", source, roots, warnings)
		}
	}
	// Even a valid cached package outside the workspace is not exposed in confined mode.
	raw, _ := json.Marshal("npm:@scope/tools@1.2.3")
	roots, _ := skillPackageRoots(dir, t.TempDir(), []json.RawMessage{raw})
	if len(roots) != 0 {
		t.Fatalf("outside workspace: %v", roots)
	}
}
func TestSkillLocalPackagesAndWarnings(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	agent := filepath.Join(home, "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "1")
	put := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(agent, "settings.json"), `{"packages":[{"source":"./pkg","skills":["!custom/drop"]},"npm:missing"]}`)
	put(filepath.Join(agent, "pkg/package.json"), `{"pi":{"skills":["custom"]}}`)
	put(filepath.Join(agent, "pkg/custom/keep/SKILL.md"), "---\nname: Bad_Name\ndescription: Works\n---\nBody")
	put(filepath.Join(agent, "pkg/custom/drop/SKILL.md"), "---\nname: drop\ndescription: Works\n---\nBody")
	put(filepath.Join(project, ".pi/settings.json"), `{"packages":["./local"]}`)
	put(filepath.Join(project, ".pi/local/skills/project/SKILL.md"), "---\nname: project\ndescription: Works\n---\nBody")
	got, warnings := scanSkills(project)
	if len(got) != 2 || got[0].Name != "Bad_Name" || got[1].Name != "project" || len(warnings) != 2 || !strings.Contains(strings.Join(warnings, " "), "invalid skill name") {
		t.Fatalf("skills=%+v warnings=%v", got, warnings)
	}
	got, warnings = scanSkillsInRoot(project, project)
	if len(got) != 1 || got[0].Name != "project" {
		t.Fatalf("confined skills=%+v warnings=%v", got, warnings)
	}
}
