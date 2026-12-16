package tabs

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/theme"
)

func TestBarShowsOnlyOpenTabsWithoutLifecycleSuffix(t *testing.T) {
	h, _ := testHost()
	h.width = 100
	row := ansi.Strip(h.bar())
	if strings.Count(row, "") != 1 {
		t.Fatalf("only active tab should show close glyph: %q", row)
	}
	if strings.Contains(row, "archived") {
		t.Fatalf("closed tab in bar: %q", row)
	}
	if strings.Contains(row, "running") || strings.Contains(row, "ready") || strings.Contains(row, "initializing") || strings.Contains(row, "failed") {
		t.Fatalf("lifecycle status leaked into bar: %q", row)
	}
	if !strings.Contains(row, "󰍜") || !strings.Contains(row, " + ") || !strings.Contains(row, " 󰈙 second  ") || strings.Count(row, "") != 1 {
		t.Fatalf("inactive spacing/control mismatch: %q", row)
	}
	if len(h.hits) != 2 || len(h.closeHits) != 1 || h.closeHits[0].id != h.active {
		t.Fatalf("tab=%v close=%v", h.hits, h.closeHits)
	}
}

func TestBarLifecycleStatusesOnlyAppearInList(t *testing.T) {
	h, c := testHost()
	h.width, h.height = 80, 4
	c.views[0].Status = "running"
	c.views[1].Status = "ready"
	c.views[2].Status = "failed"
	bar := ansi.Strip(h.bar())
	for _, status := range []string{"running", "ready", "failed"} {
		if strings.Contains(bar, status) {
			t.Fatalf("bar contains %q status: %q", status, bar)
		}
	}
	h.list = true
	var out strings.Builder
	if err := h.draw(&out); err != nil {
		t.Fatal(err)
	}
	list := ansi.Strip(out.String())
	for _, status := range []string{"running", "ready", "failed"} {
		if !strings.Contains(list, status) {
			t.Fatalf("list missing %q status: %q", status, list)
		}
	}
}

func TestBarHoverRevealsInactiveCloseAndClearsOnLeave(t *testing.T) {
	h, c := testHost()
	h.width = 100
	h.bar()
	if len(h.closeHits) != 1 {
		t.Fatalf("initial close hits = %v", h.closeHits)
	}
	inactive := h.hits[1]
	feed(h, fmt.Sprintf("\x1b[<35;%d;1M", inactive.end))
	if h.hovered != inactive.id {
		t.Fatalf("hovered = %q, want %q", h.hovered, inactive.id)
	}
	row := ansi.Strip(h.bar())
	if strings.Count(row, "") != 2 || len(h.closeHits) != 2 {
		t.Fatalf("hover did not reveal inactive close: %q / %v", row, h.closeHits)
	}
	feed(h, "\x1b[<35;10;2M")
	if h.hovered != "" || strings.Count(ansi.Strip(h.bar()), "") != 1 {
		t.Fatalf("leaving bar did not hide inactive close: hovered=%q bar=%q", h.hovered, ansi.Strip(h.bar()))
	}
	if len(c.actions) != 0 {
		t.Fatalf("hover dispatched actions: %v", c.actions)
	}
	feed(h, fmt.Sprintf("\x1b[<35;%d;1M", inactive.end))
	h.bar()
	close := h.closeHits[1]
	feed(h, fmt.Sprintf("\x1b[<0;%d;1M", close.end))
	if len(c.actions) != 1 || c.actions[0] != [2]string{"close", inactive.id} {
		t.Fatalf("hovered close did not hide that tab: %v", c.actions)
	}
}

func TestBarHoverAtCapacityKeepsHitTargetsStable(t *testing.T) {
	for _, motions := range []int{1, 6} {
		t.Run(fmt.Sprintf("motions=%d", motions), func(t *testing.T) {
			h, c := testHost()
			c.views = []View{{ID: "A", Name: "A", Open: true}, {ID: "B", Name: "B", Open: true}}
			c.active = "B"
			h.views, h.active = c.Views()
			h.width = 22
			initial := h.bar()
			hits, closes := fmt.Sprint(h.hits), fmt.Sprint(h.closeHits)
			for i := 0; i < motions; i++ {
				feed(h, "\x1b[<35;10;1M")
				row := h.bar()
				if row != initial || fmt.Sprint(h.hits) != hits || fmt.Sprint(h.closeHits) != closes {
					t.Errorf("hover %d moved layout: bar=%q hits=%v close=%v; want %q %s %s", i, ansi.Strip(row), h.hits, h.closeHits, ansi.Strip(initial), hits, closes)
				}
			}
			feed(h, "\x1b[<0;10;1M")
			if len(c.actions) != 1 || c.actions[0] != [2]string{"select", "A"} {
				t.Fatalf("unchanged-pointer click must select A, never close B: %v", c.actions)
			}
		})
	}
}

func TestBarUsesNeovimActiveAndInactiveGeometry(t *testing.T) {
	h, _ := testHost()
	h.views = []View{{ID: "main", Name: "Main.txt", Open: true}, {ID: "new", Name: "New.txt", Open: true}}
	h.active = "main"
	h.width = 80
	row := ansi.Strip(h.bar())
	if want := " 󰍜  󰈙 Main.txt     󰈙 New.txt   "; !strings.HasPrefix(row, want) || h.hits[0].end-h.hits[0].start != 16 || h.hits[1].end-h.hits[1].start != 13 {
		t.Fatalf("tab geometry differs from Neovim: %q / %v", row, h.hits)
	}
	if strings.Count(row, "") != 1 {
		t.Fatalf("inactive tab has close glyph: %q", row)
	}
}

func TestBarMiddleTruncatesNamesByDisplayCells(t *testing.T) {
	if got := middleTabName("ab界🙂cd", 7); got != "ab...cd" {
		t.Fatalf("wide grapheme truncation = %q", got)
	}
	h, _ := testHost()
	h.views = []View{{ID: "wide", Name: "abcdefghijklmnopqrstuvwxyz", Open: true}}
	h.active = "wide"
	h.width = 80
	row := ansi.Strip(h.bar())
	if !strings.Contains(row, "abcdefghi...rstuvwxyz") {
		t.Fatalf("middle truncation = %q", row)
	}
	if strings.Contains(row, "running") {
		t.Fatal("status suffix remains in truncated tab")
	}
}

func TestBlueBarMatchesNeovimTabLineFill(t *testing.T) {
	old := theme.Current()
	t.Cleanup(func() { theme.SetTheme(old) })
	theme.SetTheme(theme.Blue())
	h, _ := testHost()
	h.width = 80
	bar := h.bar()
	for _, sgr := range []string{
		"\x1b[0;38;2;255;255;85;48;2;0;0;170m",
		"\x1b[0;38;2;95;255;255;48;2;0;0;135m",
		"\x1b[0;38;2;170;170;170;48;2;0;0;170m",
		"\x1b[0;38;2;170;170;170;48;2;0;0;170m",
	} {
		if !strings.Contains(bar, sgr) {
			t.Fatalf("missing semantic tab surface %q in %q", sgr, bar)
		}
	}
}

func TestBarCloseRegionHidesOnly(t *testing.T) {
	h, c := testHost()
	h.width = 100
	h.bar()
	close := h.closeHits[0]
	feed(h, fmt.Sprintf("\x1b[<0;%d;1M", close.end))
	if h.closeID != close.id || len(c.actions) != 0 {
		t.Fatalf("close click prompt=%q actions=%v", h.closeID, c.actions)
	}
	feed(h, "1")
	if len(c.actions) != 1 || c.actions[0] != [2]string{"close", close.id} {
		t.Fatalf("close click actions=%v", c.actions)
	}
}
