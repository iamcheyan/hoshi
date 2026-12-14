//go:build linux

package terminal

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Exercise input arriving as the watcher hands ownership to authorization.
func TestBusyPausePretypedInputCannotAuthorize(t *testing.T) {
	for i := 0; i < 10; i++ {
		master, slave := openScrollPTY(t)
		e := New(slave, slave)
		e.Transcript = func(int) string { return "conversation" }
		p := DefaultBrowserPolicy()
		e.BrowserPolicy = &p
		e.ComposerRows = 1
		e.BusyLabel = "Generating"
		e.BusyStarted = time.Now()
		pause := make(chan BusyPause)
		stop := make(chan struct{})
		done := make(chan error, 1)
		var saved []Part
		go func() {
			done <- e.WatchBusyBrowser(context.Background(), stop, pause, nil, nil, nil, &saved, func() func() { return func() {} })
		}()
		waitForPTYSequence(t, master, "Generating")
		ack := make(chan struct{})
		pause <- BusyPause{Paused: true, Ack: ack}
		<-ack
		if _, err := unix.Write(master, []byte("y")); err != nil {
			t.Fatal(err)
		}
		e.DiscardQueuedBusyInput()
		ok, err := e.ConfirmChallenge("permission", "code:")
		if err != nil || ok {
			t.Fatalf("pretyped y authorized: ok=%v err=%v", ok, err)
		}
		ack = make(chan struct{})
		pause <- BusyPause{Paused: false, Ack: ack}
		<-ack
		close(stop)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}
