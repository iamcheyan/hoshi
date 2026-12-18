//go:build linux

package terminal

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestModalEmptyConversationStartsWithFirstLineHighlighted(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing, e.Color = true, true
	e.BrowserPolicy = &policy
	e.Transcript = func(int) string { return "" }
	done := make(chan struct{})
	go func() { _, _ = e.Read(nil, nil, nil); close(done) }()
	output := waitForPTYSequence(t, master, "\x1b[?2026l")
	if !strings.Contains(output, transcriptHighlightSeq()) {
		t.Fatalf("empty conversation did not highlight its first line: %q", output)
	}
	if _, err := unix.Write(master, []byte("ihello\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("prompt did not submit")
	}
}

func TestModalInitialCursorHiddenUntilNavigation(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing = true
	e.Color = true
	e.BrowserPolicy = &policy
	e.Transcript = func(int) string { return "initial-document" }
	done := make(chan struct{})
	go func() { _, _ = e.Read(nil, nil, nil); close(done) }()
	output := waitForPTYSequence(t, master, "initial-document")
	if strings.Contains(output, "\x1b[30;47m") || strings.Contains(output, transcriptHighlightSeq()) {
		t.Fatalf("initial cursor visible: %q", output)
	}
	if _, err := unix.Write(master, []byte("l")); err != nil {
		t.Fatal(err)
	}
	output = waitForPTYSequence(t, master, "\x1b[30;47m")
	if !strings.Contains(output, transcriptHighlightSeq()) {
		t.Fatalf("missing cursor line: %q", output)
	}
	if _, err := unix.Write(master, []byte{0x1b}); err != nil {
		t.Fatal(err)
	}
	output = waitForPTYSequence(t, master, "initial-document")
	if strings.Contains(output, "\x1b[30;47m") || strings.Contains(output, transcriptHighlightSeq()) {
		t.Fatalf("cursor or current-line highlight remains after Esc: %q", output)
	}
	if _, err := unix.Write(master, []byte("l")); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "\x1b[30;47m")
	if _, err := unix.Write(master, []byte("ihello\r")); err != nil {
		t.Fatal(err)
	}
	<-done
}
