package terminal

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestRightHintFormatting(t *testing.T) {
	row := ansi.Strip(formatChoiceRow("[Pi] PI TEST · model\x005m", 75, true, false))
	if !strings.Contains(row, "[Pi] PI TEST") || !strings.HasSuffix(strings.TrimSpace(row), "5m") {
		t.Fatalf("right hint not at row end: %q", row)
	}
	if visibleWidth(row) > 75 {
		t.Fatalf("row exceeds width: %d %q", visibleWidth(row), row)
	}
}

func TestSelectedChoiceFitsNarrowTerminalWithSeparateHint(t *testing.T) {
	for _, width := range []int{2, 14, 40} {
		row := ansi.Strip(formatChoiceRow("配色テーマを切り替え\x00現在のテーマ", width, true, true))
		if got := visibleWidth(row); got > width {
			t.Errorf("width %d, got %d: %q", width, got, row)
		}
		if width >= 14 && !strings.HasPrefix(row, " → ") {
			t.Errorf("missing selection marker: %q", row)
		}
	}
}
