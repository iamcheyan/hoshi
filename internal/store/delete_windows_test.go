//go:build windows

package store

import (
	"os"
	"path/filepath"
	"testing"

	pisession "github.com/iamcheyan/hoshi/internal/session"
)

func TestDeleteExactWindowsSelection(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	root := t.TempDir()
	path := filepath.Join(root, "one.jsonl")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	m, err := pisession.CreateAt(path, cwd, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.AppendCustom(piOwnerType, nil); err != nil {
		t.Fatal(err)
	}
	if err = m.SaveEmpty(); err != nil {
		t.Fatal(err)
	}
	s := Store{Enabled: true, PiDir: root}
	if err = s.DeleteExact(Session{ID: "wrong", ListPath: path}); err == nil {
		t.Fatal("accepted wrong ID")
	}
	if err = s.DeleteExact(Session{ID: m.ID(), ListPath: path}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file remains: %v", err)
	}
	if _, err = m.AppendCustom("after-delete", nil); err == nil {
		t.Fatal("stale writer succeeded")
	}
}
