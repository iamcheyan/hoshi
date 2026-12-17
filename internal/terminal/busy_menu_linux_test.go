//go:build linux

package terminal

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestBusyMenuPTY(t *testing.T) {
	for _, source := range []string{"leader", "slash"} {
		t.Run(source, func(t *testing.T) {
			master, slave := openScrollPTY(t)
			if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
				t.Fatal(err)
			}
			e := New(slave, slave)
			e.ComposerRows = 1
			e.BusyStarted, e.BusyLabel = time.Now(), "Generating"
			e.Transcript = func(int) string { return "conversation" }
			e.BusyQueue = func([]Part, bool) { t.Error("unexpected submission") }
			var saved []Part
			ready, keys := "Generating", "/tabfork\r\r"
			if source == "leader" {
				policy := DefaultBrowserPolicy()
				e.ModalEditing, e.BrowserPolicy = true, &policy
				e.LeaderSuggestions = func() []Completion { return []Completion{{Value: "/tabfork ", Label: "/tabfork Fork"}} }
				saved = []Part{{Text: "unfinished"}}
				ready, keys = "conversation", " pf\r"
			}
			var pending <-chan BusyMenuResult
			show := func(menu BusyMenuResult) {
				ch := make(chan BusyMenuResult, 1)
				ch <- menu
				pending = ch
			}
			e.BusyMenuPending = func() bool { return pending != nil }
			e.BusyMenu = func() <-chan BusyMenuResult { ch := pending; pending = nil; return ch }
			selected := make(chan int, 1)
			parent := BusyMenuResult{Title: "Choose destination", Choices: []Choice{{Label: "first"}, {Label: "second"}}}
			parent.Select = func(i int) {
				if i == 0 {
					show(BusyMenuResult{Title: "Nested options", Choices: []Choice{{Label: "child"}}, Back: func() { show(parent) }})
					return
				}
				selected <- i
			}
			e.BusyCommand = func(cmd string) {
				if cmd != "/tabfork" {
					t.Errorf("unexpected command %q", cmd)
				}
				show(parent)
			}
			stop, done := make(chan struct{}), make(chan error, 1)
			go func() {
				done <- e.WatchBusyBrowser(t.Context(), stop, nil, nil, nil, nil, &saved, func() func() { return func() {} })
			}()
			send := func(keys string) {
				t.Helper()
				if _, err := unix.Write(master, []byte(keys)); err != nil {
					t.Fatal(err)
				}
			}
			waitForPTYSequence(t, master, ready)
			send(keys) // Enter is already buffered when the reader hands off input.
			waitForPTYSequence(t, master, "Nested options")
			send("\x1b")
			waitForPTYSequence(t, master, "Choose destination")
			if source == "leader" {
				send("\x1b[B\r")
			} else {
				send("\x1b[<0;10;8M") // second list row at 80x24
			}
			select {
			case i := <-selected:
				if i != 1 {
					t.Fatalf("selected %d", i)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("selection blocked")
			}
			close(stop)
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("busy reader blocked")
			}
			if source == "leader" && (len(saved) != 1 || saved[0].Text != "unfinished") || source == "slash" && len(saved) != 0 {
				t.Fatalf("draft after menu: %+v", saved)
			}
		})
	}
}
