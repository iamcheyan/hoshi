package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadTabStartupLogTrimsAndCapsOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".startup-test")
	prefix := "startup failed: "
	want := prefix + strings.Repeat("x", (16<<10)-len(" \n")-len(prefix)-1)
	if err := os.WriteFile(path, []byte(" \n"+want+"\nignored"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := readTabStartupLog(path); got != want {
		t.Fatalf("expected trimmed first 16 KiB (detail length %d), got length %d", len(want), len(got))
	}
}

func TestReadTabStartupLogMissing(t *testing.T) {
	if got := readTabStartupLog(filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Fatalf("missing log returned %q", got)
	}
}

func TestTabStartupLogCleanupWhileWriterIsOpen(t *testing.T) {
	dir := t.TempDir()
	file, cleanup, err := newTabStartupLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	cleanup()
	if !strings.HasPrefix(filepath.Base(file.Name()), ".startup-") || filepath.Dir(file.Name()) != dir {
		t.Fatalf("unexpected capture path: %s", file.Name())
	}
	if _, err := file.WriteString("detached owner output"); err != nil {
		t.Fatalf("cleanup broke the open writer: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file.Name()); !os.IsNotExist(err) {
		t.Fatalf("capture remains after cleanup and writer close: %v", err)
	}
}
