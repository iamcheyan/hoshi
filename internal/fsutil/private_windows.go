package fsutil

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PrivateAttributes sets the owner and protected DACL at creation, before
// data is written. A permissive parent cannot add inherited grants.
func PrivateAttributes(dir bool) (*windows.SecurityAttributes, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	flags := ""
	if dir {
		flags = "OICI"
	}
	sid := user.User.Sid.String()
	sd, err := windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;" + flags + ";FA;;;" + sid + ")")
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

// MkdirPrivate creates a private leaf directory without rewriting existing ACLs.
func MkdirPrivate(path string) error {
	path = filepath.Clean(path)
	if info, err := os.Lstat(path); err == nil {
		if !info.IsDir() {
			return &os.PathError{Op: "mkdir", Path: path, Err: os.ErrExist}
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sa, err := PrivateAttributes(true)
	if err != nil {
		return err
	}
	if err := windows.CreateDirectory(name, sa); err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			if info, statErr := os.Lstat(path); statErr == nil && info.IsDir() {
				return nil
			}
		}
		return &os.PathError{Op: "mkdir", Path: path, Err: err}
	}
	return nil
}

func CreatePrivate(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	sa, err := PrivateAttributes(false)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ, sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "create", Path: path, Err: err}
	}
	// Filesystems that ignore the requested descriptor cannot store secrets.
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil || !matchesPrivate(sd, sa) {
		windows.CloseHandle(h)
		_ = os.Remove(path)
		if err == nil {
			err = os.ErrPermission
		}
		return nil, &os.PathError{Op: "check private file", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

func PrivateTemp(dir, prefix string) (*os.File, error) {
	return CreatePrivate(filepath.Join(dir, prefix+rand.Text()))
}

// Accept only the protected DACL used for new private files and directories.
// Older caches with inherited permissions must remain unused.
func IsPrivate(path string, info os.FileInfo) bool {
	sa, err := PrivateAttributes(info.IsDir())
	if err != nil {
		return false
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
	return err == nil && matchesPrivate(sd, sa)
}

func matchesPrivate(sd *windows.SECURITY_DESCRIPTOR, sa *windows.SecurityAttributes) bool {
	want := sa.SecurityDescriptor.String()
	return want != "" && sd.String() == want
}
