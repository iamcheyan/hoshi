// Package testutil provides shared filesystem test helpers.
package testutil

import (
	"errors"
	"runtime"
	"syscall"
	"testing"
)

// CheckSymlink skips only when Windows denies symlink creation privilege.
func CheckSymlink(t testing.TB, err error) {
	t.Helper()
	const privilegeNotHeld = syscall.Errno(1314)
	if runtime.GOOS == "windows" && errors.Is(err, privilegeNotHeld) {
		t.Skip("symlink creation privilege unavailable")
	}
	if err != nil {
		t.Fatal(err)
	}
}
