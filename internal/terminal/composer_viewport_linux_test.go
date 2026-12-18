//go:build linux

package terminal

import (
	"context"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestComposerNarrowResizeWheelPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 14, Col: 12}); err != nil {
		t.Fatal(err)
	}
	e := New(slave, slave)
	e.ComposerRows = 1
	e.InAltScreen = true
	done := make(chan []Part, 1)
	draft := "first-line\n" + strings.Repeat("middle-line\n", 12) + "last-line"
	go func() { parts, _ := e.Read([]Part{{Text: draft}}, nil, nil); done <- parts }()
	waitForPTYSequence(t, master, "last-line")
	if _, err := unix.Write(master, []byte("\x1b[<64;2;10M")); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "middle-li")
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 18, Col: 16}); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "\x1b[1;12r")
	if _, err := unix.Write(master, []byte("\x1bz\x1bz\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case parts := <-done:
		if len(parts) != 1 || parts[0].Text != draft {
			t.Fatalf("draft changed: %+v", parts)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("editor did not submit after resize")
	}
}

func TestBusyComposerExpansionSelectionPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 30}); err != nil {
		t.Fatal(err)
	}
	e := New(slave, slave)
	e.ComposerRows = 1
	e.Transcript = func(int) string { return "conversation" }
	e.BusyQueue = func([]Part, bool) {}
	e.BusyStarted = time.Now()
	e.BusyLabel = "Generating"
	stop := make(chan struct{})
	done := make(chan error, 1)
	var saved []Part
	go func() {
		done <- e.WatchBusyBrowser(context.Background(), stop, nil, nil, nil, nil, &saved, func() func() { return func() {} })
	}()
	waitForPTYSequence(t, master, "Generating")
	if _, err := unix.Write(master, []byte("abc\x1b[1;2D\x1bz!")); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "ab!")
	close(stop)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("busy watcher did not stop")
	}
	if len(saved) != 1 || saved[0].Text != "ab!c" {
		t.Fatalf("saved=%+v", saved)
	}
	if e.composerExpanded {
		t.Fatal("removed Alt+Z expansion still changed composer state")
	}
}
