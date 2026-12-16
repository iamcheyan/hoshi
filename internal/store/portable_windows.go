package store

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/iamcheyan/hoshi/internal/fsutil"
	"golang.org/x/sys/windows"
)

// Check existing ancestors before MkdirAll can create files through a link.
func checkStorePath(path string) error {
	for {
		info, err := os.Lstat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return errors.New("symlink in store path")
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}

// Allow deletion to rename the session while withSession pins its directory.
func openStoreDir(path string) (*os.File, error) {
	return openShared(path, windows.GENERIC_READ, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS)
}

func openShared(path string, access, creation, flags uint32) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var sa *windows.SecurityAttributes
	if creation == windows.OPEN_ALWAYS {
		sa, err = fsutil.PrivateAttributes(false)
		if err != nil {
			return nil, err
		}
	}
	h, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, sa, creation, flags|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeSymlink != 0 || info.IsDir() != (flags&windows.FILE_FLAG_BACKUP_SEMANTICS != 0) {
		f.Close()
		if err == nil {
			err = errors.New("unexpected file type: " + path)
		}
		return nil, err
	}
	return f, nil
}

// An open child prevents Windows from renaming a directory, even with
// FILE_SHARE_DELETE. Keep the lock beside the session, including during deletion.
func lockSession(dir *os.File, write bool) (*os.File, error) {
	return lockPath(dir.Name()+".lock", write)
}

func lockPortable(dir *os.File, name string, write bool) (*os.File, error) {
	return lockPath(filepath.Join(dir.Name(), name), write)
}

// Lock the same byte for shared readers and exclusive writers across processes.
// Closing the file releases the lock.
func lockPath(path string, write bool) (*os.File, error) {
	access, creation, flags := uint32(windows.GENERIC_READ), uint32(windows.OPEN_EXISTING), uint32(0)
	if write {
		access |= windows.GENERIC_WRITE
		creation = windows.OPEN_ALWAYS
		flags = windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	f, err := openShared(path, access, creation, 0)
	if !write && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &windows.Overlapped{}); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
