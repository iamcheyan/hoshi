package terminal

import (
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestImageStatusWrapAlignsAfterIcon(t *testing.T) {
	v := NewChatWindow(io.Discard, func() (int, int, int) { return 15, 1, 20 })
	_, _ = io.WriteString(v, " 画像を添付：example-long-file.png\n")
	rows := strings.Split(v.Transcript(15), "\n")
	if len(rows) < 2 || !strings.HasPrefix(rows[0], " ") {
		t.Fatal(rows)
	}
	for _, row := range rows[1:] {
		if !strings.HasPrefix(row, ChatIndent) {
			t.Fatal(rows)
		}
	}
}

func TestPromptTranscriptWrapAlignsAfterMarker(t *testing.T) {
	v := NewChatWindow(io.Discard, func() (int, int, int) { return 30, 1, 24 })
	_, _ = io.WriteString(v, "\x1b[35m› \x1b[0m我想知道我们现在是在怎么处理多个任务的。\n  这是手动换行的内容。\n")
	for _, width := range []int{15, 30, 40} {
		rows := strings.Split(v.Transcript(width), "\n")
		if !strings.HasPrefix(ansi.Strip(rows[0]), "› ") {
			t.Fatal(rows)
		}
		for _, row := range rows[1:] {
			if !strings.HasPrefix(ansi.Strip(row), "  ") {
				t.Fatalf("width %d: %q", width, row)
			}
		}
	}
}
