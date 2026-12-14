//go:build linux

package terminal

import (
	"context"
	"io"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestBusyQueueComposerSelectionPTY(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys string
		want string
	}{
		{name: "alt-a replaces all", keys: "abc\x1baX\r", want: "X"},
		{name: "shift-left selection replaces", keys: "abc\x1b[1;2D\x1b[1;2DX\r", want: "aX"},
		{name: "shift-right selection replaces", keys: "abc\x1b[H\x1b[1;2C\x1b[1;2CX\r", want: "Xc"},
		{name: "selection delete", keys: "abc\x1ba\x7fX\r", want: "X"},
		{name: "unsupported image paste preserves draft", keys: "abc\x1ba\x07\r", want: "abc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openScrollPTY(t)
			if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
				t.Fatal(err)
			}
			e := New(slave, slave)
			e.InAltScreen = true
			e.ComposerRows = 1
			e.Transcript = func(int) string { return "conversation" }
			queued := make(chan string, 1)
			e.BusyQueue = func(parts []Part, _ bool) {
				if len(parts) == 1 {
					queued <- parts[0].Text
				}
			}
			stop := make(chan struct{})
			done := make(chan error, 1)
			var saved []Part
			go func() {
				done <- e.WatchBusyBrowser(context.Background(), stop, nil, nil, nil, nil, &saved, func() func() { return func() {} })
			}()
			waitForRawPTY(t, slave)
			if _, err := unix.Write(master, []byte(tc.keys)); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-queued:
				if got != tc.want {
					t.Fatalf("queued %q, want %q", got, tc.want)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("busy draft was not queued")
			}
			close(stop)
			select {
			case err := <-done:
				if err != nil && err != io.EOF {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("busy watcher did not stop")
			}
		})
	}
}

func TestBusyQueueComposerCopySelectionPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	e := New(slave, slave)
	e.InAltScreen = true
	e.ComposerRows = 1
	e.Transcript = func(int) string { return "conversation" }
	copied := make(chan string, 1)
	e.TranscriptCopy = func(text string) error { copied <- text; return nil }
	e.BusyQueue = func([]Part, bool) {}
	stop := make(chan struct{})
	done := make(chan error, 1)
	var saved []Part
	go func() {
		done <- e.WatchBusyBrowser(context.Background(), stop, nil, nil, nil, nil, &saved, func() func() { return func() {} })
	}()
	waitForRawPTY(t, slave)
	if _, err := unix.Write(master, []byte("abc\x1ba\x1bc")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-copied:
		if got != "abc" {
			t.Fatalf("copied %q, want abc", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("busy selection was not copied")
	}
	close(stop)
	select {
	case err := <-done:
		if err != nil && err != io.EOF {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("busy watcher did not stop")
	}
}
