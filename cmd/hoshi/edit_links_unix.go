//go:build !windows

package main

import (
	"os"
	"syscall"
)

func editHasHardLinks(_ *os.File, info os.FileInfo) (bool, error) {
	if info == nil {
		return false, nil
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink > 1, nil
}
