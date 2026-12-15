package tabs

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestBarShowsOnlyOpenTabsAndStatus(t *testing.T) {
	h, _ := testHost()
	h.width = 100
	row := ansi.Strip(h.bar())
	if strings.Contains(row, "archived") {
		t.Fatalf("closed tab in bar: %q", row)
	}
	if !strings.Contains(row, "running") || !strings.Contains(row, "ready") {
		t.Fatalf("missing status text: %q", row)
	}
	if len(h.hits) != 2 {
		t.Fatalf("click targets=%v", h.hits)
	}
}
