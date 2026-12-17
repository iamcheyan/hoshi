//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

func configureShellCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		group, err := os.FindProcess(-cmd.Process.Pid)
		if err != nil {
			return err
		}
		return group.Kill()
	}
}
