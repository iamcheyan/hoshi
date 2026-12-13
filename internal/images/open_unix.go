//go:build linux || darwin

package images

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

func openImageFile(name string) (*os.File, error) {
	fd, err := unix.Open(name, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("could not read image file")
	}
	return os.NewFile(uintptr(fd), name), nil
}
