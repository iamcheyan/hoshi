//go:build linux

package terminal

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestNormalBusySpinnerTicksWithoutInput(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	e := New(slave, slave)
	p := DefaultBrowserPolicy()
	e.ModalEditing = true
	e.BrowserPolicy = &p
	e.InAltScreen = true
	e.ComposerRows = 1
	e.BusyStarted = time.Now()
	e.BusyLabel = "Generating"
	e.Transcript = func(int) string { return "conversation" }
	stop := make(chan struct{})
	done := make(chan error, 1)
	var saved []Part
	go func() {
		done <- e.WatchBusyBrowser(context.Background(), stop, nil, nil, nil, nil, &saved, func() func() { return func() {} })
	}()
	waitForPTYSequence(t, master, "Generating")
	output := waitForPTYSequence(t, master, "Generating")
	if !strings.Contains(output, "Generating") {
		t.Fatal("spinner did not repaint")
	}
	close(stop)
	select {
	case err := <-done:
		if err != nil && err != io.EOF {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("watcher did not stop")
	}
}
