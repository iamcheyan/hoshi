//go:build !windows

package fsutil

import "os"

func MkdirPrivate(path string) error { return os.MkdirAll(path, 0700) }
func CreatePrivate(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
}
func PrivateTemp(dir, prefix string) (*os.File, error) { return os.CreateTemp(dir, prefix+"*") }

func IsPrivate(_ string, info os.FileInfo) bool { return info.Mode().Perm()&0077 == 0 }
