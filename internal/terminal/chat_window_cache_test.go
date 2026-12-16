package terminal

import (
	"slices"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/theme"
)

func TestChatWindowCacheTracksWidthAndTheme(t *testing.T) {
	original := theme.Current()
	t.Cleanup(func() { theme.SetTheme(original) })
	assistant := "\x1b[35m回复：e\u0301、終。 more text\x1b[0m"
	body := "问题：e\u0301、続？ more text"
	v := &ChatWindow{entries: []chatEntry{
		{text: "\x1b[31m" + PromptPrefix + body + "\x1b[0m", user: true},
		{text: assistant},
	}}
	for _, tc := range []struct {
		width        int
		prompt, body string
	}{
		{0, "34", "32"}, {12, "34", "32"}, {12, "34", "32"},
		{12, "36", "32"}, {12, "36", ""}, {9, "", ""}, {12, "34", "32"},
	} {
		pal := original
		pal.Prompt, pal.UserMessage = tc.prompt, tc.body
		theme.SetTheme(pal)
		colorize := func(color, text string) string {
			if color != "" {
				return "\x1b[" + color + "m" + text + "\x1b[0m"
			}
			return text
		}
		want := append(wrapTranscriptText(colorize(tc.prompt, PromptPrefix)+colorize(tc.body, body), tc.width), wrapTranscriptText(assistant, tc.width)...)
		got := v.documentRowsLocked(tc.width)
		if !slices.Equal(got, want) {
			t.Fatalf("width=%d prompt=%q body=%q: got %q; want %q", tc.width, tc.prompt, tc.body, got, want)
		}
		// Viewport callers may replace row strings; they must not alias the cache.
		got[0] = "changed by caller"
		if again := v.documentRowsLocked(tc.width); !slices.Equal(again, want) {
			t.Fatalf("caller mutated cached rows: %q", again)
		}
	}
}

func BenchmarkChatWindowWrapCache(b *testing.B) {
	line := strings.Repeat("Terminal wrap：中文、e\u0301 / ANSI. ", 6)
	for _, tc := range []struct {
		name string
		warm bool
	}{{"Cold", false}, {"Warm", true}} {
		b.Run(tc.name, func(b *testing.B) {
			v := &ChatWindow{entries: make([]chatEntry, 200)}
			for i := range v.entries {
				v.entries[i] = chatEntry{text: "\x1b[36m" + line + "\x1b[0m"}
				if i%3 == 0 {
					v.entries[i] = chatEntry{text: PromptPrefix + line, user: true}
				}
			}
			original := slices.Clone(v.entries)
			_ = v.documentRowsLocked(80)
			b.ReportAllocs()
			for b.Loop() {
				if !tc.warm {
					copy(v.entries, original)
				}
				_ = v.documentRowsLocked(80)
			}
		})
	}
}
