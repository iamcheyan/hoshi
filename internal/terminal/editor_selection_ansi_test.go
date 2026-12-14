package terminal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/theme"
)

func TestHighlightSelectionReappliesColorsAfterSGR(t *testing.T) {
	style := "\x1b[" + theme.Current().VisualFG + ";" + theme.Current().VisualBG + "m"
	for _, sgr := range []string{"\x1b[31m", "\x1b[44m", "\x1b[39;49m", "\x1b[m", "\x1b[1;38;2;1;2;3;48;5;42m", "\x1b[38:2::1:2:3m"} {
		t.Run(sgr, func(t *testing.T) {
			row := "a" + sgr + "bcd\x1b[0m"
			got := highlightSelection(row, 0, 0, 1, 0, 2)
			if !strings.Contains(got, sgr+style+"bc") {
				t.Errorf("selection color not restored after SGR: %q", got)
			}
			if ansi.Strip(got) != "abcd" {
				t.Errorf("text changed: %q", got)
			}
			if !strings.Contains(got, "\x1b[0m"+ansi.Cut(row, 3, 4)) {
				t.Errorf("suffix original styling not restored: %q", got)
			}
		})
	}
}

func TestHighlightSelectionInlineStylesAndBoundaries(t *testing.T) {
	style := "\x1b[" + theme.Current().VisualFG + ";" + theme.Current().VisualBG + "m"
	row := "a界\x1b[31mB\x1b[44mC\x1b[0mD"
	got := highlightSelection(row, 0, 0, 1, 0, 4)
	for _, want := range []string{"界", "\x1b[31m" + style + "B", "\x1b[44m" + style + "C"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if ansi.Strip(got) != ansi.Strip(row) {
		t.Errorf("text changed: %q", got)
	}
	if got := highlightSelection(row, 1, 0, 1, 0, 4); got != row {
		t.Errorf("unselected row changed: %q", got)
	}
}
