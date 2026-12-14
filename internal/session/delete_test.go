//go:build linux || darwin

package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeleteExactWaitsForWriter(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "one.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"session\",\"id\":\"test\"}\n{\"type\":\"custom\",\"customType\":\"hoshi:session\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fileWrites.Lock()
	done := make(chan error, 1)
	go func() { done <- DeleteExact(root, path, "test", "hoshi:session") }()
	select {
	case err := <-done:
		fileWrites.Unlock()
		t.Fatalf("delete bypassed writer lock: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	fileWrites.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
