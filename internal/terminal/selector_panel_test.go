package terminal

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/theme"
)

func TestPickerReservesRowsAboveComposerWithoutEnteringTranscript(t *testing.T) {
	const height = 20
	v := NewChatWindow(io.Discard, func() (int, int, int) { return 80, 2, height + 1 })
	if _, err := io.WriteString(v, "Earlier message\n"); err != nil {
		t.Fatal(err)
	}
	menu := []string{"Models", "  / Type to filter", "› ✓ Active model", "  Enter Select"}
	if err := v.SetInlineSelection(menu, ""); err != nil {
		t.Fatal(err)
	}
	rows := v.ScreenRows()
	if len(rows) != height || rows[0] != "Earlier message" || strings.Join(rows[height-len(menu):], "\n") != strings.Join(menu, "\n") {
		t.Fatalf("wrong menu placement: %#v", rows)
	}
	if transcript := v.Transcript(80); strings.Contains(transcript, "Active model") || !strings.Contains(transcript, "Earlier message") {
		t.Fatalf("transcript contains temporary picker: %q", transcript)
	}
	if err := v.SetInlineSelection(nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(v.ScreenRows(), "\n"); strings.Contains(got, "Active model") || !strings.Contains(got, "Earlier message") {
		t.Fatalf("picker did not clear: %q", got)
	}
}

func TestPickerPanelShowsSearchSelectionDetailsAndCountAtFixedHeight(t *testing.T) {
	items := []Choice{
		{Label: "ローカルモデル", Right: "Ollama", Detail: "Context 32000 tokens", Current: true},
		{Label: "遠隔モデル", Right: "Magpie", Detail: "Context 100000 tokens"},
	}
	menu := MenuOptions{SearchHint: "入力して絞り込み", Empty: "一致なし", Controls: "↑↓ 移動 · Enter 決定"}
	initial := renderMenuPanel(items, []int{0, 1}, 0, 0, 2, 56, "モデル", "", menu, 0, true, true)
	filtered := renderMenuPanel(items, []int{1}, 0, 0, 2, 56, "モデル", "遠隔", menu, 0, true, true)
	empty := renderMenuPanel(items, nil, 0, 0, 2, 56, "モデル", "absent", menu, 0, true, true)
	if len(initial) != 6 || len(filtered) != len(initial) || len(empty) != len(initial) {
		t.Fatalf("picker jumped in height: %d %d %d", len(initial), len(filtered), len(empty))
	}
	for _, state := range [][]string{initial, filtered, empty} {
		for _, line := range state {
			if ansi.StringWidth(line) > 56 || strings.Contains(line, "─") {
				t.Fatalf("wrapped row: %q", line)
			}
		}
	}
	if !strings.Contains(initial[0], theme.Current().Accent+"m") || strings.Contains(initial[2], theme.Current().FocusBG) ||
		!strings.Contains(ansi.Strip(initial[2]), "✓ ローカルモデル") || !strings.Contains(ansi.Strip(initial[2]), "ローカルモデル (Ollama)") ||
		!strings.Contains(ansi.Strip(initial[5]), "1/2") || !strings.Contains(ansi.Strip(initial[1]), menu.SearchHint) ||
		!strings.Contains(ansi.Strip(filtered[1]), "遠隔") || !strings.Contains(ansi.Strip(filtered[4]), "100000") ||
		!strings.Contains(ansi.Strip(empty[2]), menu.Empty) {
		t.Fatalf("unexpected panel states: %q %q %q", initial, filtered, empty)
	}
	for width := 1; width <= 32; width++ {
		for _, line := range renderMenuPanel(items, []int{0, 1}, 0, 0, 2, width, "モデル", "遠隔", menu, 0, true, false) {
			if ansi.StringWidth(line) > width || strings.Contains(line, "\x1b") {
				t.Fatalf("bad monochrome panel row at %d: %q", width, line)
			}
		}
	}
}

func TestCommandMenuContainsOneRuleOptionsAndKeyHints(t *testing.T) {
	items := []Choice{{Label: "Theme", Right: "default", Detail: "Terminal colors"}}
	rows := renderCommandMenu(items, []int{0}, 0, 0, 1, 72, MenuOptions{}, 0, false)
	if len(rows) != 3 || !strings.HasPrefix(rows[0], "─") ||
		!strings.Contains(rows[1], "Theme (default) · Terminal colors") ||
		rows[2] != "↑↓ Move · Enter Select · Esc Back" {
		t.Fatalf("unexpected docked menu: %q", rows)
	}
}

func TestPickerPopupHighlightsDetailsWithoutControls(t *testing.T) {
	var out strings.Builder
	anchor := bottomAnchor{active: true, width: 80, height: 24, lines: 1, composer: 1}
	s := screen{out: &out, fd: -1, anchor: &anchor, composer: 1,
		suggestions: []Completion{{Label: "model (provider)"}, {Label: "other"}},
		popupDetail: "Context 262144 · output 8192"}
	if err := s.drawPopup(nil, 80, 24); err != nil {
		t.Fatal(err)
	}
	selectedBG := theme.Current().MenuSelectedBG
	if selectedBG == "" {
		selectedBG = "47"
	}
	if s.popupHeight != 9 || !strings.Contains(out.String(), "Context 262144") || strings.Contains(out.String(), "Enter Select") || !strings.Contains(out.String(), selectedBG+"m") {
		t.Fatalf("popup missing information: height %d, output %q", s.popupHeight, out.String())
	}
	if s.popupTop+s.popupHeight > 23 {
		t.Fatalf("popup overlaps composer: top %d height %d", s.popupTop, s.popupHeight)
	}
	if err := s.clearPopup(); err != nil || s.popupHeight != 0 {
		t.Fatalf("popup did not close: %v", err)
	}
}

func TestPopupDetailFollowsSelection(t *testing.T) {
	var out strings.Builder
	a := bottomAnchor{active: true, width: 80, height: 24, lines: 1, composer: 1}
	s := screen{out: &out, fd: -1, anchor: &a, composer: 1, suggestions: []Completion{{Label: "one"}, {Label: "two"}, {Label: "three"}}, popupDetail: "詳細 123"}
	for _, selected := range []int{0, 2} {
		s.selected = selected
		if err := s.drawPopup(nil, 80, 24); err != nil {
			t.Fatal(err)
		}
		tipRow := 2
		if selected == 2 {
			tipRow = 4
		}
		if !strings.Contains(ansi.Strip(s.popupRows[tipRow]), "╭") || !strings.Contains(ansi.Strip(s.popupRows[tipRow+1]), "詳細 123") || !strings.Contains(ansi.Strip(s.popupRows[tipRow+2]), "╰") || strings.Contains(ansi.Strip(s.popupRows[selected+1]), "詳細 123") {
			t.Fatalf("tooltip not below selection %d: %q", selected, s.popupRows)
		}
		for _, line := range s.popupRows {
			if ansi.StringWidth(line) != s.popupWidth {
				t.Fatalf("bad width: %q", line)
			}
		}
	}
}

func TestPopupTooltipAlignmentAndTheme(t *testing.T) {
	original := theme.Current()
	defer theme.SetTheme(original)
	for _, name := range theme.Names() {
		theme.Set(name)
		pal := theme.Current()
		fg, bg := pal.MenuSelectedFG, pal.MenuSelectedBG
		if fg == "" {
			fg = "30"
		}
		if bg == "" {
			bg = "47"
		}
		style := "\x1b[" + fg + ";" + bg + "m"
		for _, width := range []int{32, 45, 80} {
			var out strings.Builder
			a := bottomAnchor{active: true, width: width, height: 24, lines: 1, composer: 1}
			s := screen{out: &out, fd: -1, anchor: &a, composer: 1, suggestions: []Completion{{Label: "selected"}, {Label: strings.Repeat("中文", 30)}, {Label: strings.Repeat("日本語", 20)}, {Label: strings.Repeat("界", 50)}}, popupDetail: "GPT-6 Luna · コンテキスト 200000 tokens · 最大出力 32768"}
			if err := s.drawPopup(nil, width, 24); err != nil {
				t.Fatal(err)
			}
			col := -1
			for _, line := range s.popupRows[2 : len(s.popupRows)-1] {
				if ansi.StringWidth(line) != s.popupWidth {
					t.Fatalf("%s width %d: %q", name, width, line)
				}
				i := strings.Index(line, style+"╭")
				if i >= 0 {
					col = ansi.StringWidth(line[:i])
					continue
				}
				if col >= 0 {
					i = strings.Index(line, style+"│")
					if i < 0 {
						i = strings.Index(line, style+"╰")
					}
					if i < 0 {
						break
					}
					if ansi.StringWidth(line[:i]) != col {
						t.Fatalf("misaligned tooltip: %q", s.popupRows)
					}
				}
			}
			if col < 0 {
				t.Fatalf("missing themed tooltip: %s %q", name, s.popupRows)
			}
		}
	}
}
func TestPopupKeepsBackVisibleWhenSelectionScrolls(t *testing.T) {
	var out strings.Builder
	a := bottomAnchor{active: true, width: 80, height: 24, lines: 1, composer: 1}
	s := screen{out: &out, fd: -1, anchor: &a, composer: 1, popupPinFirst: true, suggestions: []Completion{{Label: "Back"}}}
	for i := 0; i < 20; i++ {
		s.suggestions = append(s.suggestions, Completion{Label: fmt.Sprintf("model-%d", i)})
	}
	s.selected = 20
	if err := s.drawPopup(nil, 80, 24); err != nil {
		t.Fatal(err)
	}
	if len(s.popupRows) < 3 || !strings.Contains(ansi.Strip(s.popupRows[1]), "Back") || !strings.Contains(strings.Join(s.popupRows, ""), "model-19") {
		t.Fatalf("unexpected popup: %q", s.popupRows)
	}
}
