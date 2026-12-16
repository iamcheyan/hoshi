//go:build !windows

package startupdiag

import "os"

func mkdirPrivate(path string) error { return os.Mkdir(path, 0700) }
