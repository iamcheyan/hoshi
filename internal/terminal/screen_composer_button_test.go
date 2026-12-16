package terminal

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestComposerButtonHitTargetAndKeyboardFallback(t *testing.T) {
	a := bottomAnchor{active: true, width: 80, height: 24, lines: 2, composer: 3}
	s := screen{anchor: &a, composer: 3, composerFocus: true, manualScroll: true}
	for _, event := range []struct {
		k    key
		text string
	}{
		{keyMousePress, "71;20"}, // left of button
		{keyMousePress, "75;19"}, // above composer
		{keyMousePress, "75;21"}, // below first row
		{keyMousePress, "81;20"}, // outside screen
		{keyMouseDrag, "75;20"},
		{keyMouseRelease, "75;20"},
	} {
		if s.toggleComposer(event.k, event.text) {
			t.Fatalf("unexpected toggle for %+v", event)
		}
	}
	if !s.toggleComposer(keyMousePress, "72;20") || !s.expanded || s.manualScroll {
		t.Fatal("button did not expand/reset viewport")
	}
	if !s.toggleComposer(keyExpandComposer, "") || s.expanded {
		t.Fatal("Alt+Z did not restore")
	}
	a.width = 12
	if s.composerControl(a.width) != "" || s.toggleComposer(keyMousePress, "12;20") {
		t.Fatal("narrow terminal has an invalid button target")
	}
	if !s.toggleComposer(keyExpandComposer, "") {
		t.Fatal("narrow terminal lost keyboard expansion")
	}
	s.composer = 0
	if s.toggleComposer(keyExpandComposer, "") {
		t.Fatal("inline prompt expanded")
	}
}

func TestComposerButtonDoesNotCoverDraftOrPlaceholder(t *testing.T) {
	for _, color := range []bool{false, true} {
		for _, text := range []string{"", strings.Repeat("界", 100), "first\nsecond"} {
			t.Run(fmt.Sprintf("color=%t/len=%d", color, len(text)), func(t *testing.T) {
				var out bytes.Buffer
				a := bottomAnchor{active: true, width: 80, height: 24}
				s := screen{out: &out, fd: -1, anchor: &a, composer: 1, composerFocus: true, color: color, placeholder: strings.Repeat("placeholder ", 20)}
				cells := cellsFor(text)
				if err := s.redraw(prompt, cells, len(cells), nil); err != nil {
					t.Fatal(err)
				}
				first := ansi.Strip(s.composerRows[0])
				if ansi.StringWidth(first) != 80 || !strings.HasSuffix(first, "[Expand] ") {
					t.Fatalf("button row = %q", first)
				}
				for _, row := range s.composerRows {
					if ansi.StringWidth(row) > 80 {
						t.Fatalf("composer overflow: %q", row)
					}
				}
				if s.draftWidth >= 80 {
					t.Fatal("draft layout did not reserve button space")
				}
				s.expanded = true
				if err := s.redraw(prompt, cells, len(cells), nil); err != nil {
					t.Fatal(err)
				}
				if !strings.HasSuffix(ansi.Strip(s.composerRows[0]), "[Restore]") {
					t.Fatal("expanded button label was not updated")
				}
			})
		}
	}
}

func TestComposerControlOnlyVisibleWhileEditing(t *testing.T) {
	var out bytes.Buffer
	a := bottomAnchor{active: true, width: 80, height: 24}
	s := screen{out: &out, fd: -1, anchor: &a, composer: 1}
	for _, focused := range []bool{false, true, false} {
		s.composerFocus = focused
		if err := s.redraw(prompt, nil, 0, nil); err != nil {
			t.Fatal(err)
		}
		shown := strings.Contains(ansi.Strip(s.composerRows[0]), "[Expand]")
		if shown != focused {
			t.Fatalf("focused=%t: composer row %q", focused, s.composerRows[0])
		}
	}
}
