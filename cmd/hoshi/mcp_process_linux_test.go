//go:build linux

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestMCPProcessGroupCleanup(t *testing.T) {
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	cfg := map[string]any{"mcpServers": map[string]any{"test": map[string]any{"command": "/bin/sh", "args": []string{"-c", `sleep 60 & echo $! > "$1"; exec "$2" -test.run=^TestMCPHelper$`, "sh", pidfile, os.Args[0]}, "env": map[string]string{"HOSHI_MCP_TEST_HELPER": "1"}}}}
	b, _ := json.Marshal(cfg)
	path := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	var issues []error
	m := loadMCP(context.Background(), path, dir, func(e error) { issues = append(issues, e) })
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	data, err := os.ReadFile(pidfile)
	if err != nil {
		m.Close()
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		m.Close()
		t.Fatal(err)
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	m.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		status, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
		if os.IsNotExist(err) || (err == nil && strings.Contains(string(status), ") Z ")) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("MCP descendant survived shutdown")
}
