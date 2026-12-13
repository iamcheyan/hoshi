package terminal

import (
	"github.com/iamcheyan/hoshi/internal/chat"
	"testing"
)

func TestHasMessageContent(t *testing.T) {
	blank := " \n\t　"
	text := " hello "
	for _, tc := range []struct {
		parts []Part
		want  bool
	}{
		{nil, false}, {[]Part{{Text: blank}}, false}, {[]Part{{Paste: &blank}}, false},
		{[]Part{{Text: text}}, true}, {[]Part{{Paste: &text}}, true}, {[]Part{{Image: &chat.Image{}}}, true}, {[]Part{{File: &FilePart{}}}, true},
	} {
		if got := hasMessageContent(tc.parts); got != tc.want {
			t.Fatalf("%+v got %v", tc.parts, got)
		}
	}
}
func TestBusyRejectsWhitespace(t *testing.T) {
	calls := 0
	e := Editor{BusyQueue: func([]Part, bool) { calls++ }}
	for _, k := range []key{'\r', keyFollowUp} {
		d := newDraft([]Part{{Text: " \t　"}})
		e.busyKeyDraft(k, "", &d)
		if calls != 0 || len(d.cells) != 0 {
			t.Fatalf("calls=%d draft=%+v", calls, d)
		}
	}
}
