package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfinedSkillScanSkipsOutsideBeforeDedup(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	agent := filepath.Join(home, "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "1")
	put := func(path, description string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("---\nname: demo\ndescription: "+description+"\n---\nbody"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(agent, "skills", "demo", "SKILL.md"), "OUTSIDE SECRET")
	put(filepath.Join(workspace, ".pi", "skills", "demo", "SKILL.md"), "inside")
	skills, diagnostics := scanSkillsInRoot(workspace, workspace)
	if len(skills) != 1 || skills[0].Description != "inside" || strings.Contains(strings.Join(diagnostics, " "), "OUTSIDE SECRET") {
		t.Fatalf("skills=%+v diagnostics=%v", skills, diagnostics)
	}
}

func TestConfinedSkillScanRejectsSymlinkedAncestor(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, "agent"))
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "1")
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "skills", "demo"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "skills", "demo", "SKILL.md"), []byte("---\nname: demo\ndescription: OUTSIDE SECRET\n---\nbody"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(workspace, ".pi")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	skills, diagnostics := scanSkillsInRoot(workspace, workspace)
	if len(skills) != 0 || strings.Contains(strings.Join(diagnostics, " "), "OUTSIDE SECRET") {
		t.Fatalf("skills=%+v diagnostics=%v", skills, diagnostics)
	}
}

func TestSkillExactExclusion(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	agent := filepath.Join(home, "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("HOSHI_TRUST_PROJECT_SKILLS", "1")
	for _, name := range []string{"keep", "drop"} {
		path := filepath.Join(workspace, ".pi", "skills", name, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("---\nname: "+name+"\ndescription: test\n---\nbody"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	settings, _ := json.Marshal(skillSettings{Skills: []string{"-skills/drop", "!skills/**/SKILL.md"}})
	if err := os.WriteFile(filepath.Join(workspace, ".pi", "settings.json"), settings, 0600); err != nil {
		t.Fatal(err)
	}
	skills, diagnostics := scanSkillsInRoot(workspace, workspace)
	if len(skills) != 0 || len(diagnostics) != 0 {
		t.Fatalf("skills=%+v diagnostics=%v", skills, diagnostics)
	}
}
