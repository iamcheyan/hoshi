package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillExplicitLoadConfinedAfterSymlinkSwap(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	path := filepath.Join(root, "skill", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte("---\nname: demo\ndescription: demo\n---\nINSIDE")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	s, _, err := readSkill(path)
	if err != nil {
		t.Fatal(err)
	}
	expanded, _, err := expandSkillCommandInRoot("/skill:demo", []skill{s}, root)
	if err != nil || !strings.Contains(expanded, "INSIDE") {
		t.Fatalf("inside: %q %v", expanded, err)
	}
	target := filepath.Join(outside, "SKILL.md")
	if err := os.WriteFile(target, []byte("---\nname: demo\ndescription: demo\n---\nOUTSIDE SECRET"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	expanded, matched, err := expandSkillCommandInRoot("/skill:demo", []skill{s}, root)
	if !matched || err == nil || strings.Contains(expanded, "OUTSIDE SECRET") {
		t.Fatalf("symlink escaped: %q %v", expanded, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	expanded, matched, err = expandSkillCommandInRoot("/skill:demo", []skill{s}, root)
	if !matched || err == nil || strings.Contains(expanded, "OUTSIDE SECRET") {
		t.Fatalf("directory symlink escaped: %q %v", expanded, err)
	}
}
