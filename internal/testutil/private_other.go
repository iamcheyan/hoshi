//go:build !windows

package testutil

import (
	"os"
	"testing"
)

func RequirePrivate(t testing.TB, path string, dir bool) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	want := os.FileMode(0600)
	if dir {
		want = 0700
	}
	if info.IsDir() != dir || info.Mode().Perm() != want {
		t.Fatalf("%s: mode %v, want %o", path, info.Mode(), want)
	}
}

func UnchangedPermissions(t testing.TB, path string) func() {
	t.Helper()
	mode := func() os.FileMode {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	before := mode()
	return func() {
		t.Helper()
		if mode() != before {
			t.Fatalf("permissions changed for %s", path)
		}
	}
}
