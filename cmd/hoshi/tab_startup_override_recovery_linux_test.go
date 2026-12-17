//go:build linux

package main

import (
	"encoding/json"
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

// This exercises a real host and child PTY, with no inherited user credentials.
func TestTabRecoveryDoesNotReplayStartupModelFlags(t *testing.T) {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux unavailable")
	}
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	work := filepath.Join(dir, "work")
	config := filepath.Join(home, ".config", "hoshi")
	for _, p := range []string{config, work} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	type hit struct{ backend, model string }
	hits := make(chan hit, 20)
	fixture := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" {
				http.NotFound(w, r)
				return
			}
			var req struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			hits <- hit{name, req.Model}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"fixture-ok\"},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		}))
	}
	a, b := fixture("A"), fixture("B")
	defer a.Close()
	defer b.Close()
	cfg := fmt.Sprintf("[chat]\nprovider=\"openai\"\n[openai]\nendpoint=%q\nmodel_id=\"model-b\"\n[ui]\nlanguage=\"en\"\nfullscreen=true\n", b.URL+"/v1/chat/completions")
	if err := os.WriteFile(filepath.Join(config, "config.toml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"), "TERM=xterm-256color", "GIT_CONFIG_NOSYSTEM=1"}
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = work
		c.Env = env
		if out, e := c.CombinedOutput(); e != nil {
			t.Fatalf("git: %v %s", e, out)
		}
	}
	git("init", "-q")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "test")
	binary := filepath.Join(dir, "hoshi")
	build := exec.Command("go", "build", "-o", binary, ".")
	if out, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build: %v %s", e, out)
	}
	// A separate user invocation must honor fresh explicit overrides.
	control := exec.Command(binary, "--provider", "openai", "--endpoint", b.URL+"/v1/chat/completions", "--model", "explicit-b", "-p", "control")
	control.Dir, control.Env = work, env
	if out, err := control.CombinedOutput(); err != nil {
		t.Fatalf("explicit invocation: %v: %s", err, out)
	}
	select {
	case h := <-hits:
		if h.backend != "B" || h.model != "explicit-b" {
			t.Fatalf("explicit invocation routed to %s/%s", h.backend, h.model)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("explicit invocation did not reach fixture B")
	}
	socket := filepath.Join(dir, "socket")
	run := func(args ...string) ([]byte, error) {
		c := exec.Command(tmux, append([]string{"-S", socket}, args...)...)
		c.Env = env
		return c.CombinedOutput()
	}
	defer run("kill-server")
	args := []string{"--provider", "openai", "--endpoint", a.URL + "/v1/chat/completions", "--model", "model-a"}
	if out, e := run("-f", "/dev/null", "new-session", "-d", "-x", "100", "-y", "30", "-c", work, binary+" "+strings.Join(args, " ")); e != nil {
		t.Fatalf("start: %v %s", e, out)
	}
	wait := func(label string, pred func(string) bool) {
		t.Helper()
		end := time.Now().Add(15 * time.Second)
		for time.Now().Before(end) {
			out, e := run("capture-pane", "-p")
			if e != nil {
				t.Fatalf("%s host exited: %s", label, out)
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
		if out, e := run(append([]string{"send-keys"}, args...)...); e != nil {
			t.Fatalf("send: %v %s", e, out)
		}
	}
	prompt := func(s string) { send("i"); send("-l", s); send("Enter") }
	expect := func(backend, model string) {
		t.Helper()
		select {
		case h := <-hits:
			if h.backend != backend || h.model != model {
				t.Fatalf("request routed to %s/%s; want %s/%s", h.backend, h.model, backend, model)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("no fixture request")
		}
		wait("response", func(s string) bool { return strings.Contains(s, "fixture-ok") })
	}
	wait("initial", func(s string) bool { return strings.Contains(s, "model-a") })
	prompt("first")
	expect("A", "model-a")
	// :model switches the current tab's model; the original endpoint remains A.
	send("-l", ":model model-b")
	send("Enter")
	wait("switched", func(s string) bool { return strings.Contains(s, "model-b") })
	prompt("second")
	expect("A", "model-b")
	// The window host is the pane process; the active tab is its direct child.
	out, e := run("display-message", "-p", "#{pane_pid}")
	if e != nil {
		t.Fatal(e)
	}
	onlyChild := func(parent string) string {
		t.Helper()
		out, err := exec.Command("pgrep", "-P", parent).Output()
		children := strings.Fields(string(out))
		if err != nil || len(children) != 1 {
			t.Fatalf("find child of %s: %q (%v)", parent, out, err)
		}
		return children[0]
	}
	kill := exec.Command("kill", "-KILL", onlyChild(strings.TrimSpace(string(out))))
	if out, e := kill.CombinedOutput(); e != nil {
		t.Fatalf("kill child: %v %s", e, out)
	}
	wait("child exit", func(s string) bool { return strings.Contains(s, "Tab process exited") })
	send("M-r")
	wait("retry", func(s string) bool {
		return strings.Contains(s, "model-b") && !strings.Contains(s, "Tab process exited")
	})
	prompt("after retry")
	expect("A", "model-b")
	send("M-q")
	waitForTestWindowExit(t, run)
}

func waitForTestWindowExit(t *testing.T, run func(...string) ([]byte, error)) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(40 * time.Millisecond) {
		if _, err := run("list-sessions"); err != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("test window did not exit")
		}
	}
}
