//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"golang.org/x/sys/unix"
)

func TestExternalPiPTYMenuCleanAndBlockedModel(t *testing.T) {
	master, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer unix.Close(master)
	if err := unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(master, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer slave.Close()
	if err := unix.IoctlSetWinsize(master, unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 100}); err != nil {
		t.Fatal(err)
	}
	if err := unix.SetNonblock(master, true); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "pi.jsonl")
	source := []byte("{\"type\":\"session\",\"version\":3,\"id\":\"external\"}\n{\"type\":\"message\",\"id\":\"u\",\"message\":{\"role\":\"user\",\"content\":\"hello\"}}\n")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := store.OpenPiPath(path)
	if err != nil {
		t.Fatal(err)
	}
	editor := terminal.New(slave, slave)
	policy := terminal.DefaultBrowserPolicy()
	editor.BrowserPolicy = &policy
	editor.Suggest = func(string) []terminal.Completion {
		return []terminal.Completion{{Value: "/clean", Label: "/clean Clean"}, {Value: "/model", Label: "/model Model"}}
	}
	window := terminal.NewChatWindow(slave, func() (int, int, int) { return 100, 1, 20 })
	a := &app{editor: editor, session: session, prefs: store.Store{Root: filepath.Join(root, "prefs"), Enabled: true}, chatWindow: window, out: slave, printErrors: slave, lang: "en"}
	wait := func(s string) {
		t.Helper()
		var out strings.Builder
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			buf := make([]byte, 8192)
			if n, _ := unix.Read(master, buf); n > 0 {
				out.Write(buf[:n])
				if strings.Contains(out.String(), s) {
					return
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("missing %q in terminal output: %q", s, out.String())
	}
	done := make(chan bool, 1)
	go func() { done <- a.browseExternalPi() }()
	wait("Read-only: cannot modify Pi session")
	if _, err := unix.Write(master, []byte(" vf")); err != nil {
		t.Fatal(err)
	}
	select {
	case keep := <-done:
		if !keep {
			t.Fatal("clean command exited")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("clean menu stalled")
	}
	if !window.FocusedTools() {
		t.Fatal("clean mode was not enabled")
	}
	go func() { done <- a.browseExternalPi() }()
	wait("Read-only: cannot modify Pi session")
	if _, err := unix.Write(master, []byte("  ")); err != nil {
		t.Fatal(err)
	}
	select {
	case keep := <-done:
		if !keep {
			t.Fatal("blocked command exited")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("model menu stalled")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(source) {
		t.Fatalf("Pi source changed: %v", err)
	}
}
