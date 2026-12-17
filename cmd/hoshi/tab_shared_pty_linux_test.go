//go:build linux

package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/flock"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestSharedTabFrontendAttachesWhileRestoringPTY(t *testing.T) {
	t.Setenv("HOSHI_SHARED_TABS", "1")
	p := newDraftTabPTY(t, "http://127.0.0.1:1")
	path := filepath.Join(p.sessions, "legacy.jsonl")
	p.write(path, fmt.Sprintf(`{"type":"session","version":2,"id":"legacy","cwd":%q,"timestamp":"2026-01-01T00:00:00.000Z"}`+"\n"+
		`{"type":"custom","id":"owned","parentId":null,"customType":"hoshi:session"}`+"\n", p.work))
	if err := p.state.Add(&tabstate.Tab{Name: "Main", Worktree: p.work, SessionPath: path}); err != nil {
		t.Fatal(err)
	}
	// Writable recovery migrates this transcript under an exclusive lock.
	lock := flock.New(path)
	if err := lock.Lock(); err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	startLocked := func() {
		p.mustRun("-f", "/dev/null", "new-session", "-d", "-x", "100", "-y", "30", "-c", p.work,
			p.binary, "--session-dir", p.sessions)
		p.waitScreen("workspace attaches while transcript migration is blocked", func(screen string) bool {
			pending, _ := filepath.Glob(filepath.Join(p.sessions, ".hoshi-session-*"))
			return len(pending) > 0 && strings.Contains(screen, "Main") && !strings.Contains(screen, "draft-fixture")
		})
	}
	startLocked()
	p.keys("M-q")
	endpoint := filepath.Join(p.dir, "home", "state", "hoshi", "tabs", "workspaces", tabKey(p.work), "frontend.json")
	for deadline := time.Now().Add(4 * time.Second); ; time.Sleep(40 * time.Millisecond) {
		if _, err := os.Stat(endpoint); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("owner did not exit while the transcript was locked")
		}
	}
	startLocked()
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}
	p.waitText("draft-fixture")
	p.keys("M-q")
}

func TestSharedTabFrontendAttachesWhileCreatingMainPTY(t *testing.T) {
	t.Setenv("HOSHI_SHARED_TABS", "1")
	strace, err := exec.LookPath("strace")
	if err != nil {
		t.Skip("strace unavailable")
	}
	const delay = "inject=mkdirat:delay_enter=5s"
	if out, err := exec.Command(strace, "-o", os.DevNull, "-e", delay, "true").CombinedOutput(); err != nil {
		t.Skipf("strace injection unavailable: %v: %s", err, out)
	}
	p := newDraftTabPTY(t, "http://127.0.0.1:1")
	if err := os.Remove(p.sessions); err != nil {
		t.Fatal(err)
	}
	// Only delay creation of the new session directory, after Main is recorded.
	p.mustRun("-f", "/dev/null", "new-session", "-d", "-x", "100", "-y", "30", "-c", p.work,
		strace, "-f", "-o", filepath.Join(p.dir, "startup.trace"), "-P", p.sessions, "-e", delay,
		p.binary, "--session-dir", p.sessions)
	p.waitText("Main")
	if _, err := os.Stat(p.sessions); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("workspace attached after the session directory was created: stat error = %v", err)
	}
	p.waitText("draft-fixture")
	p.keys("M-q")
	// strace -f remains attached until the owner and its children exit.
	// Wait for the traced session before TempDir removes their state.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(40 * time.Millisecond) {
		if _, err := p.run("list-sessions"); err != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("traced workspace did not exit after quit")
		}
	}
}

func TestIndependentTabFrontendsPTY(t *testing.T) {
	t.Setenv("HOSHI_SHARED_TABS", "")
	requests := make(chan string, 4)
	release := make(chan struct{}, 4)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "fixture body", 400)
			return
		}
		var text string
		for _, m := range body.Messages {
			if m.Role == "user" {
				_ = json.Unmarshal(m.Content, &text)
			}
		}
		requests <- text
		select {
		case <-release:
			draftPTYReply(w, "answer-"+text)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(backend.Close)
	p := newDraftTabPTY(t, backend.URL)
	p.write(filepath.Join(p.dir, "home", ".config", "hoshi", "config.toml"), "[ui]\nlanguage=\"en\"\nfullscreen=true\n")
	start := func(name string, width int, model string) {
		t.Helper()
		p.mustRun("-f", "/dev/null", "new-session", "-d", "-s", name, "-x", strconv.Itoa(width), "-y", "30", "-c", p.work,
			"sh", "-c", `"$@"; rc=$?; if [ "$rc" -ne 0 ]; then sleep 30; fi; exit "$rc"`, "hoshi-test",
			p.binary, "--session-dir", p.sessions, "--harness", "chat", "--provider", "openai",
			"--endpoint", backend.URL+"/v1/chat/completions", "--model", model)
	}
	wait := func(name, text string) string {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		var screen []byte
		for time.Now().Before(deadline) {
			screen, _ = p.run("capture-pane", "-p", "-t", name)
			if strings.Contains(string(screen), text) {
				return string(screen)
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("%s did not display %q:\n%s", name, text, screen)
		return ""
	}
	start("first", 120, "first-model")
	start("second", 68, "second-model")
	first := wait("first", "first-model")
	second := wait("second", "second-model")
	if strings.Contains(first, "Read-only") || strings.Contains(second, "Read-only") {
		t.Fatal("independent tabs unexpectedly attached as read-only frontends")
	}
	if strings.Contains(first, "second-model") || strings.Contains(second, "first-model") {
		t.Fatal("independent tabs inherited each other's model")
	}
	for name, want := range map[string]string{"first": "120", "second": "68"} {
		got := strings.TrimSpace(p.mustRun("display-message", "-p", "-t", name, "#{window_width}"))
		if got != want {
			t.Fatalf("%s width = %q, want %s", name, got, want)
		}
	}
	for name, prompt := range map[string]string{"first": "first-parallel", "second": "second-parallel"} {
		p.mustRun("send-keys", "-t", name, "i")
		p.mustRun("send-keys", "-t", name, "-l", prompt)
		p.mustRun("send-keys", "-t", name, "Enter")
	}
	got := map[string]bool{}
	for range 2 {
		select {
		case text := <-requests:
			got[text] = true
		case <-time.After(8 * time.Second):
			t.Fatal("timed out waiting for both independent requests")
		}
	}
	if !got["first-parallel"] || !got["second-parallel"] {
		t.Fatalf("unexpected concurrent requests: %#v", got)
	}
	release <- struct{}{}
	release <- struct{}{}
	wait("first", "answer-first-parallel")
	wait("second", "answer-second-parallel")
	p.mustRun("send-keys", "-t", "first", "M-n")
	wait("first", "Ask a question")
	if screen := wait("second", "answer-second-parallel"); strings.Contains(strings.SplitN(screen, "\n", 2)[0], "New") {
		t.Fatal("new tab escaped its window")
	}
	p.mustRun("send-keys", "-t", "first", "M-q")
	wait("second", "answer-second-parallel")
	p.mustRun("send-keys", "-t", "second", "M-q")
}

func TestSharedTabFrontendsPTY(t *testing.T) {
	t.Setenv("HOSHI_SHARED_TABS", "1")
	requests := make(chan string, 8)
	release := make(chan struct{}, 8)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "fixture body", 400)
			return
		}
		var text string
		for _, m := range body.Messages {
			if m.Role == "user" {
				_ = json.Unmarshal(m.Content, &text)
			}
		}
		requests <- text
		select {
		case <-release:
			draftPTYReply(w, "answer-"+text)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(backend.Close)
	p := newDraftTabPTY(t, backend.URL)
	p.write(filepath.Join(p.dir, "home", ".config", "hoshi", "config.toml"), "[ui]\nlanguage=\"en\"\nfullscreen=true\n")
	start := func(name string, width int, extra ...string) {
		t.Helper()
		args := []string{"-f", "/dev/null", "new-session", "-d", "-s", name, "-x", strconv.Itoa(width), "-y", "30", "-c", p.work,
			"sh", "-c", `"$@"; rc=$?; if [ "$rc" -ne 0 ]; then sleep 30; fi; exit "$rc"`, "hoshi-test",
			p.binary, "--session-dir", p.sessions, "--harness", "chat"}
		p.mustRun(append(args, extra...)...)
	}
	wait := func(name, text string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		var screen []byte
		for time.Now().Before(deadline) {
			screen, _ = p.run("capture-pane", "-p", "-t", name)
			if strings.Contains(string(screen), text) {
				return
			}
			if strings.Contains(string(screen), "another Hoshi tab host") {
				break
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("%s did not display %q:\n%s", name, text, screen)
	}
	key := func(name string, keys ...string) {
		t.Helper()
		p.mustRun(append([]string{"send-keys", "-t", name}, keys...)...)
	}
	raw := func(name, data string) {
		t.Helper()
		hexBytes := make([]string, 1, 1+len(data))
		hexBytes[0] = "-H"
		for i := range len(data) {
			hexBytes = append(hexBytes, hex.EncodeToString([]byte{data[i]}))
		}
		key(name, hexBytes...)
	}
	start("first", 120, "--provider", "openai", "--endpoint", backend.URL+"/v1/chat/completions", "--model", "draft-fixture")
	wait("first", "draft-fixture")
	// The attached frontend gets the live owner's model and session without
	// having to repeat its flags or run first-time setup.
	start("second", 68)
	wait("second", "Read-only ·")
	request := func() string {
		t.Helper()
		select {
		case got := <-requests:
			return got
		case <-time.After(8 * time.Second):
			first, _ := p.run("capture-pane", "-p", "-t", "first")
			second, _ := p.run("capture-pane", "-p", "-t", "second")
			t.Fatalf("missing request:\nfirst:\n%s\nsecond:\n%s", first, second)
			return ""
		}
	}
	key("second", "M-n")
	wait("second", "Ask a question")
	wait("first", "New")
	if _, err := p.run("capture-pane", "-p", "-t", "second"); err != nil {
		t.Fatal(err)
	}
	key("second", "Enter")
	key("second", "-l", "warm-new")
	wait("second", "warm-new")
	key("second", "Enter")
	if got := request(); got != "warm-new" {
		t.Fatalf("initial new request = %q", got)
	}
	release <- struct{}{}
	wait("second", "answer-warm-new")
	key("first", "i")
	key("first", "-l", "main-parallel")
	key("first", "Enter")
	key("second", "Enter")
	key("second", "-l", "new-parallel")
	wait("second", "new-parallel")
	key("second", "Enter")
	a, b := request(), request()
	if a == b || (a != "main-parallel" && b != "main-parallel") || (a != "new-parallel" && b != "new-parallel") {
		t.Fatalf("wrong parallel requests: %q, %q", a, b)
	}
	key("second", "M-Left")
	wait("second", "Read-only ·")
	release <- struct{}{}
	release <- struct{}{}
	wait("first", "answer-main-parallel")
	wait("second", "answer-main-parallel")
	key("first", "i")
	key("first", "-l", "native-only")
	raw("second", "\x1b[200~/quit-private")
	wait("first", "native-only")
	raw("second", "\x1b[201~")
	key("second", "Enter", "Enter")
	wait("second", "Read-only ·")
	if strings.Contains(p.mustRun("capture-pane", "-p", "-t", "first"), "/quit-private") {
		t.Fatal("observer paste reached writer")
	}
	key("first", "Enter")
	if got := request(); got != "native-only" {
		t.Fatalf("native request = %q", got)
	}
	release <- struct{}{}
	wait("second", "answer-native-only")
	p.mustRun("kill-session", "-t", "=first")
	wait("second", "available to take over")
	key("second", "i")
	key("second", "-l", "takeover")
	key("second", "Enter")
	if got := request(); got != "takeover" {
		t.Fatalf("takeover request = %q", got)
	}
	start("return", 100)
	wait("return", "Read-only ·")
	p.mustRun("resize-window", "-t", "second", "-x", "53", "-y", "24")
	release <- struct{}{}
	wait("second", "answer-takeover")
	wait("return", "answer-takeover")
	select {
	case got := <-requests:
		t.Fatalf("unexpected repeat: %q", got)
	default:
	}
	key("return", "M-w")
	wait("second", "answer-takeover")
	wait("return", "answer-new-parallel")
	key("second", "M-w")
	wait("second", "answer-new-parallel")
	key("second", "M-t")
	wait("second", "Main [closed]")
	key("second", "Up", "Enter")
	wait("second", "answer-takeover")
	wait("return", "answer-new-parallel")
	key("second", "M-q")
	wait("return", "answer-new-parallel")
	key("return", "M-q")
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(40 * time.Millisecond) {
		if _, err := p.run("list-sessions"); err != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("explicit quit did not detach both test frontends")
		}
	}
}
