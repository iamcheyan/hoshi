package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNormalizeTabArgsPreservesValues(t *testing.T) {
	cwd := t.TempDir()
	for _, args := range [][]string{
		{"--system-prompt", "--config=literal"},
		{"--system-prompt", "--"},
		{"--", "--config=literal"},
		{"--config=", "--session-dir="},
		{"--stream=false", "--config", filepath.Join(cwd, "settings.json")},
	} {
		got, err := normalizeTabArgs(args, cwd)
		if err != nil || !slices.Equal(got, args) {
			t.Errorf("normalizeTabArgs(%q) = %q, %v", args, got, err)
		}
	}
}

func TestNormalizeTabArgsErrors(t *testing.T) {
	cwd := t.TempDir()
	for _, args := range [][]string{{"--config"}, {"--session-dir"}, {"--append-system-prompt", "."}} {
		if _, err := normalizeTabArgs(args, cwd); err == nil {
			t.Errorf("expected error for %q", args)
		}
	}
}

func TestNormalizeTabArgs(t *testing.T) {
	cwd := t.TempDir()
	file := filepath.Join(cwd, "prompt file")
	if err := os.WriteFile(file, []byte("instructions"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--config", "settings.json", "-session-dir=history", "--append-system-prompt=prompt file", "--append-system-prompt", "literal text", "--"}
	original := slices.Clone(args)
	got, err := normalizeTabArgs(args, cwd)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--config", filepath.Join(cwd, "settings.json"), "-session-dir=" + filepath.Join(cwd, "history"), "--append-system-prompt=" + file, "--append-system-prompt", "literal text"}
	if !slices.Equal(got, want) || !slices.Equal(args, original) {
		t.Fatalf("got %q, want %q; input now %q", got, want, args)
	}
}
