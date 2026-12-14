package terminal

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestComposerViewportWheelAndExpand(t *testing.T) {
	var out bytes.Buffer
	a := bottomAnchor{active: true, width: 80, height: 24, lines: 1, composer: 1}
	s := screen{out: &out, fd: -1, anchor: &a, composer: 1, bottom: func(int) []string { return []string{"status"} }}
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, fmt.Sprintf("line-%02d", i))
	}
	cells := cellsFor(strings.Join(lines, "\n"))
	if err := s.redraw(prompt, cells, len(cells), nil); err != nil {
		t.Fatal(err)
	}
	if s.draftHeight != 6 || s.draftTop == 0 || !strings.Contains(out.String(), "█") {
		t.Fatalf("viewport: top=%d height=%d output=%q", s.draftTop, s.draftHeight, out.String())
	}
	old := s.draftTop
	if !s.scrollComposer(keyWheelUp, fmt.Sprintf("1;%d", a.height-a.lines-a.composer+1)) {
		t.Fatal("wheel not routed to composer")
	}
	if s.draftTop >= old {
		t.Fatal("wheel did not scroll")
	}
	out.Reset()
	if err := s.redraw(prompt, cells, len(cells), nil); err != nil {
		t.Fatal(err)
	}
	if s.draftTop >= old {
		t.Fatal("redraw lost wheel position")
	}
	if s.scrollComposer(keyWheelUp, "1;1") {
		t.Fatal("transcript wheel stolen")
	}
	s.expanded = true
	s.manualScroll = false
	if err := s.redraw(prompt, cells, len(cells), nil); err != nil {
		t.Fatal(err)
	}
	if a.composer <= 6 {
		t.Fatalf("expanded height=%d", a.composer)
	}
	s.expanded = false
	if err := s.redraw(prompt, cells, len(cells), nil); err != nil {
		t.Fatal(err)
	}
	if a.composer != 6 {
		t.Fatalf("collapsed height=%d", a.composer)
	}
}
