//go:build linux

package terminal

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestScrollbarSurvivesFullWidthRowsPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 40, Row: 12}); err != nil {
		t.Fatal(err)
	}
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing, e.BrowserPolicy = true, &policy
	e.Transcript = func(int) string {
		var lines []string
		for i := 0; i < 40; i++ {
			lines = append(lines, fmt.Sprintf("%03d%s", i, strings.Repeat("x", 37)))
		}
		return strings.Join(lines, "\n")
	}
	done := make(chan struct{})
	go func() { _, _ = e.Read(nil, nil, nil); close(done) }()
	frame := waitForPTYSequence(t, master, "039")
	if !strings.Contains(frame, "░") || !strings.Contains(frame, "█") {
		t.Fatalf("scrollbar missing over full-width rows: %q", frame)
	}
	if _, err := unix.Write(master, []byte{21}); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "032")
	// Drag the scrollbar to the beginning, then wheel down through wrapped rows.
	if _, err := unix.Write(master, []byte("\x1b[<0;40;10M\x1b[<32;40;1M\x1b[<0;40;1m")); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "000")
	if _, err := unix.Write(master, []byte("\x1b[<65;10;5M")); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "006")
	_, _ = unix.Write(master, []byte("iok\r"))
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("editor did not exit")
	}
}
