package terminal

import (
	"bytes"
	"strings"
	"testing"
)

func TestComposerExpandControlsAreRemoved(t *testing.T) {
	a := bottomAnchor{active: true, width: 80, height: 24, lines: 2, composer: 3}
	s := screen{anchor: &a, composer: 3, composerFocus: true}
	if got := s.composerControl(a.width); got != "" {
		t.Fatalf("composer control=%q", got)
	}
	if s.toggleComposer(keyExpandComposer, "") || s.expanded {
		t.Fatal("removed expansion control still toggles")
	}
}

func TestComposerDrawsWithoutExpansionButtons(t *testing.T) {
	for _, focused := range []bool{false, true} {
		var out bytes.Buffer
		a := bottomAnchor{active: true, width: 80, height: 24}
		s := screen{out: &out, fd: -1, anchor: &a, composer: 1, composerFocus: focused}
		if err := s.redraw(prompt, cellsFor("hello"), 5, nil); err != nil {
			t.Fatal(err)
		}
		for _, row := range s.composerRows {
			if strings.Contains(row, "[Expand]") || strings.Contains(row, "[Restore]") {
				t.Fatalf("unexpected button: %q", row)
			}
		}
	}
}
