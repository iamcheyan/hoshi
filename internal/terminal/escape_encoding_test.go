package terminal

import (
	"bufio"
	"strings"
	"testing"
)

func TestEncodedEscapeAndFollowingInput(t *testing.T) {
	in := &input{r: bufio.NewReader(strings.NewReader("\x1b[27ua\x1b[27;2u\x1bO27u"))}
	for _, want := range []struct {
		k    key
		text string
	}{{0x1b, ""}, {keyText, "a"}, {keyIgnore, ""}, {keyIgnore, ""}} {
		k, text, err := in.nextRaw()
		if err != nil || k != want.k || text != want.text {
			t.Fatalf("got %v %q %v; want %v %q", k, text, err, want.k, want.text)
		}
	}
}

func TestChallengeEscapeRejectsUnknownSequences(t *testing.T) {
	for _, tc := range []struct{ seq, want string }{
		{"\x1b[", "pending"}, {"\x1b[A", "up"}, {"\x1b[B", "down"}, {"\x1b[5", "pending"}, {"\x1b[5~", "pageup"}, {"\x1b[6~", "pagedown"},
		{"\x1b[2", "deny"}, {"\x1b[27u", "deny"}, {"\x1bx", "deny"},
	} {
		if got := challengeEscape(tc.seq); got != tc.want {
			t.Errorf("%q: %s, want %s", tc.seq, got, tc.want)
		}
	}
}
