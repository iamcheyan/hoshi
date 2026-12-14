//go:build linux

package terminal

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestComposerEscapeTimingAndWideSelectionPTY(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps []string
		delay time.Duration
		want  string
	}{
		{"standalone escape", []string{"abc\x1b", "a\r"}, 120 * time.Millisecond, "abca"},
		{"split alt selection", []string{"abc\x1b", "aX\r"}, 10 * time.Millisecond, "X"},
		{"wide grapheme selection", []string{"a界🙂\x1b[1;2D\x1b[1;2DX\r"}, 0, "aX"},
		{"unavailable image paste", []string{"abc\x1ba\x07\r"}, 0, "abc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openScrollPTY(t)
			e := New(slave, slave)
			done := make(chan []Part, 1)
			go func() { parts, _ := e.Read(nil, nil, nil); done <- parts }()
			waitForRawPTY(t, slave)
			for i, step := range tc.steps {
				if i > 0 {
					time.Sleep(tc.delay)
				}
				if _, err := unix.Write(master, []byte(step)); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case parts := <-done:
				if len(parts) != 1 || parts[0].Text != tc.want {
					t.Fatalf("got %+v, want %q", parts, tc.want)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("draft was not submitted")
			}
		})
	}
}
