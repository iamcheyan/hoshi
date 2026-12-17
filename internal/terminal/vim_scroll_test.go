package terminal

import (
	"fmt"
	"strings"
	"testing"
)

func TestNormalTabCommand(t *testing.T) {
	for _, tc := range []struct {
		enabled, visual bool
		k               key
		text, want      string
	}{
		{true, false, keyText, "H", "/tabprev"},
		{true, false, keyText, "L", "/tabnext"},
		{false, false, keyText, "H", ""},
		{false, false, keyText, "L", ""},
		{true, true, keyText, "H", ""},
		{true, false, keyPaste, "H", ""},
		{true, false, keyText, "h", ""},
		{true, false, keyText, "HL", ""},
	} {
		e := Editor{TabNavigation: tc.enabled}
		if got := e.normalTabCommand(tc.k, tc.text, tc.visual); got != tc.want {
			t.Errorf("%+v: got %q", tc, got)
		}
	}
}

func TestVimScroll(t *testing.T) {
	v := transcriptView{rows: strings.Split(strings.Repeat("abcd\n", 39)+"abcd", "\n"), row: 12, top: 10, preferred: 2, column: 2}
	pending := ""
	for _, tc := range []struct {
		k        key
		text     string
		row, top int
	}{
		{4, "", 17, 15}, {21, "", 12, 10}, {5, "", 12, 11}, {25, "", 12, 10},
		{keyText, "H", 10, 10}, {keyText, "L", 19, 10}, {keyText, "M", 15, 10},
		{keyText, "z", 15, 10}, {keyText, "t", 15, 15}, {keyText, "z", 15, 15}, {keyText, "z", 15, 10},
		{keyText, "g", 15, 10}, {keyText, "g", 0, 0},
	} {
		if !v.vimScroll(tc.k, tc.text, 10, &pending) || v.row != tc.row || v.top != tc.top {
			t.Fatalf("key %v %s got row=%d top=%d want %d %d", tc.k, tc.text, v.row, v.top, tc.row, tc.top)
		}
	}
}

func TestVimScrollReattachesDetachedCursor(t *testing.T) {
	for _, tc := range []struct {
		k   key
		top int
	}{{21, 45}, {2, 42}, {4, 55}, {6, 58}, {5, 51}, {25, 49}} {
		v := transcriptView{rows: strings.Split(strings.Repeat("line\n", 99)+"line", "\n"), row: 3, top: 50, viewportDetached: true}
		pending := ""
		if !v.vimScroll(tc.k, "", 10, &pending) {
			t.Fatalf("key %v not handled", tc.k)
		}
		clampTranscriptViewport(&v, 10)
	}
}

func TestVimWordMotions(t *testing.T) {
	rows := []string{"", "  \x1b[31m中文\x1b[0m?! x_2  ", "", "\x1b[32m　\x1b[0m", "e\u0301 👩‍💻 word", " "}
	for _, tc := range []struct {
		name, motion     string
		row, col         int
		wantRow, wantCol int
	}{
		{"w inside wide grapheme", "w", 1, 3, 1, 6},
		{"w from separating space", "w", 1, 8, 1, 9},
		{"w skips blank rows", "w", 1, 9, 4, 0},
		{"w stops at document end", "w", 4, 5, 5, 1},
		{"b skips blank rows", "b", 4, 0, 1, 9},
		{"b from inside punctuation", "b", 1, 7, 1, 6},
		{"b stops at document start", "b", 1, 2, 0, 0},
		{"e stops on wide grapheme start", "e", 1, 2, 1, 4},
		{"e skips blank rows from row end", "e", 1, 13, 4, 0},
		{"e counts combining and emoji graphemes", "e", 4, 2, 4, 8},
		{"e stops at document end", "e", 4, 8, 5, 1},
		{"first nonblank", "^", 1, 8, 1, 2},
		{"first nonblank on whitespace only row", "^", 3, 1, 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := transcriptView{rows: rows, row: tc.row, column: tc.col, preferred: -1, viewportDetached: true}
			pending := ""
			if !v.vimScroll(keyText, tc.motion, 3, &pending) {
				t.Fatalf("motion %q not handled", tc.motion)
			}
			if v.row != tc.wantRow || v.column != tc.wantCol || v.preferred != tc.wantCol || v.viewportDetached {
				t.Fatalf("got row=%d column=%d preferred=%d detached=%t; want row=%d column=%d preferred=%d detached=false",
					v.row, v.column, v.preferred, v.viewportDetached, tc.wantRow, tc.wantCol, tc.wantCol)
			}
		})
	}
}

func BenchmarkVimWordMotion(b *testing.B) {
	const line = "\x1b[31m中文\x1b[0m?! word next"
	for _, n := range []int{100, 10_000, 100_000} {
		rows := make([]string, n)
		for i := range rows {
			rows[i] = line
		}
		middle := n / 2
		rows[middle-1], rows[middle+1] = "", "\x1b[32m　\x1b[0m"
		for _, tc := range []struct {
			motion string
			column int
		}{{"w", 12}, {"b", 0}, {"e", 15}} {
			b.Run(fmt.Sprintf("%s/rows=%d", tc.motion, n), func(b *testing.B) {
				v := transcriptView{rows: rows}
				b.ReportAllocs()
				for b.Loop() {
					// Always cross the same blank row; only total history length varies.
					v.row, v.column = middle, tc.column
					v.basicMotion(tc.motion)
				}
			})
		}
	}
}
