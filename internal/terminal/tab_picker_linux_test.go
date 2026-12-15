package terminal

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestTabPickerPTY(t *testing.T) {
	for _, tc := range []struct {
		name, keys string
		fork       bool
	}{
		{"restore", "two\r", false},
		{"fork", "two\x1b[13;5u", true},
		{"fallback", "two\x14", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openScrollPTY(t)
			e := New(slave, slave)
			forked := -1
			done := make(chan int, 1)
			go func() {
				idx, _ := e.SelectMenu("History", []Choice{{Label: "One"}, {Label: "Two"}}, MenuOptions{Fork: func(i int) { forked = i }})
				done <- idx
			}()
			waitForPTYSequence(t, master, "History")
			if _, err := unix.Write(master, []byte(tc.keys)); err != nil {
				t.Fatal(err)
			}
			select {
			case idx := <-done:
				if idx != 1 || (forked == 1) != tc.fork {
					t.Fatalf("selected=%d forked=%d", idx, forked)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("picker blocked")
			}
		})
	}
}

func TestBusyTabLeaderPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing, e.BrowserPolicy = true, &policy
	e.Transcript = func(int) string { return "conversation" }
	e.Suggest = func(string) []Completion { return []Completion{{Value: "/tabfork ", Label: "/tabfork Fork"}} }
	commands := make(chan string, 1)
	e.BusyCommand = func(cmd string) { commands <- cmd }
	stop, done := make(chan struct{}), make(chan error, 1)
	var saved []Part
	go func() {
		done <- e.WatchBusyBrowser(t.Context(), stop, nil, nil, nil, nil, &saved, func() func() { return func() {} })
	}()
	waitForPTYSequence(t, master, "conversation")
	if _, err := unix.Write(master, []byte(" pf")); err != nil {
		t.Fatal(err)
	}
	select {
	case cmd := <-commands:
		if cmd != "/tabfork" {
			t.Fatal(cmd)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("busy tab command blocked")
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
}
