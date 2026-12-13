package terminal

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestAvoidLineStartPunctuation(t *testing.T) {
	for _, text := range []string{"你好世界。再见", "\x1b[31m你好世界。\x1b[0m再见", "abcd,ef"} {
		got := AvoidLineStartPunctuation(text, 8)
		if strings.ReplaceAll(ansi.Strip(got), "\n", "") != ansi.Strip(text) {
			t.Fatalf("lost text %q", got)
		}
		for _, row := range strings.Split(got, "\n")[1:] {
			if isClosingPunctuation(ansi.Strip(row)) && strings.ContainsAny(string([]rune(ansi.Strip(row))[0]), "，。、,.!?；") {
				t.Fatalf("punctuation at start: %q", got)
			}
		}
	}
	if got := AvoidLineStartPunctuation("你好\n。世界", 8); !strings.Contains(got, "\n。") {
		t.Fatalf("explicit break changed: %q", got)
	}
}
