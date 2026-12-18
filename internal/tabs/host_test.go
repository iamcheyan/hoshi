package tabs

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	cvt "charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
)

type fakeController struct {
	views      []View
	active     string
	tabBarMode string
	actions    [][2]string
	sizes      [][2]int
	ticks      int
	tick       func() bool
}

func (c *fakeController) Views() ([]View, string) { return c.views, c.active }
func (c *fakeController) TabBarMode() string      { return c.tabBarMode }
func (c *fakeController) Action(a, id string) {
	c.actions = append(c.actions, [2]string{a, id})
	if a == "select" {
		c.active = id
		for i := range c.views {
			if c.views[i].ID == id {
				c.views[i].Open = true
			}
		}
	}
	if a == "dismiss" {
		for i := range c.views {
			if c.views[i].ID == id {
				c.views[i].Message = ""
			}
		}
	}
}
func (c *fakeController) Resize(w, h int) { c.sizes = append(c.sizes, [2]int{w, h}) }
func (c *fakeController) Tick() bool {
	c.ticks++
	if c.tick != nil {
		return c.tick()
	}
	return false
}
func testHost() (*host, *fakeController) {
	c := &fakeController{views: []View{{ID: "one", Name: "日本語の長いタブ", Open: true, Status: "running"}, {ID: "two", Name: "second", Open: true, Status: "ready"}, {ID: "closed", Name: "archived", Status: "failed"}}, active: "one", tabBarMode: "show"}
	return &host{controller: c, views: c.views, active: c.active, width: 40, height: 5, chrome: 1, contentWidth: 40, contentHeight: 4}, c
}
func feed(h *host, s string) { h.pending = append(h.pending, []byte(s)...); h.consume(false) }

func TestShortcutsAndSwitching(t *testing.T) {
	for key, action := range map[string]string{"n": "new", "f": "fork", "w": "close", "d": "diff", "q": "quit", "s": "stop", "r": "retry"} {
		h, c := testHost()
		if key == "w" {
			c.views[0].Status = "idle"
		}
		feed(h, "\x1b"+key)
		if len(c.actions) != 1 || c.actions[0] != [2]string{action, "one"} {
			t.Fatalf("%s: %v", key, c.actions)
		}
	}
	h, c := testHost()
	feed(h, "\x1b[1;3C")
	feed(h, "\x1b[1;3C")
	feed(h, "\x1b[1;3D")
	if c.active != "two" || len(c.actions) != 3 {
		t.Fatalf("switching: %v, %s", c.actions, c.active)
	}
	feed(h, "\x03")
	if len(c.actions) != 3 {
		t.Fatal("Ctrl+C became a host action")
	}
}
func TestTabBarModeResizesContent(t *testing.T) {
	for _, tt := range []struct {
		name string
		mode string
		open int
		want int
	}{
		{name: "auto one tab", mode: "auto", open: 1, want: 0},
		{name: "auto multiple tabs", mode: "auto", open: 2, want: 1},
		{name: "always show", mode: "show", open: 1, want: 1},
		{name: "always hide", mode: "hide", open: 2, want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, c := testHost()
			h.chrome = 0
			h.contentHeight = 0
			c.tabBarMode = tt.mode
			for i := range c.views {
				c.views[i].Open = i < tt.open
			}
			h.views = c.views
			h.refreshLayout()
			if got := h.chrome; got != tt.want {
				t.Fatalf("chrome rows=%d want %d", got, tt.want)
			}
			if len(c.sizes) != 1 || c.sizes[0][1] != h.height-tt.want {
				t.Fatalf("content resize=%v chrome=%d", c.sizes, tt.want)
			}
		})
	}
}

func TestListReopensClosedAndScrolls(t *testing.T) {
	h, c := testHost()
	h.height = 3
	feed(h, "\x1bt\x1b[B\x1b[B")
	var out bytes.Buffer
	if err := h.draw(&out); err != nil {
		t.Fatal(err)
	}
	if h.listOffset != 1 || !strings.Contains(ansi.Strip(out.String()), "closed") {
		t.Fatalf("list: %q offset %d", out.String(), h.listOffset)
	}
	feed(h, "\r")
	if c.active != "closed" || !c.views[2].Open || h.list {
		t.Fatalf("reopen: %#v", c)
	}
}
func TestBarNarrowWidthsAndActiveVisibility(t *testing.T) {
	h, _ := testHost()
	h.active = "two"
	for w := 1; w < 80; w++ {
		h.width = w
		bar := h.bar()
		if ansi.StringWidth(bar) != w {
			t.Fatalf("width %d: %q (%d)", w, bar, ansi.StringWidth(bar))
		}
		stripped := ansi.Strip(bar)
		wantControl := "+"
		if w >= 3 {
			wantControl = " + "
		}
		if !strings.HasSuffix(stripped, wantControl) {
			t.Fatalf("missing new control at width %d: %q", w, bar)
		}
	}
	h.width = 18
	if !strings.Contains(ansi.Strip(h.bar()), "s...") {
		t.Fatal("active tab name not visible at narrow width")
	}
}
func TestMouseTabBoundaryAndPlusControl(t *testing.T) {
	h, c := testHost()
	h.width = 100
	h.bar()
	feed(h, "\x1b[<0;3;1M")
	if !h.list || len(c.actions) != 0 {
		t.Fatalf("left control boundary: list=%t actions=%v", h.list, c.actions)
	}
	feed(h, "\x1b")
	h.consume(true)
	h.bar()
	feed(h, "\x1b[<0;4;1M")
	if h.list || len(c.actions) != 1 || c.actions[0] != [2]string{"select", "one"} {
		t.Fatalf("first tab boundary: list=%t actions=%v", h.list, c.actions)
	}
	for _, x := range []int{98, 99, 100} {
		h, c = testHost()
		h.width = 100
		h.bar()
		feed(h, fmt.Sprintf("\x1b[<0;%d;1M", x))
		if len(c.actions) != 1 || c.actions[0] != [2]string{"new", "one"} {
			t.Fatalf("plus cell %d actions=%v", x, c.actions)
		}
	}
}

func TestMouseChromeAndMalformedInput(t *testing.T) {
	h, c := testHost()
	h.bar()
	feed(h, "\x1b[<0;40;1M")
	feed(h, "\x1b[<0;1;1M")
	if !h.list || c.actions[0][0] != "new" {
		t.Fatalf("chrome: %v", c.actions)
	}
	feed(h, "\x1b[<0;8;4M")
	if c.active != "closed" || h.list {
		t.Fatalf("click reopen: %v", c.actions)
	}
	before := len(c.actions)
	feed(h, "\x1b[<0;999;1M")
	feed(h, "\x1b[<x;1;1M")
	if len(c.actions) != before {
		t.Fatal("invalid mouse dispatched")
	}
}
func TestMessageScrollingAndDismiss(t *testing.T) {
	h, c := testHost()
	c.views[0].Message = "first\n+added\n-removed\nlast\nend"
	h.height = 3
	var out bytes.Buffer
	_ = h.draw(&out)
	if !strings.Contains(ansi.Strip(out.String()), "first") {
		t.Fatal("missing message")
	}
	feed(h, "\x1b[6~")
	out.Reset()
	_ = h.draw(&out)
	if h.scroll != 1 && h.scroll != 2 {
		t.Fatalf("scroll=%d", h.scroll)
	}
	feed(h, "G")
	_ = h.draw(&out)
	if h.scroll != 3 {
		t.Fatalf("end scroll=%d", h.scroll)
	}
	feed(h, "\x1b")
	if len(c.actions) != 0 {
		t.Fatal("premature standalone Escape")
	}
	h.consume(true)
	if c.actions[0] != [2]string{"dismiss", "one"} {
		t.Fatalf("dismiss: %v", c.actions)
	}
}
func TestFrameUsesAbsoluteRowsAndRestoresChildCursor(t *testing.T) {
	h, c := testHost()
	h.width = 8
	h.height = 4
	e := cvt.NewSafeEmulator(8, 3)
	_, _ = e.Write([]byte("\x1b[31mred\x1b[0m\x1b[3;8HZ\x1b[2;4H\x1b[6 q"))
	c.views[0].Session = &Session{Screen: e}
	var output bytes.Buffer
	if err := h.draw(&output); err != nil {
		t.Fatal(err)
	}
	// Replay the exact output into a physical-terminal emulator with wrapping
	// disabled, as Run configures it. Newlines in Render must never move rows.
	physical := cvt.NewEmulator(8, 4)
	_, _ = physical.Write([]byte("\x1b[?7l" + output.String()))
	if cell := physical.CellAt(0, 1); cell.Content != "r" || cell.Style.Fg == nil {
		t.Fatalf("red cell=%#v; output=%q", cell, output.String())
	}
	if cell := physical.CellAt(7, 3); cell.Content != "Z" {
		t.Fatalf("bottom-right=%#v; output=%q", cell, output.String())
	}
	if p := physical.CursorPosition(); p.X != 3 || p.Y != 2 {
		t.Fatalf("cursor=%v", p)
	}
	if physical.CursorHidden() {
		t.Fatal("child cursor hidden")
	}
	output.Reset()
	_ = h.draw(&output)
	if output.Len() != 0 {
		t.Fatalf("idle frame writes %q", output.String())
	}
	_, _ = e.Write([]byte("\x1b[?25l"))
	_ = h.draw(&output)
	if !strings.Contains(output.String(), "\x1b[?25l") {
		t.Fatal("cursor-only change missing")
	}
}
func TestFragmentedSequences(t *testing.T) {
	h, c := testHost()
	for _, chunk := range []string{"\x1b", "[1;", "3", "C"} {
		feed(h, chunk)
	}
	if c.active != "two" || len(h.pending) != 0 {
		t.Fatalf("fragmented shortcut: %v pending %q", c.actions, h.pending)
	}
	feed(h, "\x1b[200~\x1bn\x1b[20")
	if !h.paste {
		t.Fatal("paste ended early")
	}
	feed(h, "1~")
	if h.paste || len(c.actions) != 1 {
		t.Fatalf("paste executed shortcut: %v", c.actions)
	}
}

func TestAltArrowKeepsLeadingEscapeAndFragments(t *testing.T) {
	h, c := testHost()
	for _, chunk := range []string{"\x1b", "\x1b", "[", "D"} {
		feed(h, chunk)
	}
	if c.active != "two" || len(c.actions) != 1 || len(h.pending) != 0 {
		t.Fatalf("alt-left: actions=%v active=%q pending=%q", c.actions, c.active, h.pending)
	}
}

func TestEscapeThenAltShortcutDoesNotLoseShortcut(t *testing.T) {
	h, c := testHost()
	feed(h, "\x1b\x1bn")
	if len(c.actions) != 1 || c.actions[0] != [2]string{"new", "one"} {
		t.Fatalf("escape plus alt-n: actions=%v pending=%q", c.actions, h.pending)
	}
}

func TestMetaArrowsAtEveryReadBoundary(t *testing.T) {
	for _, key := range []string{"\x1b\x1b[D", "\x1b\x1b[C", "\x1b[1;3D", "\x1b[1;3C"} {
		for split := 0; split <= len(key); split++ {
			h, c := testHost()
			feed(h, key[:split])
			feed(h, key[split:])
			if c.active != "two" || len(c.actions) != 1 || len(h.pending) != 0 {
				t.Fatalf("key=%q split=%d actions=%v pending=%q", key, split, c.actions, h.pending)
			}
		}
	}
}

func TestClipboardOnlyFromActiveChildAndOnlyOnce(t *testing.T) {
	h, c := testHost()
	for i := 0; i < 2; i++ {
		c.views[i].Session = &Session{Screen: cvt.NewSafeEmulator(40, 4), clipboard: []byte("\x1b]52;c;SGVsbG8=\a")}
		defer c.views[i].Session.Screen.Close()
	}
	var out bytes.Buffer
	if err := h.draw(&out); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "\x1b]52;") != 1 {
		t.Fatalf("clipboard output=%q", out.String())
	}
	h.active = "two"
	out.Reset()
	if err := h.draw(&out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\x1b]52;") {
		t.Fatal("hidden clipboard request replayed on activation")
	}
}

func BenchmarkIdleSessionRender(b *testing.B) {
	s := &Session{Screen: cvt.NewSafeEmulator(120, 40), closed: make(chan struct{})}
	defer s.Screen.Close()
	_, _ = s.Screen.Write([]byte(strings.Repeat("\x1b[31mstyled content\x1b[0m\r\n", 40)))
	_ = s.render()
	b.Run("cached", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = s.render()
		}
	})
	b.Run("full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = s.Render()
		}
	})
}

func TestOSC52Validation(t *testing.T) {
	for _, data := range []string{"52;c;SGVsbG8=", "52;;", "52;p;YQ=="} {
		if !safeOSC52([]byte(data)) {
			t.Fatalf("valid clipboard rejected %q", data)
		}
	}
	for _, data := range []string{"52;c;?", "52;c;invalid", "52;c;YQ==\x1b[2J", "52;evil;YQ==", "52;c;" + strings.Repeat("A", 1024*1024+1)} {
		if safeOSC52([]byte(data)) {
			t.Fatalf("unsafe clipboard accepted %q", data[:min(len(data), 40)])
		}
	}
}

func TestListOverlayClicksAltSwitchAndEmptyListBounds(t *testing.T) {
	h, c := testHost()
	h.active = "two"
	c.active = "two"
	h.bar()

	// Clicking the menu control must open the list and highlight the active tab.
	feed(h, "\x1b[<0;1;1M")
	if !h.list || h.listIndex != 1 {
		t.Fatalf("click menu: list=%v listIndex=%d", h.list, h.listIndex)
	}
	// Clicking a tab in the bar while list is open must select it and close list.
	if len(h.hits) == 0 {
		t.Fatal("expected tab hits")
	}
	hit := h.hits[0]
	feed(h, fmt.Sprintf("\x1b[<0;%d;1M", hit.start+1))
	if h.list || c.active != hit.id {
		t.Fatalf("click tab in bar: list=%v active=%q want=%q", h.list, c.active, hit.id)
	}
	// Clicking close icon while list is open must close list and dispatch "close".
	h.list = true
	if len(h.closeHits) == 0 {
		t.Fatal("expected close hits")
	}
	ch := h.closeHits[0]
	feed(h, fmt.Sprintf("\x1b[<0;%d;1M", ch.end))
	if h.list || c.actions[len(c.actions)-1] != [2]string{"close", ch.id} {
		t.Fatalf("click close: list=%v actions=%v", h.list, c.actions)
	}
	// Clicking "+" while list is open must close list and dispatch "new".
	h.list = true
	feed(h, "\x1b[<0;40;1M")
	if h.list || c.actions[len(c.actions)-1][0] != "new" {
		t.Fatalf("click +: list=%v actions=%v", h.list, c.actions)
	}
	// Alt+Right while list is open must close list and switch tabs.
	h.list = true
	feed(h, "\x1b[1;3C")
	if h.list {
		t.Fatal("Alt+Right left list open")
	}
	// Scrolling down on an empty list must not produce a negative listIndex.
	empty := &host{controller: &fakeController{}, width: 20, height: 4, list: true}
	feed(empty, "j")
	feed(empty, "\x1b[<65;5;2M")
	if empty.listIndex != 0 {
		t.Fatalf("empty listIndex=%d, want 0", empty.listIndex)
	}
}

func TestClosedTabIsNotSelectedAndListOffsetClampsOnGrow(t *testing.T) {
	h, c := testHost()
	// Even if active still references a closed tab, selected() must not return it.
	c.views[0].Open = false
	h.views = c.views
	h.active = "one"
	if v := h.selected(); v != nil {
		t.Fatalf("closed tab returned by selected(): %+v", v)
	}
	// Alt+Right from a closed active tab should land on the first open tab.
	feed(h, "\x1b[1;3C")
	if c.active != "two" {
		t.Fatalf("switch from closed active tab = %q, want two", c.active)
	}

	// Scrolling list on short terminal then resizing taller must clamp listOffset.
	h2, _ := testHost()
	h2.height = 3
	feed(h2, "\x1bt\x1b[B\x1b[B")
	var out bytes.Buffer
	_ = h2.draw(&out)
	if h2.listOffset != 1 {
		t.Fatalf("short listOffset=%d, want 1", h2.listOffset)
	}
	h2.height = 8
	_ = h2.draw(&out)
	if h2.listOffset != 0 {
		t.Fatalf("grown listOffset=%d, want 0", h2.listOffset)
	}
}
