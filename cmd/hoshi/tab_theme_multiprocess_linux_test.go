//go:build linux

package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This exercises independent host and child processes, rather than sharing the
// process-wide palette between a simulated child and host.
func TestTabThemeAcrossProcesses(t *testing.T) {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux unavailable")
	}
	started := make(chan string, 4)
	release := make(chan struct{})
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"data":[]}`)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		started <- string(body)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"fixture","object":"chat.completion","model":"fixture","choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`)
	}))
	defer fixture.Close()
	defer close(release)
	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@example.com"}, {"commit", "--allow-empty", "-qm", "initial"}} {
		if out, err := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-C", workspace}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	binary := filepath.Join(dir, "hoshi")
	buildArgs := []string{"build"}
	if os.Getenv("HOSHI_TEST_RACE") == "1" {
		buildArgs = append(buildArgs, "-race")
	}
	buildArgs = append(buildArgs, "-o", binary, ".")
	if out, err := exec.Command("go", buildArgs...).CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	home := filepath.Join(dir, "home")
	config := filepath.Join(home, ".config", "hoshi")
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "config.toml"), []byte(fmt.Sprintf("[chat]\nprovider=\"openai\"\n[openai]\nendpoint=\"%s/v1/chat/completions\"\nmodel_id=\"fixture\"\n[ui]\nlanguage=\"en\"\nfullscreen=true\n", fixture.URL)), 0600); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "tmux.sock")
	run := func(args ...string) ([]byte, error) {
		c := exec.Command(tmux, append([]string{"-S", socket}, args...)...)
		c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"), "TERM=xterm-256color", "GORACE=log_path=" + filepath.Join(dir, "race")}
		return c.CombinedOutput()
	}
	defer func() {
		_, _ = run("kill-server")
		logs, _ := filepath.Glob(filepath.Join(dir, "race.*"))
		if len(logs) > 0 {
			t.Errorf("race detector reported %d process(es); see test logs", len(logs))
			for _, path := range logs {
				if data, err := os.ReadFile(path); err == nil {
					t.Log(string(data))
				}
			}
		}
	}()
	if out, err := run("-f", "/dev/null", "new-session", "-d", "-x", "100", "-y", "30", "-c", workspace, binary); err != nil {
		t.Fatalf("start: %v: %s", err, out)
	}
	wait := func(pred func(string) bool) string {
		t.Helper()
		deadline := time.Now().Add(12 * time.Second)
		var screen []byte
		for time.Now().Before(deadline) {
			screen, _ = run("capture-pane", "-p", "-e")
			if pred(string(screen)) {
				return string(screen)
			}
			time.Sleep(80 * time.Millisecond)
		}
		t.Fatalf("timed out; screen:\n%s", screen)
		return ""
	}
	keys := func(args ...string) {
		t.Helper()
		if out, err := run(append([]string{"send-keys"}, args...)...); err != nil {
			t.Fatalf("keys: %v: %s", err, out)
		}
	}
	wait(func(s string) bool { return strings.Contains(s, "fixture") && strings.Contains(s, "Main") })
	keys("M-n")
	wait(func(s string) bool { return strings.Contains(s, "New") && strings.Contains(s, "fixture") })
	keys("i")
	keys("-l", "/theme blue")
	keys("Enter")
	wait(func(s string) bool { return strings.Contains(s, "Color theme: blue") })
	keys("M-Left")
	// Blue's composer background is distinct from the default; ANSI output from
	// tmux exposes the actual rendered child screen, not merely the host bar.
	wait(func(s string) bool {
		_, body, _ := strings.Cut(s, "\n")
		return strings.Contains(body, "48;2;0;35;125") || strings.Contains(body, "48;2;0;95;175")
	})
	keys("i")
	keys("-l", "long-running-task")
	keys("Enter")
	select {
	case body := <-started:
		if !strings.Contains(body, "long-running-task") || strings.Contains(body, "/theme") {
			t.Fatalf("unexpected model request: %s", body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("model request did not start")
	}
	keys("M-Right")
	wait(func(s string) bool {
		_, body, _ := strings.Cut(s, "\n")
		return strings.Contains(body, "Ask a question") && strings.Contains(body, "48;2;0;35;125")
	})
	keys("i")
	keys("-l", "/theme default")
	keys("Enter")
	wait(func(s string) bool { return strings.Contains(s, "Color theme: default") })
	keys("M-Left")
	wait(func(s string) bool {
		_, body, _ := strings.Cut(s, "\n")
		return strings.Contains(body, "48;2;32;32;32") && strings.Contains(body, "Generating")
	})
	keys("M-Right")
	wait(func(s string) bool {
		_, body, _ := strings.Cut(s, "\n")
		return strings.Contains(body, "48;2;32;32;32")
	})
	keys("i")
	keys("-l", "/theme blue")
	keys("Enter")
	wait(func(s string) bool { return strings.Contains(s, "Color theme: blue") })
	keys("M-Left")
	wait(func(s string) bool {
		_, body, _ := strings.Cut(s, "\n")
		return strings.Contains(body, "Generating") && (strings.Contains(body, "48;2;0;35;125") || strings.Contains(body, "48;2;0;95;175"))
	})
	select {
	case body := <-started:
		t.Fatalf("control leaked into model request: %s", body)
	case <-time.After(400 * time.Millisecond):
	}
}
