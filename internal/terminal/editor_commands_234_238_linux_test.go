//go:build linux

package terminal

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func issueCommandSuggestions(query string) []Completion {
	if query == "/" || query == "/h" {
		return []Completion{{Value: "/help ", Label: "/help Help"}, {Value: "/history ", Label: "/history History"}}
	}
	return nil
}

func TestIssue234ModalSlashCompletionPTY(t *testing.T) {
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprint("busy=", busy), func(t *testing.T) {
			master, slave := openScrollPTY(t)
			e := New(slave, slave)
			policy := DefaultBrowserPolicy()
			e.ModalEditing, e.BrowserPolicy = true, &policy
			e.InAltScreen, e.ComposerRows = true, 1
			e.Transcript = func(int) string { return "conversation" }
			e.Suggest = issueCommandSuggestions
			got := make(chan string, 1)
			done := make(chan error, 1)
			stop := make(chan struct{})
			if busy {
				e.BusyQueue = func([]Part, bool) {}
				e.BusyCommand = func(command string) { got <- command }
				go func() {
					var saved []Part
					done <- e.WatchBusyBrowser(context.Background(), stop, nil, nil, nil, nil, &saved, func() func() { return func() {} })
				}()
			} else {
				go func() {
					parts, err := e.Read(nil, nil, nil)
					if len(parts) == 1 {
						got <- parts[0].Text
					}
					done <- err
				}()
			}
			stopReader := sync.OnceFunc(func() { close(stop) })
			defer stopReader()
			waitForPTYSequence(t, master, "conversation")
			if _, err := unix.Write(master, []byte("i/")); err != nil {
				t.Fatal(err)
			}
			// Observe the menu before sending Tab or Enter: this verifies immediate completion.
			waitForPTYSequence(t, master, "/history History")
			if _, err := unix.Write(master, []byte("h\x1b[B\t\r")); err != nil {
				t.Fatal(err)
			}
			select {
			case command := <-got:
				if strings.TrimSpace(command) != "/history" {
					t.Fatalf("command = %q", command)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("completion was not accepted")
			}
			if busy {
				stopReader()
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("editor did not stop")
			}
		})
	}
}

func TestIssue238ComposerButtonKeepsSelectionPTY(t *testing.T) {
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprint("busy=", busy), func(t *testing.T) {
			master, slave := openScrollPTY(t)
			if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
				t.Fatal(err)
			}
			e := New(slave, slave)
			e.InAltScreen, e.ComposerRows = true, 1
			e.Transcript = func(int) string { return "conversation" }
			copied := make(chan string, 1)
			e.TranscriptCopy = func(s string) error { copied <- s; return nil }
			got := make(chan string, 1)
			done := make(chan error, 1)
			stop := make(chan struct{})
			if busy {
				e.BusyQueue = func(parts []Part, _ bool) {
					if len(parts) == 1 {
						got <- parts[0].Text
					}
				}
				go func() {
					var saved []Part
					done <- e.WatchBusyBrowser(context.Background(), stop, nil, nil, nil, nil, &saved, func() func() { return func() {} })
				}()
			} else {
				go func() {
					parts, err := e.Read(nil, nil, nil)
					if len(parts) == 1 {
						got <- parts[0].Text
					}
					done <- err
				}()
			}
			stopReader := sync.OnceFunc(func() { close(stop) })
			defer stopReader()
			waitForPTYSequence(t, master, "[Expand]")
			// Select a wide character. A complete click includes release and must not
			// collapse the selection or insert any terminal escape sequence.
			if _, err := unix.Write(master, []byte("ab界\x1b[1;2D\x1b[<0;75;24M\x1b[<0;75;24m")); err != nil {
				t.Fatal(err)
			}
			waitForPTYSequence(t, master, "[Restore]")
			if _, err := unix.Write(master, []byte("\x1b[<0;75;2M\x1b[<0;75;2m")); err != nil {
				t.Fatal(err)
			}
			waitForPTYSequence(t, master, "[Expand]")
			if _, err := unix.Write(master, []byte("\x1bc")); err != nil {
				t.Fatal(err)
			}
			select {
			case text := <-copied:
				if text != "界" {
					t.Fatalf("copied %q", text)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("selection lost after button clicks")
			}
			// An unsupported escape sequence also leaves the selection intact.
			if _, err := unix.Write(master, []byte("\x1b[99~!\x01\x06\x05\r")); err != nil {
				t.Fatal(err)
			}
			select {
			case text := <-got:
				if text != "ab!" {
					t.Fatalf("draft = %q", text)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("draft not submitted")
			}
			stopReader()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("editor did not stop")
			}
			if e.composerExpanded {
				t.Fatal("restore button left composer expanded")
			}
		})
	}
}
