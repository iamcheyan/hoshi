//go:build linux

package terminal

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestBusyModelMenuPTY(t *testing.T) {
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
	reported := make(chan struct{}, 1)
	requests := 0
	e.BusyCommand = func(string) {
		c := make(chan BusyMenuResult, 1)
		requests++
		if requests == 2 {
			c <- BusyMenuResult{OnError: func() { reported <- struct{}{} }}
		} else {
			c <- BusyMenuResult{Choices: []Choice{{Label: "first-model"}, {Label: "second-model"}}, Select: func(i int) { selected <- i }}
		}
		request = c
	}
	e.BusyMenu = func() <-chan BusyMenuResult { c := request; request = nil; return c }
	stop, pause, done := make(chan struct{}), make(chan BusyPause), make(chan error, 1)
	var saved []Part
	go func() {
		done <- e.WatchBusyBrowser(context.Background(), stop, pause, nil, nil, nil, &saved, func() func() { return func() {} })
	}()
	waitForPTYSequence(t, master, "Generating")
	if _, err := unix.Write(master, []byte("/model\r")); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "second-model")
	if _, err := unix.Write(master, []byte("\x1b[B\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case i := <-selected:
		if i != 1 {
			t.Fatalf("selected %d", i)
		}
	case <-time.After(time.Second):
		t.Fatal("selection blocked")
	}
	if _, err := unix.Write(master, []byte("/model\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-reported:
	case <-time.After(time.Second):
		t.Fatal("discovery error was not reported")
	}
	if _, err := unix.Write(master, []byte("/model\r")); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "second-model")
	ack := make(chan struct{})
	select {
	case pause <- BusyPause{Paused: true, Ack: ack}:
	case <-time.After(time.Second):
		t.Fatal("pause blocked")
	}
	select {
	case <-ack:
	case <-time.After(time.Second):
		t.Fatal("pause not acknowledged")
	}
	close(stop)
	ack = make(chan struct{})
	select {
	case pause <- BusyPause{Paused: false, Ack: ack}:
	case <-time.After(time.Second):
		t.Fatal("resume blocked")
	}
	select {
	case <-ack:
	case <-time.After(time.Second):
		t.Fatal("resume not acknowledged")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("stop blocked")
	}
}
