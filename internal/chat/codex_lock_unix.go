//go:build !windows

package chat

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

func codexLockFile(f *os.File) error {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}
func codexUnlockFile(f *os.File) { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN) }
