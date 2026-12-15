//go:build unix

package tabs

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Run a real child executable which starts the full shell and MCP stdio
// shapes: both use Setpgid, and MCP retains stdin until the tab closes it.
func TestTabTreeHelper(t *testing.T) {
	dir := os.Getenv("HOSHI_TREE_HELPER")
	if dir == "" {
		return
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	var children []*exec.Cmd
	for _, kind := range []string{"shell", "mcp"} {
		script := `trap '' TERM HUP; sleep 60 & echo "$!" > "$1"; wait`
		if kind == "mcp" {
			script = `trap '' TERM HUP; sleep 60 & echo "$!" > "$1"; cat >/dev/null; wait`
		}
		cmd := exec.Command("/bin/sh", "-c", script, "sh", filepath.Join(dir, kind+"-grandchild"))
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		stdin, err := cmd.StdinPipe()
		if err != nil {
			panic(err)
		}
		_ = stdin // Deliberately retained, like an MCP stdio connection.
		if err := cmd.Start(); err != nil {
			panic(err)
		}
		children = append(children, cmd)
		if err := os.WriteFile(filepath.Join(dir, kind), []byte(strconv.Itoa(cmd.Process.Pid)), 0600); err != nil {
			panic(err)
		}
	}
	if os.Getenv("HOSHI_TREE_GRACEFUL") == "1" {
		<-signals
		for _, cmd := range children {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			_ = cmd.Wait()
		}
		_ = os.WriteFile(filepath.Join(dir, "cleaned"), []byte("yes"), 0600)
		return
	}
	for {
		time.Sleep(time.Hour)
	}
}

func TestSessionTerminationIndependentProcessGroups(t *testing.T) {
	for _, mode := range []string{"close", "context", "graceful"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			other, err := Start(context.Background(), "/bin/sh", []string{"-c", "sleep 60"}, "", nil, 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			unrelated := exec.Command("sleep", "60")
			if err := unrelated.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = unrelated.Process.Kill(); _ = unrelated.Wait() }()
			env := []string{"HOSHI_TREE_HELPER=" + dir}
			if mode == "graceful" {
				env = append(env, "HOSHI_TREE_GRACEFUL=1")
			}
			s, err := Start(ctx, os.Args[0], []string{"-test.run=^TestTabTreeHelper$"}, "", env, 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var pids []int
			for _, name := range []string{"shell", "shell-grandchild", "mcp", "mcp-grandchild"} {
				deadline := time.Now().Add(5 * time.Second)
				pid := 0
				for time.Now().Before(deadline) {
					data, _ := os.ReadFile(filepath.Join(dir, name))
					pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
					if pid > 1 {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
				if pid <= 1 {
					t.Fatalf("missing PID for %s", name)
				}
				pids = append(pids, pid)
				defer syscall.Kill(pid, syscall.SIGKILL)
			}
			if mode == "context" {
				cancel()
			} else {
				go s.Close()
			}
			select {
			case <-s.Done:
			case <-time.After(5 * time.Second):
				t.Fatal("termination timed out")
			}
			for _, pid := range pids {
				if tabTestProcessRunning(pid) {
					t.Errorf("owned descendant %d survived", pid)
				}
			}
			if mode == "graceful" {
				if _, err := os.Stat(filepath.Join(dir, "cleaned")); err != nil {
					t.Error("tab never got an opportunity to clean its children")
				}
			}
			if err := unrelated.Process.Signal(syscall.Signal(0)); err != nil {
				t.Error("unrelated service killed:", err)
			}
			select {
			case <-other.Done:
				t.Error("other tab killed")
			default:
			}
		})
	}
}
