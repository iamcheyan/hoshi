package terminal

import (
	"strings"
	"testing"
)

func TestDraftCopyRejectsLargeFile(t *testing.T) {
	ed, out := withKeys(t, "\x1ba\x1bc\r")
	called := false
	ed.TranscriptCopy = func(string) error { called = true; return nil }
	_, err := ed.Read([]Part{{File: &FilePart{Name: "large", Text: strings.Repeat("x", 1024*1024+1)}}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if called || strings.Contains(out.String(), "\x1b]52;c;") {
		t.Fatal("oversized selection was copied")
	}
	if !strings.Contains(out.String(), "Copy limit") {
		t.Fatal("missing copy limit notice")
	}
}
