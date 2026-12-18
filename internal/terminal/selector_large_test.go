package terminal

import (
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestPopupHidesPickerKeysAndKeepsControls(t *testing.T) {
	var rows []string
	s := screen{out: io.Discard, popupLarge: true, pickerKeys: true, popupControls: "Enter Select", suggestions: []Completion{{Label: "Alpha"}}, popupChoices: []Choice{{Label: "Alpha"}}, paintOverlay: func(_, _ int, r []string) { rows = r }}
	if err := s.drawPopup(nil, 80, 24); err != nil {
		t.Fatal(err)
	}
	text := ansi.Strip(strings.Join(rows, "\n"))
	if strings.Contains(text, "[1]") || !strings.Contains(text, "Enter Select") {
		t.Fatalf("popup should hide key labels and retain controls: %q", text)
	}
}

func TestLargeModelPopupCenteredAndBounded(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {40, 14}, {20, 10}} {
		var rows []string
		s := screen{out: io.Discard, popupLarge: true, popupPinFirst: true, popupTitle: "モデル", popupCurrent: "✓ active", popupSearchHint: "検索", popupControls: "Enter 決定", suggestions: []Completion{{Label: "戻る"}, {Label: "モデル (提供者) · コンテキスト 200000 · 最大出力 32768"}}, selected: 1, paintOverlay: func(_, _ int, r []string) { rows = r }}
		if err := s.drawPopup(nil, size[0], size[1]); err != nil {
			t.Fatal(err)
		}
		if len(rows) != s.popupHeight || s.popupLeft != (size[0]-s.popupWidth)/2+1 || s.popupTop != (size[1]-s.popupHeight)/2+1 {
			t.Fatalf("bad geometry: %+v rows %d", size, len(rows))
		}
		for _, row := range rows {
			if ansi.StringWidth(row) != s.popupWidth {
				t.Fatalf("width %d, row %q", ansi.StringWidth(row), row)
			}
		}
		joined := ansi.Strip(strings.Join(rows, "\n"))
		if !strings.Contains(joined, "モデル") || (size[0] >= 40 && !strings.Contains(joined, "✓ active")) {
			t.Fatalf("missing content: %s", joined)
		}
		if err := s.clearPopup(); err != nil || s.popupHeight != 0 {
			t.Fatalf("clear: %v", err)
		}
	}
}

func TestSessionTableWidthsAndNarrowFallback(t *testing.T) {
	for _, width := range []int{110, 45, 24} {
		var rows []string
		s := screen{out: io.Discard, popupLarge: true, popupSessionColumns: true, popupHeaders: []string{"类型", "会话", "模型", "更新"}, suggestions: []Completion{{Label: "会话标题"}}, popupChoices: []Choice{{Label: "会话标题", Current: true, TableColumns: []string{"Hoshi", "会话标题", "model-x", "3h"}}}, paintOverlay: func(_, _ int, r []string) { rows = r }}
		if err := s.drawPopup(nil, width, 24); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) != s.popupWidth {
				t.Fatalf("width=%d row=%q", width, row)
			}
		}
		text := ansi.Strip(strings.Join(rows, "\n"))
		if !strings.Contains(text, "会话") {
			t.Fatalf("missing session name at %d: %q", width, text)
		}
		if width >= 110 && (!strings.Contains(text, "model-x") || !strings.Contains(text, "3h")) {
			t.Fatalf("missing columns: %q", text)
		}
	}
}

func TestLargeSearchBoxKeepsTableHeader(t *testing.T) {
	var rows []string
	s := screen{out: io.Discard, popupLarge: true, popupQuery: "gpt", popupHeaders: []string{"Model", "Provider", "Context", "Output"}, suggestions: []Completion{{Label: "gpt-5"}}, popupChoices: []Choice{{Label: "gpt-5", Right: "service", Columns: []string{"200000", "32768"}}}, paintOverlay: func(_, _ int, r []string) { rows = r }}
	if err := s.drawPopup(nil, 100, 24); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ansi.Strip(rows[3]), "gpt") || !strings.Contains(ansi.Strip(rows[5]), "Provider") || !strings.Contains(ansi.Strip(rows[6]), "200000") {
		t.Fatalf("unexpected rows: %q", rows)
	}
}

func TestModelFavoriteTabsAndBox(t *testing.T) {
	var rows []string
	s := screen{out: io.Discard, popupLarge: true, popupTabs: [2]string{"全部", "收藏"}, popupSearchHint: "搜索模型", popupHeaders: []string{"模型"}, suggestions: []Completion{{Label: "模型甲"}}, paintOverlay: func(_, _ int, r []string) { rows = r }}
	if err := s.drawPopup(nil, 60, 20); err != nil {
		t.Fatal(err)
	}
	search := ansi.Strip(rows[3])
	separator := "├" + strings.Repeat("─", s.popupWidth-2) + "┤"
	if !strings.Contains(ansi.Strip(rows[1]), "[全部]  收藏") || !strings.Contains(search, "搜索模型") || ansi.Strip(rows[2]) != separator || ansi.Strip(rows[4]) != separator {
		t.Fatalf("rows: %q", rows)
	}
	if s.popupListOffset != 5 {
		t.Fatalf("list offset %d", s.popupListOffset)
	}
	s.popupFavoriteTab = true
	if err := s.drawPopup(nil, 60, 20); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ansi.Strip(rows[1]), "全部  [收藏]") {
		t.Fatalf("tabs: %q", rows[1])
	}
	for _, row := range rows {
		if ansi.StringWidth(row) != s.popupWidth {
			t.Fatalf("width: %q", row)
		}
	}
	for _, size := range [][2]int{{20, 10}, {40, 14}, {60, 20}} {
		s.popupQuery = "模型 search"
		s.popupHeight = 0 // Compare the complete frame after each terminal resize.
		if err := s.drawPopup(nil, size[0], size[1]); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) != s.popupWidth {
				t.Fatalf("size %v width: %q", size, row)
			}
		}
		searchRow := 2
		if s.popupListOffset == 5 {
			searchRow = 3
		}
		if !strings.Contains(ansi.Strip(rows[searchRow]), "模型") {
			t.Fatalf("size %v search rows: %q", size, rows)
		}
	}
}

func TestModelFavoriteIndicators(t *testing.T) {
	var rows []string
	s := screen{out: io.Discard, popupLarge: true, popupSearchHint: "Search models", popupHeaders: []string{"Model", "Provider"}, suggestions: []Completion{{Label: "alpha"}, {Label: "beta"}}, popupChoices: []Choice{{Label: "alpha", Favoritable: true, Favorite: true}, {Label: "beta", Favoritable: true}}, paintOverlay: func(_, _ int, r []string) { rows = r }}
	if err := s.drawPopup(nil, 80, 20); err != nil {
		t.Fatal(err)
	}
	text := ansi.Strip(strings.Join(rows, "\n"))
	for _, want := range []string{"Search models", "★ alpha", "    beta"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	if strings.Contains(text, "☆") {
		t.Fatalf("unfavorited model has a star: %q", text)
	}
}

func TestLargeModelColumnsAlignWideCharacters(t *testing.T) {
	widths := largeColumnWidths(80)
	first := formatLargeColumns([]string{"模型甲", "提供商", "200000", "32768"}, widths)
	second := formatLargeColumns([]string{"model-two", "other", "32000", "4096"}, widths)
	for i, value := range []string{"提供商", "200000", "32768"} {
		other := []string{"other", "32000", "4096"}[i]
		firstPos := ansi.StringWidth(strings.Split(first, value)[0])
		secondPos := ansi.StringWidth(strings.Split(second, other)[0])
		if firstPos != secondPos {
			t.Fatalf("column %d: %q / %q", i, first, second)
		}
	}
	if got := len(largeColumnWidths(20)); got != 1 {
		t.Fatalf("narrow columns: %d", got)
	}
}

func TestLargeModelScrollWithoutPinnedBack(t *testing.T) {
	s := screen{out: io.Discard, popupLarge: true, suggestions: make([]Completion, 30), selected: 20}
	if err := s.drawPopup(nil, 80, 14); err != nil {
		t.Fatal(err)
	}
	if s.popupScroll == 0 || s.popupScroll+s.popupContentHeight <= s.selected {
		t.Fatalf("selection not visible: scroll=%d height=%d", s.popupScroll, s.popupContentHeight)
	}
	s.selected = 0
	if err := s.drawPopup(nil, 80, 14); err != nil {
		t.Fatal(err)
	}
	if s.popupScroll != 0 {
		t.Fatalf("first row not visible: %d", s.popupScroll)
	}
}

func TestSettingsPopupStartsOptionsImmediatelyAfterSearch(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {40, 14}, {20, 10}} {
		var rows []string
		s := screen{out: io.Discard, popupLarge: true, popupTitle: "语言", popupSearchHint: "搜索", suggestions: []Completion{{Label: "中文"}, {Label: "English"}}, paintOverlay: func(_, _ int, r []string) { rows = r }}
		if err := s.drawPopup(nil, size[0], size[1]); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(ansi.Strip(rows[s.popupListOffset+1]), "中文") {
			t.Fatalf("size=%v offset=%d rows=%q", size, s.popupListOffset, rows)
		}
		if len(rows) != s.popupHeight {
			t.Fatalf("size=%v height=%d rows=%d", size, s.popupHeight, len(rows))
		}
	}
}
