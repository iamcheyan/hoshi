package terminal

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestKeyboardReadingReturnsToDraft(t *testing.T) {
	for _, tc := range []struct{ name, keys, focus string }{
		{"lines", "\x1b[1;5A\x1b[1;5A\x1b[1;5B\x1b[1;5B", "second"},
		{"pages", "\x1b[5~\x1b[6~", "first"},
		{"down", "\x1b[6~\x1b[6~", "last"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openScrollPTY(t)
			var out bytes.Buffer
			e := New(slave, &out)
			p := DefaultBrowserPolicy()
			e.BrowserPolicy = &p
			e.Color = true
			e.Transcript = func(int) string { return "first\nsecond\nthird\nlast" }
			e.CanScrollUp = func() bool { return false }
			done := make(chan []Part, 1)
			go func() { parts, _ := e.Read(nil, nil, nil); done <- parts }()
			waitForRawPTY(t, slave)
			if _, err := unix.Write(master, []byte("draft"+tc.keys+"i!\r")); err != nil {
				t.Fatal(err)
			}
			select {
			case parts := <-done:
				if len(parts) != 1 || parts[0].Text != "draft!" || !strings.Contains(out.String(), transcriptHighlightSeq()+tc.focus) {
					t.Fatalf("focus %s or draft missing: %v", tc.focus, parts)
				}
			case <-time.After(time.Second):
				t.Fatal("did not return to draft")
			}
		})
	}
}
