package terminal

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestViewportProgressAndScrollbar(t *testing.T) {
	for _, tc := range []struct{ top, visible, total, percent, start, height int }{
		{0, 20, 100, 0, 0, 4}, {40, 20, 100, 50, 8, 4}, {80, 20, 100, 100, 16, 4},
		{0, 20, 10, 100, 0, 0}, {99, 10, 100, 100, 9, 1}, {0, 1, 100, 0, 0, 1},
	} {
		if p := viewportProgress(tc.top, tc.visible, tc.total); p != tc.percent {
			t.Fatalf("progress %+v = %d", tc, p)
		}
		s, h := scrollbarThumb(tc.top, tc.visible, tc.total)
		if s != tc.start || h != tc.height {
			t.Fatalf("thumb %+v = %d,%d", tc, s, h)
		}
	}
	if viewportProgress(40, 20, 200) >= viewportProgress(40, 20, 100) {
		t.Fatal("growing document should reduce progress")
	}
}
func TestReadingProgressFooterNarrow(t *testing.T) {
	for _, w := range []int{4, 8, 20, 80} {
		line := ansi.Strip(RenderStatusBar(Footer{Model: "model", ReadingProgress: "50%"}, w))
		if ansi.StringWidth(line) > w || !strings.HasSuffix(line, "50%") {
			t.Fatalf("width %d: %q", w, line)
		}
	}
}

func TestScrollbarDragMapping(t *testing.T) {
	for _, tc := range []struct{ pointer, grab, visible, total, want int }{
		{-4, 0, 20, 100, 0}, {8, 0, 20, 100, 40},
		{10, 2, 20, 100, 40}, {40, 2, 20, 100, 80},
		{2, 0, 10, 5, 0},
	} {
		if got := scrollbarTop(tc.pointer, tc.grab, tc.visible, tc.total); got != tc.want {
			t.Fatalf("%+v: got %d", tc, got)
		}
	}
}
