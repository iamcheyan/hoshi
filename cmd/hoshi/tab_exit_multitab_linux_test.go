//go:build linux

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTabExitKeepsOtherActiveRequest(t *testing.T) {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux unavailable")
	}
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	work := filepath.Join(dir, "work")
	if err := os.MkdirAll(filepath.Join(home, ".config", "hoshi"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	canceled := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			canceled <- struct{}{}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"fixture-survived\"},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	defer close(release)
	config := fmt.Sprintf("[chat]\nprovider=\"openai\"\n[openai]\nendpoint=%q\nmodel_id=\"fixture\"\n[ui]\nlanguage=\"en\"\nfullscreen=true\n", server.URL+"/v1/chat/completions")
	if err := os.WriteFile(filepath.Join(home, ".config", "hoshi", "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"), "TERM=xterm-256color", "GIT_CONFIG_NOSYSTEM=1"}
	git := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = work
		c.Env = env
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "test")
	binary := filepath.Join(dir, "hoshi")
	build := exec.Command("go", "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	socket := filepath.Join(dir, "socket")
	run := func(args ...string) ([]byte, error) {
		c := exec.Command(tmux, append([]string{"-S", socket}, args...)...)
		c.Env = env
		return c.CombinedOutput()
	}
	defer run("kill-server")
	if out, err := run("-f", "/dev/null", "new-session", "-d", "-x", "100", "-y", "30", "-c", work, binary); err != nil {
		t.Fatalf("start: %v %s", err, out)
	}
	wait := func(label string, pred func(string) bool) {
		t.Helper()
		end := time.Now().Add(15 * time.Second)
		for time.Now().Before(end) {
			out, err := run("capture-pane", "-p")
			if err != nil {
				t.Fatalf("%s: host exited: %s", label, out)
			}
			if pred(string(out)) {
				return
			}
			time.Sleep(80 * time.Millisecond)
		}
		out, _ := run("capture-pane", "-p")
		t.Fatalf("%s timed out: %s", label, out)
	}
	send := func(args ...string) {
		t.Helper()
		if out, err := run(append([]string{"send-keys"}, args...)...); err != nil {
			t.Fatalf("send: %v %s", err, out)
		}
	}
	wait("main ready", func(s string) bool { return strings.Contains(s, "fixture") })
	send("M-n")
	wait("new tab ready", func(s string) bool {
		return strings.Contains(s, "Main") && strings.Contains(s, "New") && strings.Contains(s, "fixture")
	})
	send("M-Left")
	time.Sleep(300 * time.Millisecond)
	send("i")
	send("-l", "test request")
	send("Enter")
	select {
	case <-started:
	case <-time.After(8 * time.Second):
		t.Fatal("fixture did not receive request")
	}
	send("M-Right")
	time.Sleep(300 * time.Millisecond)
	send("i")
	send("-l", "/quit")
	send("Enter")
	wait("other tab selected", func(s string) bool { return strings.Contains(s, "Main") && !strings.Contains(s, " New ") })
	select {
	case <-canceled:
		t.Fatal("surviving tab request canceled")
	default:
	}
	release <- struct{}{}
	wait("response", func(s string) bool { return strings.Contains(s, "fixture-survived") })
}
