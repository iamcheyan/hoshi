//go:build linux

package terminal

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestComposerSelectionPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing, e.BrowserPolicy = true, &policy
	e.Transcript = func(int) string { return "conversation" }
	done := make(chan []Part, 1)
	go func() { parts, _ := e.Read(nil, nil, nil); done <- parts }()
	waitForPTYSequence(t, master, "conversation")
	if _, err := unix.Write(master, []byte("iabc\x1b[1;2D\x1bc!\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case parts := <-done:
		if len(parts) != 1 || parts[0].Text != "ab!" {
			t.Fatalf("parts: %+v", parts)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("composer did not submit")
	}
}
