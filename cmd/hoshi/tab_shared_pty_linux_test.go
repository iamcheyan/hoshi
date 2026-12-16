//go:build linux

package main

import (
	"encoding/hex"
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
}

func TestSharedTabFrontendsPTY(t *testing.T) {
	requests := make(chan struct{}, 8)
	release := make(chan struct{}, 1)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- struct{}{}
		select {
		case <-release:
			draftPTYReply(w, "shared-live-answer")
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
	wait("second", "draft-fixture")
	key("second", "i")
	// The first terminal's unfinished paste stays private while the other
	// terminal types. Once complete it arrives as one paste in the shared child.
	raw("first", "\x1b[200~shared-")
	key("second", "-l", "unique-")
	wait("first", "unique-")
	raw("first", "prompt\x1b[201~")
	wait("second", "unique-shared-prompt")
	key("second", "Enter")
	select {
	case <-requests:
	case <-time.After(8 * time.Second):
		t.Fatal("shared input did not submit a request")
	}
	// Abruptly removing the first PTY cannot cancel the request or take the
	// owner and child with it. Reconnect through a fresh PTY before it returns.
	p.mustRun("kill-session", "-t", "=first")
	start("return", 100)
	wait("return", "unique-shared-prompt")
	p.mustRun("resize-window", "-t", "second", "-x", "53", "-y", "24")
	release <- struct{}{}
	wait("second", "shared-live-answer")
	wait("return", "shared-live-answer")
	select {
	case <-requests:
		t.Fatal("reattaching repeated the active request")
	default:
	}
	saved, err := p.state.List(true)
	if err != nil || len(saved) != 1 {
		t.Fatalf("frontends did not share one tab: %d, %v", len(saved), err)
	}
	key("return", "M-n")
	wait("second", "New")
	wait("return", "New")
	saved, err = p.state.List(false)
	if err != nil || len(saved) != 2 {
		t.Fatalf("new tab was not created exactly once: %d, %v", len(saved), err)
	}
	key("second", "M-w")
	wait("return", "shared-live-answer")
	// Alt+Q only detaches its own frontend while any others are attached.
	key("second", "M-q")
	wait("return", "shared-live-answer")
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
