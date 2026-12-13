//go:build linux

package terminal

import (
	"golang.org/x/sys/unix"
	"strings"
	"testing"
	"time"
)

func TestInteractiveBlankNotSubmitted(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing = true
	e.BrowserPolicy = &policy
	e.Transcript = func(int) string { return "conversation" }
	done := make(chan []Part, 1)
	go func() { p, _ := e.Read(nil, nil, nil); done <- p }()
	waitForPTYSequence(t, master, "conversation")
	if _, err := unix.Write(master, []byte("i  \r")); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-done:
		t.Fatalf("blank submitted: %+v", p)
	case <-time.After(200 * time.Millisecond):
	}
	if _, err := unix.Write(master, []byte("hello\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-done:
		if len(p) != 1 || strings.TrimSpace(p[0].Text) != "hello" {
			t.Fatalf("parts: %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("message not submitted")
	}
}
