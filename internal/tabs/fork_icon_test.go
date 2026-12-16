package tabs

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestBarForkIconAndReadableFallbackFit(t *testing.T) {
	for _, width := range []int{8, 16, 32, 80} {
		h, _ := testHost()
		h.views = []View{{ID: "normal", Name: "normal", Open: true}, {ID: "fork", Name: "分支界面", Open: true, Fork: true}}
		h.active, h.width = "fork", width
		row := ansi.Strip(h.bar())
		if ansi.StringWidth(row) != width {
			t.Fatalf("width %d: %q has width %d", width, row, ansi.StringWidth(row))
		}
		for _, hit := range append(h.hits, h.closeHits...) {
			if hit.start < 0 || hit.end > width || hit.start >= hit.end {
				t.Fatalf("width %d: invalid hit %+v", width, hit)
			}
		}
		if width == 80 && (!strings.Contains(row, "󰈙 normal") || !strings.Contains(row, "󰘬 fork 分支界面")) {
			t.Fatalf("missing distinct icons or fallback: %q", row)
		}
	}
}
