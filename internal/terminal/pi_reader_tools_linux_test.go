//go:build linux

package terminal

import (
	"golang.org/x/sys/unix"
	"testing"
	"time"
)

func TestLiveReaderCtrlOTogglesToolDetails(t *testing.T) {
	master, slave := openScrollPTY(t)
	editor := New(slave, slave)
	policy := DefaultBrowserPolicy()
	editor.BrowserPolicy = &policy
	editor.LiveTranscript = true
	done := make(chan error, 1)
	go func() {
		done <- editor.BrowseTranscript(func(int) string {
			if editor.ReadOnlyToolsExpanded {
				return "expanded tool details"
			}
			return "collapsed tool summary"
		})
	}()
	waitForPTYSequence(t, master, "collapsed tool summary")
	if _, err := unix.Write(master, []byte{15}); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "expanded tool details")
	if _, err := unix.Write(master, []byte{15}); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "collapsed tool summary")
	if _, err := unix.Write(master, []byte("q")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reader did not exit")
	}
}
