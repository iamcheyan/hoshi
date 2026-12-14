//go:build linux

package terminal

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestBusyInputOwnershipTransfersToConfirmation(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	e := New(slave, slave)
	e.Transcript = func(int) string { return "conversation" }
	p := DefaultBrowserPolicy()
	e.BrowserPolicy = &p
	e.ComposerRows = 1
	e.BusyStarted = time.Now()
	e.BusyLabel = "Generating"
	stop := make(chan struct{})
	pause := make(chan BusyPause)
	done := make(chan error, 1)
	var saved []Part
	go func() {
		done <- e.WatchBusyBrowser(context.Background(), stop, pause, nil, nil, nil, &saved, func() func() { return func() {} })
	}()
	waitForPTYSequence(t, master, "Generating")
	ack := make(chan struct{})
	select {
	case pause <- BusyPause{Paused: true, Ack: ack}:
	case <-time.After(time.Second):
		t.Fatal("pause request blocked")
	}
	select {
	case <-ack:
	case <-time.After(time.Second):
		t.Fatal("pause was not acknowledged")
	}
	e.DiscardQueuedBusyInput()
	result := make(chan bool, 1)
	go func() { ok, err := e.Confirm("permission", "Allow once?"); result <- err == nil && ok }()
	waitForPTYSequence(t, master, "Allow once?")
	close(stop)
	if _, err := unix.Write(master, []byte("y")); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("confirmation failed")
		}
	case <-time.After(time.Second):
		t.Fatal("confirmation blocked")
	}
	ack = make(chan struct{})
	select {
	case pause <- BusyPause{Paused: false, Ack: ack}:
	case <-time.After(time.Second):
		t.Fatal("resume blocked")
	}
	select {
	case <-ack:
	case <-time.After(time.Second):
		t.Fatal("resume was not acknowledged")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("watcher failed to stop")
	}
}
