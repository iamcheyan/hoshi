package terminal

import (
	"context"
	"golang.org/x/sys/unix"
	"testing"
	"time"
)

func TestColonCommandPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing, e.BrowserPolicy = true, &policy
	e.Transcript = func(int) string { return "conversation" }
	e.Suggest = func(s string) []Completion {
		if s == "/s" {
			return []Completion{{Value: "/session ", Label: "/session Info"}, {Value: "/settings ", Label: "/settings Options"}}
		}
		return nil
	}
	for _, tc := range []struct{ keys, want string }{{":s\t\t\r", "/settings"}, {":\x1b[A\r", "/settings"}, {":q\r", "/q"}, {":discard\x1b:hep\x1b[Dl\r", "/help"}} {
		done := make(chan []Part, 1)
		go func() {
			p, err := e.Read([]Part{{Text: "draft"}}, nil, nil)
			if err != nil {
				t.Error(err)
			}
			done <- p
		}()
		waitForPTYSequence(t, master, "conversation")
		if _, err := unix.Write(master, []byte(tc.keys)); err != nil {
			t.Fatal(err)
		}
		select {
		case p := <-done:
			if len(p) != 1 || !p[0].FromReader || p[0].Text != tc.want {
				t.Fatalf("%q: %+v", tc.keys, p)
			}
		case <-time.After(time.Second):
			t.Fatalf("no command for %q", tc.keys)
		}
		if d := e.TakeReaderDraft(); len(d) != 1 || d[0].Text != "draft" {
			t.Fatalf("draft %+v", d)
		}
	}
}

func TestColonBusyPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing, e.BrowserPolicy = true, &policy
	e.Transcript = func(int) string { return "conversation" }
	commands := make(chan string, 3)
	e.BusyCommand = func(s string) { commands <- s }
	stop := make(chan struct{})
	done := make(chan error, 1)
	var saved []Part
	go func() {
		done <- e.WatchBusyBrowser(context.Background(), stop, nil, nil, nil, func() {}, &saved, func() func() { return func() {} })
	}()
	waitForPTYSequence(t, master, "conversation")
	if _, err := unix.Write(master, []byte(":settings\r:help\r:q\r")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/settings", "/help", "/q"} {
		select {
		case got := <-commands:
			if got != want {
				t.Errorf("got %q want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Errorf("missing %s", want)
		}
	}
	close(stop)
	select {
	case err := <-done:
		if err != nil || len(saved) != 0 {
			t.Fatalf("%v draft %+v", err, saved)
		}
	case <-time.After(time.Second):
		t.Fatal("busy reader did not stop")
	}
}
