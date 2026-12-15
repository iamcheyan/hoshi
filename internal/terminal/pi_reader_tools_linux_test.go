//go:build linux

package terminal

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestLiveReaderCtrlOClearsSelections(t *testing.T) {
	for _, tc := range []struct {
		name, keys string
		copies     int
	}{
		{"visual", "ggvjy", 1},
		{"linewise", "ggVjy", 1},
		{"message", "ggny", 1},
		{"mouse release", "\x1b[<0;1;1M\x1b[<32;4;2M\x1b[<0;4;2m", 1},
		{"mouse drag", "\x1b[<0;1;1M\x1b[<32;4;2M", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openScrollPTY(t)
			editor := New(slave, slave)
			policy := DefaultBrowserPolicy()
			editor.BrowserPolicy = &policy
			editor.LiveTranscript = true
			var copied []string
			editor.TranscriptCopy = func(s string) error { copied = append(copied, s); return nil }
			done := make(chan error, 1)
			go func() {
				done <- editor.BrowseTranscript(func(int) string {
					if editor.ReadOnlyToolsExpanded {
						return "› prompt\nexpanded tool details\nextra row\n✦ reply\ntail"
					}
					return "› prompt\ncollapsed tool summary\n✦ reply\ntail"
				})
			}()
			waitForPTYSequence(t, master, "collapsed tool summary")
			if _, err := unix.Write(master, []byte(tc.keys+"\x0f")); err != nil {
				t.Fatal(err)
			}
			waitForPTYSequence(t, master, "expanded tool details")
			if _, err := unix.Write(master, []byte("yq")); err != nil {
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
			if len(copied) != tc.copies || editor.mouseSelecting {
				t.Fatalf("stale selection survived projection: copies=%q, mouseSelecting=%v", copied, editor.mouseSelecting)
			}
		})
	}
}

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
