//go:build unix

package main

import (
	"os/exec"
	"sync"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func configureMCPProcess(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func wrapMCPConnection(c mcp.Connection, cmd *exec.Cmd) mcp.Connection {
	return &mcpGroupConnection{Connection: c, cmd: cmd}
}

type mcpGroupConnection struct {
	mcp.Connection
	cmd  *exec.Cmd
	once sync.Once
	err  error
}

func (c *mcpGroupConnection) Close() error {
	c.once.Do(func() {
		// Close stdin and reap the leader first; then terminate any surviving descendants.
		c.err = c.Connection.Close()
		if c.cmd.Process != nil {
			_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
		}
	})
	return c.err
}
