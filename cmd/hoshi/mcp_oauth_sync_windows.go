//go:build windows

package main

// Windows does not support syncing directory handles through os.File.Sync.
func syncMCPOAuthDir(string) error { return nil }
