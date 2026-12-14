//go:build !unix

package main

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"os/exec"
)

func configureMCPProcess(cmd *exec.Cmd)                                {}
func wrapMCPConnection(c mcp.Connection, cmd *exec.Cmd) mcp.Connection { return c }
