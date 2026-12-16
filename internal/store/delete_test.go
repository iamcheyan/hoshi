//go:build linux || darwin

package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
