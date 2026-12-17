package tabs

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/xpty"
)

type recordingPTY struct {
	xpty.Pty
	input strings.Builder
}

func (p *recordingPTY) Write(b []byte) (int, error) { return p.input.Write(b) }

func TestStandaloneEscapeEncoding(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		h, c := testHost()
		pty := &recordingPTY{}
		c.views[0].Session = &Session{PTY: pty, EncodeEscape: enabled}
		received := &pty.input
		feed(h, "\x1b")
		if received.Len() != 0 {
			t.Fatal("escape sent before decision")
		}
		h.consume(true)
		want := "\x1b"
		if enabled {
			want = "\x1b[27u"
		}
		if received.String() != want {
			t.Fatalf("enabled=%v got %q want %q", enabled, received.String(), want)
		}
		received.Reset()
		for _, chunk := range []string{"\x1b", "z", "\x1b[", "99", "~", "\x1b[200~", "\x1b", "\x1b[201~"} {
			feed(h, chunk)
		}
		if got, want := received.String(), "\x1bz\x1b[99~\x1b[200~\x1b\x1b[201~"; got != want {
			t.Fatalf("forwarded %q want %q", got, want)
		}
	}
}
