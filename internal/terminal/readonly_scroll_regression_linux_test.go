//go:build linux

package terminal

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestInsertEmptyControlDExitsPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	p := DefaultBrowserPolicy()
	e.ModalEditing, e.BrowserPolicy = true, &p
	e.Transcript = func(int) string { return "short transcript" }
	done := make(chan error, 1)
	go func() { _, err := e.Read(nil, nil, nil); done <- err }()
	waitForPTYSequence(t, master, "short transcript")
	_, _ = unix.Write(master, []byte("i\x04"))
	select {
	case err := <-done:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("empty INSERT Ctrl+D = %v, want EOF", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("empty INSERT Ctrl+D did not return")
	}
}
func TestReadOnlyControlDScrollsPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	p := DefaultBrowserPolicy()
	e.BrowserPolicy = &p
	e.ReadOnlyComposer = "Read-only"
	e.Suggest = func(string) []Completion { return []Completion{{Value: "/quit", Label: "/quit Quit"}} }
	done := make(chan error, 1)
	go func() {
		done <- e.BrowseTranscript(func(int) string {
			var rows []string
			for i := 0; i < 80; i++ {
				rows = append(rows, fmt.Sprintf("readonly-line-%03d", i))
			}
			return strings.Join(rows, "\n")
		})
	}()
	waitForPTYSequence(t, master, "readonly-line-079")
	_, _ = unix.Write(master, []byte{21})
	waitForPTYSequence(t, master, "readonly-line-050")
	_, _ = unix.Write(master, []byte{4})
	waitForPTYSequence(t, master, "readonly-line-079")
	select {
	case err := <-done:
		t.Fatalf("Ctrl+D exited reader: %v", err)
	default:
	}
	_, _ = unix.Write(master, []byte(" qq"))
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("reader did not quit via menu")
	}
}
