package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

// CacheDir isolates os.UserCacheDir on Linux, Windows and macOS.
func CacheDir(t testing.TB) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", base)
	t.Setenv("LOCALAPPDATA", base)
	t.Setenv("HOME", base)
	dir, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(base, dir)
	if err != nil || !filepath.IsLocal(rel) {
		t.Fatal("cache directory is outside the test root")
	}
	return dir
}
