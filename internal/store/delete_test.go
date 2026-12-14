//go:build linux || darwin

package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pisession "github.com/iamcheyan/hoshi/internal/session"
)

func TestDeleteExactLegacyCleanupFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	history := Store{Enabled: true, Root: filepath.Join(t.TempDir(), "history")}
	session := history.New("target", "model")
	if err := history.State(&session); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(history.Root, session.ID, "blocked")
	if err := os.Mkdir(blocked, 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		matches, _ := filepath.Glob(filepath.Join(history.Root, ".deleted-*", "blocked"))
		for _, path := range matches {
			_ = os.Chmod(path, 0700)
		}
	})
	err := history.DeleteExact(session)
	var warning *DeleteCacheError
	if !errors.As(err, &warning) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected partial success wrapping permission error, got %v", err)
	}
	if !strings.Contains(err.Error(), "session directory cleanup failed") {
		t.Fatalf("unexpected warning: %v", err)
	}
	if _, err := os.Stat(filepath.Join(history.Root, session.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session still in namespace: %v", err)
	}
	matches, err := filepath.Glob(filepath.Join(history.Root, ".deleted-*", "blocked"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected retained directory for cleanup: %v, %v", matches, err)
	}
}

func TestDeleteExactCacheCleanupFailure(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	history := Store{Enabled: true, PiDir: t.TempDir()}
	session := history.New("target", "model")
	if err := history.State(&session); err != nil {
		t.Fatal(err)
	}
	if err := session.Pi.SaveEmpty(); err != nil {
		t.Fatal(err)
	}
	path := session.Pi.Path()
	cache := resumeCachePath(path)
	if err := os.Mkdir(cache, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "block"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	err := history.DeleteExact(session)
	var warning *DeleteCacheError
	if !errors.As(err, &warning) {
		t.Fatalf("expected partial success, got %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session not deleted: %v", err)
	}
}

func TestDeleteExactPiSelection(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := t.TempDir()
	s := Store{Enabled: true, PiDir: root}
	makeSession := func(path, id string, owned bool) *pisession.Manager {
		t.Helper()
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		m, err := pisession.CreateAt(path, cwd, root)
		if err != nil {
			t.Fatal(err)
		}
		// CreateAt generates the header; use its actual ID for the selection.
		_ = id
		if owned {
			if _, err = m.AppendCustom(piOwnerType, nil); err != nil {
				t.Fatal(err)
			}
		}
		if err = m.SaveEmpty(); err != nil {
			t.Fatal(err)
		}
		return m
	}
	first := makeSession(filepath.Join(root, "one.jsonl"), "", true)
	data, err := os.ReadFile(first.Path())
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(root, "two.jsonl")
	if err = os.WriteFile(second, data, 0600); err != nil {
		t.Fatal(err)
	}
	external := makeSession(filepath.Join(root, "external.jsonl"), "", false)
	if _, ok := ResumeProjection(first.Path()); !ok {
		t.Fatal("cache projection failed")
	}
	cache := resumeCachePath(first.Path())
	if _, err := os.Stat(cache); err != nil {
		t.Fatal(err)
	}
	for _, sel := range []Session{
		{ID: first.ID(), ListPath: filepath.Join(t.TempDir(), "outside.jsonl")},
		{ID: "wrong", ListPath: first.Path()},
		{ID: external.ID(), ListPath: external.Path()},
	} {
		if err := s.DeleteExact(sel); err == nil {
			t.Fatalf("accepted unsafe selection %+v", sel)
		}
	}
	link := filepath.Join(root, "link.jsonl")
	if err := os.Symlink(first.Path(), link); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteExact(Session{ID: first.ID(), ListPath: link}); err == nil {
		t.Fatal("accepted symlink")
	}
	if err := s.Delete(first.ID()); err == nil {
		t.Fatal("prefix deletion accepted duplicate IDs")
	}
	if err := s.DeleteExact(Session{ID: first.ID(), ListPath: first.Path()}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first.Path()); !os.IsNotExist(err) {
		t.Fatalf("selected file still exists: %v", err)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("cache still exists: %v", err)
	}
	if _, err := os.Stat(second); err != nil {
		t.Fatalf("duplicate ID removed: %v", err)
	}
	if _, err := first.AppendCustom("after-delete", nil); err == nil {
		t.Fatal("stale writer succeeded")
	}
}
