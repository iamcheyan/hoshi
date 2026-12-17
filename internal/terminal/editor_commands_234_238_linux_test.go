//go:build linux

package terminal

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestModalInsertLiteralPTY(t *testing.T) {
	for _, input := range []string{"/settings", ":settings", "/skill:x hi", "/queue restore", "//help"} {
		for _, busy := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/busy=%t", input, busy), func(t *testing.T) {
				master, slave := openScrollPTY(t)
				e := New(slave, slave)
				policy := DefaultBrowserPolicy()
				e.ModalEditing, e.BrowserPolicy = true, &policy
				e.InAltScreen, e.ComposerRows = true, 1
				e.Transcript = func(int) string { return "conversation" }
				e.Suggest = func(s string) []Completion { t.Errorf("unexpected suggestions for %q", s); return nil }
				e.IsTransientCommand = func(s string) bool { t.Errorf("unexpected command check for %q", s); return true }
				got := make(chan string, 1)
				done := make(chan error, 1)
				stop := make(chan struct{})
				if busy {
					e.BusyQueue = func(parts []Part, _ bool) { got <- parts[0].Text }
					e.BusyCommand = func(command string) { t.Errorf("unexpected command %q", command); got <- "" }
					e.BusyRestore = func() []Part { t.Error("unexpected restore"); got <- ""; return nil }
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
				if _, err := unix.Write(master, []byte("i"+input+"\r")); err != nil {
					t.Fatal(err)
				}
				select {
				case text := <-got:
					if text != input {
						t.Fatalf("submitted %q", text)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("prompt was not submitted")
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
