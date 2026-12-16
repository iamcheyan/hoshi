//go:build !linux && !darwin && !windows

package store

import (
	"errors"
	"os"
	"path/filepath"
)

func checkStorePath(string) error { return nil }

func openStoreDir(p string) (*os.File, error) { return os.Open(p) }

func lockSession(dir *os.File, write bool) (*os.File, error) {
	return lockPortable(dir, ".lock", write)
}
func lockPortable(dir *os.File, name string, write bool) (*os.File, error) {
	p := filepath.Join(dir.Name(), name)
	if !write {
		f, err := os.Open(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return f, err
	}
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	return f, nil
}
