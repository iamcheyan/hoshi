package main

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func TestStatusBlockSpacing(t *testing.T) {
	for _, before := range []string{"正文\n", "正文\n\n"} {
		for _, after := range []string{"后文", "\n后文"} {
			v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 80, 1, 20 })
			a := app{chatWindow: v, out: v, color: true}
			fmt.Fprint(v, before)
			a.line("カラーテーマ：blue")
			a.line("カラーテーマ：default")
			fmt.Fprint(v, after)
			got := ansi.Strip(v.Transcript(80))
			want := "正文\n\n▸ カラーテーマ：blue\n▸ カラーテーマ：default\n\n后文"
			if !strings.Contains(got, want) {
				t.Errorf("before=%q after=%q: got %q", before, after, got)
			}
		}
	}
}
