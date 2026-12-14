//go:build windows

package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeleteExactWindows(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "session.jsonl")
	data := []byte("{\"type\":\"session\",\"id\":\"one\"}\n{\"type\":\"custom\",\"customType\":\"hoshi:session\"}\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ root, path, id, owner string }{
		{root, path, "wrong", "hoshi:session"},
		{root, path, "one", "other"},
		{t.TempDir(), path, "one", "hoshi:session"},
	} {
		if err := DeleteExact(tc.root, tc.path, tc.id, tc.owner); err == nil {
			t.Fatal("accepted invalid selection")
		}
	}
	parentLink := filepath.Join(t.TempDir(), "linked-root")
	if err := os.Symlink(root, parentLink); err == nil {
		if err := DeleteExact(parentLink, filepath.Join(parentLink, "session.jsonl"), "one", "hoshi:session"); err == nil {
			t.Fatal("accepted symbolic link in root")
		}
	}
	link := filepath.Join(root, "link.jsonl")
	if err := os.Symlink(path, link); err == nil {
		if err := DeleteExact(root, link, "one", "hoshi:session"); err == nil {
			t.Fatal("accepted symbolic link")
		}
	}
	hard := filepath.Join(root, "hard.jsonl")
	if err := os.Link(path, hard); err == nil {
		if err := DeleteExact(root, path, "one", "hoshi:session"); err == nil {
			t.Fatal("accepted hard link")
		}
		if err := os.Remove(hard); err != nil {
			t.Fatal(err)
		}
	}
	fileWrites.Lock()
	done := make(chan error, 1)
	go func() { done <- DeleteExact(root, path, "one", "hoshi:session") }()
	select {
	case err := <-done:
		fileWrites.Unlock()
		t.Fatalf("bypassed writer lock: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	fileWrites.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file remains: %v", err)
	}
}
