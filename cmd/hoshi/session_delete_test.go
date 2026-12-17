package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/testutil"
)

func TestDeleteSelectedPiPath(t *testing.T) {
	chdirProject(t)
	dir := t.TempDir()
	history := store.Store{PiDir: dir, Enabled: true}
	s := newScopedPiSession(t, history)
	original := s.Pi.Path()
	data, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	duplicate := filepath.Join(dir, "duplicate.jsonl")
	if err := os.WriteFile(duplicate, data, 0600); err != nil {
		t.Fatal(err)
	}
	a := &app{history: history}
	selected := store.Session{ID: s.ID, ListPath: duplicate}
	if _, ok := store.ResumeProjection(duplicate); !ok {
		t.Fatal("cache projection failed")
	}
	if err := a.deleteSelectedSession(selected); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(duplicate); !os.IsNotExist(err) {
		t.Fatalf("selected file remains: %v", err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("other file removed: %v", err)
	}
	if _, ok := store.ResumeProjection(duplicate); ok {
		t.Fatal("deleted session still resolves from cache")
	}
	if err := a.deleteSelectedSession(selected); err == nil {
		t.Fatal("missing file should fail")
	}
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	if err := os.WriteFile(outside, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.deleteSelectedSession(store.Session{ID: s.ID, ListPath: outside}); err == nil {
		t.Fatal("outside file accepted")
	}
	if err := a.deleteSelectedSession(store.Session{ID: s.ID, ListPath: original, ExternalPi: true}); err == nil {
		t.Fatal("external Pi accepted")
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteCurrentSessionCacheWarning(t *testing.T) {
	cwd := chdirProject(t)
	cacheRoot := testutil.CacheDir(t)
	history := store.Store{PiDir: t.TempDir(), Enabled: true}
	s := newScopedPiSession(t, history)
	path := s.Pi.Path()
	sum := sha256.Sum256([]byte(path))
	cache := filepath.Join(cacheRoot, "hoshi", "resume-v1", hex.EncodeToString(sum[:])+".json")
	if _, ok := store.ResumeProjection(path); !ok {
		t.Fatal("projection failed")
	}
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cache, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "block"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	s.Cwd = cwd
	var out bytes.Buffer
	a := &app{history: history, session: s, out: &out}
	a.command("/delete " + s.ID)
	if a.session.ID == s.ID || a.session.ID == "" || !strings.Contains(out.String(), "cache cleanup failed") {
		t.Fatalf("partial success not handled: session %q, output %q", a.session.ID, out.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("session not deleted: %v", err)
	}
}

func TestDeleteCurrentSessionCreatesNew(t *testing.T) {
	cwd := chdirProject(t)
	history := store.Store{Root: filepath.Join(t.TempDir(), "history"), Enabled: true}
	s := newScopedSession(t, history, "current", cwd)
	var out bytes.Buffer
	a := &app{history: history, session: s, out: &out}
	a.command("/delete " + s.ID)
	if a.session.ID == s.ID || a.session.ID == "" {
		t.Fatalf("current session not replaced: %q; output %s", a.session.ID, out.String())
	}
	if _, err := history.Load(s.ID); err == nil {
		t.Fatal("old session still exists")
	}
}
