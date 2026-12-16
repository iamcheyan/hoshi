//go:build !linux && !darwin

package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/iamcheyan/hoshi/internal/fsutil"
)

const (
	storeRead = iota
	storeWriteAppend
)

func openDirectory(path string, create bool) (*os.File, error) {
	if path == "" {
		return nil, errors.New("missing directory path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := checkStorePath(abs); err != nil {
		return nil, err
	}
	if create {
		if err := fsutil.MkdirPrivate(abs); err != nil {
			return nil, err
		}
	}
	return openStoreDir(abs)
}
func childDirectory(parent *os.File, name string, create bool) (*os.File, error) {
	p := filepath.Join(parent.Name(), name)
	if create {
		if err := fsutil.MkdirPrivate(p); err != nil {
			return nil, err
		}
	}
	return openStoreDir(p)
}
func privateDirectory(dir *os.File) error { return dir.Chmod(0700) }
func (s Store) openRoot(write bool) (*os.File, error) {
	if !s.Enabled {
		return nil, errors.New("history is disabled")
	}
	if err := requireDedicatedRoot(s); err != nil {
		return nil, err
	}
	d, err := openDirectory(s.Root, write)
	if err != nil {
		return nil, err
	}
	if write {
		if err := privateDirectory(d); err != nil {
			d.Close()
			return nil, err
		}
	}
	return d, nil
}
func openRegular(dir *os.File, name string, mode int) (*os.File, error) {
	p := filepath.Join(dir.Name(), name)
	if err := regularAt(dir, name); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		// A new append log starts empty. Use the private create path even when
		// an existing session directory has permissive inherited permissions.
		if mode == storeWriteAppend {
			return fsutil.CreatePrivate(p)
		}
	}
	flags := os.O_RDONLY
	if mode == storeWriteAppend {
		flags = os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(p, flags, 0600)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !st.Mode().IsRegular() {
		f.Close()
		return nil, errors.New(name + " is not a regular file")
	}
	return f, nil
}
func regularAt(dir *os.File, name string) error {
	st, err := os.Lstat(filepath.Join(dir.Name(), name))
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New(name + " is not a regular file")
	}
	return nil
}
func removeAt(dir *os.File, name string) error { return os.Remove(filepath.Join(dir.Name(), name)) }
func writeExclusive(dir *os.File, name string, data []byte) error {
	p := filepath.Join(dir.Name(), name)
	f, err := fsutil.CreatePrivate(p)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	return errors.Join(werr, serr, cerr)
}
func atomicWrite(dir *os.File, name string, data []byte) error {
	if err := regularAt(dir, name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp := "." + name + ".tmp"
	for i := 0; i < 8; i++ {
		tmp = "." + name + "." + randomText() + ".tmp"
		if err := writeExclusive(dir, tmp, data); err == nil {
			err = fsutil.Replace(filepath.Join(dir.Name(), tmp), filepath.Join(dir.Name(), name))
			if err != nil {
				_ = removeAt(dir, tmp)
			}
			return err
		}
	}
	return errors.New("could not create temporary file")
}
func randomText() string { var b [8]byte; _, _ = rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func renameChild(root *os.File, from, to string) error {
	return os.Rename(filepath.Join(root.Name(), from), filepath.Join(root.Name(), to))
}
func removeTree(parent *os.File, name string) error {
	return os.RemoveAll(filepath.Join(parent.Name(), name))
}
