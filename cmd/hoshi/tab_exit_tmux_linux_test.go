//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTabComposerEOFExitsHost exercises the actual host, child PTY and tmux.
// A separate server socket and HOME ensure that no existing session is touched.
func TestTabComposerEOFExitsHost(t *testing.T) {
	for _, action := range []string{"ctrl-d", "quit"} {
		t.Run(action, func(t *testing.T) { testTabExitHost(t, action) })
	}
}

func testTabExitHost(t *testing.T, action string) {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux unavailable")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "hoshi")
	build := exec.Command("go", "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	home := filepath.Join(dir, "home")
	config := filepath.Join(home, ".config", "hoshi")
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "config.toml"), []byte("[chat]\nprovider=\"openai\"\n[openai]\nendpoint=\"http://127.0.0.1:9/v1/chat/completions\"\nmodel_id=\"fixture\"\n[ui]\nlanguage=\"en\"\nfullscreen=true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "tmux.sock")
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"), "TERM=xterm-256color"}
	run := func(args ...string) ([]byte, error) {
		c := exec.Command(tmux, append([]string{"-S", socket}, args...)...)
		c.Env = env
		return c.CombinedOutput()
	}
	defer run("kill-server")
	if out, err := run("-f", "/dev/null", "new-session", "-d", "-x", "100", "-y", "30", "-c", dir, binary); err != nil {
		t.Fatalf("start: %v: %s", err, out)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		out, err := run("capture-pane", "-p")
		if err != nil {
			t.Fatalf("host exited during startup: %v: %s", err, out)
		}
		if strings.Contains(string(out), "fixture") && strings.Contains(string(out), "Main") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("host did not become ready: %s", out)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if out, err := run("send-keys", "C-d"); err != nil {
		t.Fatalf("normal Ctrl+D: %v: %s", err, out)
	}
	time.Sleep(300 * time.Millisecond)
	if out, err := run("capture-pane", "-p"); err != nil || !strings.Contains(string(out), "fixture") {
		t.Fatalf("normal Ctrl+D exited the child: %v: %s", err, out)
	}
	if out, err := run("send-keys", "i"); err != nil {
		t.Fatalf("insert: %v: %s", err, out)
	}
	time.Sleep(150 * time.Millisecond)
	if action == "quit" {
		if out, err := run("send-keys", "-l", "/quit"); err != nil {
			t.Fatalf("type quit: %v: %s", err, out)
		}
	}
	key := "C-d"
	if action == "quit" {
		key = "Enter"
	}
	if out, err := run("send-keys", key); err != nil {
		t.Fatalf("%s: %v: %s", action, err, out)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := run("list-panes"); err != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	out, _ := run("capture-pane", "-p")
	t.Fatalf("host remained alive after composer %s; screen:\n%s", action, out)
}
