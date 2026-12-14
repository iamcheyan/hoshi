//go:build !windows

package main

import "os"

func syncMCPOAuthDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
