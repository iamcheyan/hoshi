//go:build linux

package terminal

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestBusyModelMenuSearchPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	e := New(slave, slave)
	e.Transcript = func(int) string { return "conversation" }
	e.ComposerRows = 1
	e.BusyStarted = time.Now()
	e.BusyLabel = "Generating"
	e.BusyQueue = func([]Part, bool) {}
	var request <-chan BusyMenuResult
	selected := make(chan int, 1)
	e.BusyCommand = func(string) {
		c := make(chan BusyMenuResult, 1)
		c <- BusyMenuResult{Choices: []Choice{{Label: "alpha"}, {Label: "beta", Search: "provider-two"}}, Select: func(i int) { selected <- i }}
		request = c
	}
	e.BusyMenu = func() <-chan BusyMenuResult { c := request; request = nil; return c }
	stop, done := make(chan struct{}), make(chan error, 1)
	var saved []Part
	go func() {
		done <- e.WatchBusyBrowser(context.Background(), stop, nil, nil, nil, nil, &saved, func() func() { return func() {} })
	}()
	waitForPTYSequence(t, master, "Generating")
	if _, err := unix.Write(master, []byte("/model\r")); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "beta")
	if _, err := unix.Write(master, []byte("two\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case i := <-selected:
		if i != 1 {
			t.Fatalf("selected %d", i)
		}
	case <-time.After(time.Second):
		t.Fatal("search selection blocked")
	}
	close(stop)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("stop blocked")
	}
}
