//go:build linux

package terminal

import (
	"context"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestBusyModelFavoriteAndCustomPTY(t *testing.T) {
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
	favorites := make(chan bool, 1)
	selected := make(chan string, 1)
	e.BusyCommand = func(string) {
		c := make(chan BusyMenuResult, 1)
		c <- BusyMenuResult{Choices: []Choice{{Label: "uninstalled-model", Favoritable: true}, {Label: "Use model ID or alias from search"}}, AlwaysVisibleLast: true,
			ToggleFavorite: func(_ int, favorite bool) { favorites <- favorite },
			SelectQuery:    func(_ int, query string) { selected <- query },
		}
		request = c
	}
	e.BusyMenu = func() <-chan BusyMenuResult { c := request; request = nil; return c }
	stop, done := make(chan struct{}), make(chan error, 1)
	var saved []Part
	go func() {
		done <- e.WatchBusyBrowser(context.Background(), stop, make(chan BusyPause), nil, nil, nil, &saved, func() func() { return func() {} })
	}()
	waitForPTYSequence(t, master, "Generating")
	unix.Write(master, []byte("/model\r"))
	waitForPTYSequence(t, master, "uninstalled-model")
	go func() {
		f := os.NewFile(uintptr(master), "pty-reader")
		buf := make([]byte, 4096)
		for {
			if _, err := f.Read(buf); err != nil {
				return
			}
		}
	}()
	unix.Write(master, []byte{6})
	select {
	case f := <-favorites:
		if !f {
			t.Fatal("favorite not enabled")
		}
	case <-time.After(time.Second):
		t.Fatal("favorite blocked")
	}
	unix.Write(master, []byte("\t\tcustom-id\r"))
	select {
	case q := <-selected:
		if q != "custom-id" {
			t.Fatalf("query %q", q)
		}
	case <-time.After(time.Second):
		t.Fatal("custom selection blocked")
	}
	close(stop)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("reader did not stop")
	}
}
