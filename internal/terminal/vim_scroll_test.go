package terminal

import (
	"strings"
	"testing"
)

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
		if v.top != tc.top || v.row < v.top || v.row >= v.top+10 {
			t.Fatalf("key %v: row=%d top=%d want top=%d", tc.k, v.row, v.top, tc.top)
		}
	}
}
