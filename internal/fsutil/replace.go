// Package fsutil provides cross-platform filesystem operations.
package fsutil

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"
)

// Replace publishes a closed temporary file. On Windows, a short-lived open
// handle can prevent replacement even when the writer holds its own lock.
func Replace(temp, target string) error {
	const (
		accessDenied     = syscall.Errno(5)
		sharingViolation = syscall.Errno(32)
	)
	for delay := time.Millisecond; ; delay *= 2 {
		err := os.Rename(temp, target)
		if runtime.GOOS != "windows" || delay > 256*time.Millisecond || (!errors.Is(err, accessDenied) && !errors.Is(err, sharingViolation)) {
			return err
		}
		time.Sleep(delay)
	}
}
