//go:build linux

package main

import (
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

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
