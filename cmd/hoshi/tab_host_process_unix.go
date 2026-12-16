//go:build !windows

package main

import "os/exec"

func detachTabHostProcess(cmd *exec.Cmd) { detachWebServiceProcess(cmd) }
