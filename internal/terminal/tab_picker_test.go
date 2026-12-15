package terminal

import (
	"bufio"
	"strings"
	"testing"
)

func TestInputParsesForkPickerKeys(t *testing.T) {
	for _, tc := range []struct {
		name, sequence string
		want           key
	}{
		{"kitty Ctrl+Enter", "\x1b[13;5u", keyCtrlEnter},
		{"modifyOtherKeys Ctrl+Enter", "\x1b[27;5;13~", keyCtrlEnter},
		{"Ctrl+T fallback", "\x14", 20},
		{"Alt+Enter stays follow-up", "\x1b\r", keyFollowUp},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := &input{r: bufio.NewReader(strings.NewReader(tc.sequence))}
			got, _, err := in.nextRaw()
			if err != nil || got != tc.want {
				t.Fatalf("got %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}
