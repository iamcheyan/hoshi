//go:build linux

package terminal

import (
	"context"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestBusyCtrlCClearsDraftBeforeInterrupt(t *testing.T) {
	for _, normal := range []bool{false, true} {
		t.Run(map[bool]string{false: "insert", true: "normal"}[normal], func(t *testing.T) {
			master, slave := openScrollPTY(t)
			e := New(slave, slave)
			policy := DefaultBrowserPolicy()
			e.ModalEditing = true
			e.BrowserPolicy = &policy
			e.Transcript = func(int) string { return "conversation" }
			e.BusyQueue = func([]Part, bool) {}
			saved := []Part{{Text: "draft-marker"}}
			stop := make(chan struct{})
			done := make(chan error, 1)
			interrupted := make(chan struct{}, 1)
			go func() {
				done <- e.WatchBusyBrowser(context.Background(), stop, nil, nil, nil, func() { interrupted <- struct{}{} }, &saved, func() func() { return func() {} })
			}()
			waitForPTYSequence(t, master, "conversation")
			if !normal {
				if _, err := unix.Write(master, []byte("i")); err != nil {
					t.Fatal(err)
				}
				time.Sleep(100 * time.Millisecond)
			}
			if _, err := unix.Write(master, []byte{3}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-interrupted:
				t.Fatal("interrupted before clearing draft")
			case <-time.After(150 * time.Millisecond):
			}
			if _, err := unix.Write(master, []byte{3}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-interrupted:
			case <-time.After(time.Second):
				t.Fatal("second Ctrl+C did not interrupt")
			}
			close(stop)
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("watcher did not stop")
			}
			if len(saved) != 0 {
				t.Fatalf("draft retained: %+v", saved)
			}
		})
	}
}
func TestIdleCtrlCClearsDraftWithoutLeavingEditor(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	p := DefaultBrowserPolicy()
	e.ModalEditing = true
	e.BrowserPolicy = &p
	e.Transcript = func(int) string { return "conversation" }
	done := make(chan []Part, 1)
	go func() { parts, _ := e.Read(nil, nil, nil); done <- parts }()
	waitForPTYSequence(t, master, "conversation")
	_, _ = unix.Write(master, []byte("idraft\x03\x03new\r"))
	select {
	case parts := <-done:
		if len(parts) != 1 || strings.TrimSpace(parts[0].Text) != "new" {
			t.Fatalf("parts=%+v", parts)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("editor did not submit")
	}
}
