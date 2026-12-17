package terminal

import (
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/theme"
)

// largeColumnWidths drops secondary columns on narrow terminals, preserving the model ID.
func largeColumnWidths(width int) []int {
	switch {
	case width >= 65:
		provider := min(20, max(12, width/5))
		return []int{width - provider - 26, provider, 11, 9}
	case width >= 32:
		provider := min(16, width/3)
		return []int{width - provider - 2, provider}
	default:
		return []int{width}
	}
}

// sessionColumnWidths keeps the session title visible on narrow terminals.
func sessionColumnWidths(width int) []int {
	switch {
	case width >= 72:
		model := min(22, width/4)
		return []int{7, width - 7 - model - 9 - 6, model, 9}
	case width >= 28:
		return []int{7, width - 9}
	default:
		return []int{width}
	}
}

func formatLargeColumns(values []string, widths []int) string {
	var b strings.Builder
	for i, width := range widths {
		if i > 0 {
			b.WriteString("  ")
		}
		value := ""
		if i < len(values) {
			value = singleLine(ansi.Strip(values[i]))
		}
		value = ansi.Truncate(value, width, "…")
		b.WriteString(value)
		if i+1 < len(widths) {
			b.WriteString(strings.Repeat(" ", max(0, width-visibleWidth(value))))
		}
	}
	return b.String()
}

// Keys follow the visible rows, not the underlying sorted or filtered data.
const pickerAlphabet = "1234567890ABCDEFGHIJKLMNOPQRSTUVWXYZ"

func (s *screen) pickerLabel(row int) string {
	if !s.pickerKeys || row < 0 || row >= len(pickerAlphabet) {
		return ""
	}
	return "[" + pickerAlphabet[row:row+1] + "] "
}

func (s *screen) popupMouseIndex(text string) int {
	col, row, ok := mousePosition(text)
	index := row - s.popupTop
	if s.popupLargeDrawn {
		index -= s.popupListOffset
	}
	if !ok || col < s.popupLeft-1 || col >= s.popupLeft-1+s.popupWidth || index < 0 || index >= s.popupContentHeight {
		return -1
	}
	if index == 0 && s.popupPinFirst {
		return 0
	}
	return s.popupScroll + index
}

func (s *screen) pickerIndex(text string) int {
	if !s.pickerKeys || len(text) != 1 {
		return -1
	}
	row := strings.IndexByte(pickerAlphabet, text[0])
	if row < 0 || row >= s.popupContentHeight {
		return -1
	}
	if row == 0 && s.popupPinFirst {
		return 0
	}
	return s.popupScroll + row
}

// popupSearchRow is shared by all centered selection menus.
func popupSearchRow(width int, border, query, hint string) string {
	area := max(1, width-4)
	text := singleLine(ansi.Strip(query))
	if text == "" {
		text = singleLine(ansi.Strip(hint))
	}
	text = ansi.Truncate(text, max(0, area-1), "…")
	return border + "│ " + text + strings.Repeat(" ", max(0, area-visibleWidth(text))) + " │\x1b[0m"
}

// drawLargePopup keeps details in a reserved area rather than covering list rows.
func (s *screen) drawLargePopup(width, height int) error {
	w, h := min(110, width-2), min(28, height-2)
	if h < 10 {
		// A compact terminal still needs at least two list rows.
		h = height
	}
	left, top := (width-w)/2+1, (height-h)/2+1
	listHeight := h - 9
	s.popupListOffset = 3
	searchLines := h >= 12
	if searchLines {
		listHeight -= 2
		s.popupListOffset += 2
	}
	if len(s.popupHeaders) == 0 {
		listHeight++
		s.popupListOffset--
	}
	s.popupContentHeight = listHeight
	if s.selected < s.popupScroll {
		s.popupScroll = s.selected
	}
	if s.popupPinFirst && s.selected > 0 && s.selected < s.popupScroll+1 {
		s.popupScroll = s.selected - 1
	}
	if s.selected >= s.popupScroll+listHeight {
		s.popupScroll = s.selected - listHeight + 1
	}
	s.popupScroll = min(max(0, s.popupScroll), max(0, len(s.suggestions)-listHeight))

	p := theme.Current()
	fg, bg := p.MenuFG, p.MenuBG
	sfg, sbg := p.MenuSelectedFG, p.MenuSelectedBG
	normal := "\x1b[" + fg + ";" + bg + "m"
	selected := "\x1b[" + sfg + ";" + sbg + "m"
	row := func(text string, active bool) string {
		text = ansi.Truncate(singleLine(text), w-4, "…")
		style := normal
		if active {
			style = selected
		}
		return normal + "│" + style + " " + text + strings.Repeat(" ", max(0, w-3-visibleWidth(text))) + normal + "│\x1b[0m"
	}
	rows := make([]string, 0, h)
	rows = append(rows, normal+"╭"+strings.Repeat("─", w-2)+"╮\x1b[0m")
	title := s.popupTitle
	if s.popupTabs[0] != "" {
		all, favorites := s.popupTabs[0], s.popupTabs[1]
		if s.popupFavoriteTab {
			favorites = "[" + favorites + "]"
		} else {
			all = "[" + all + "]"
		}
		title = strings.TrimSpace(title + "  " + all + "  " + favorites + "  ←→")
	}
	if s.popupCurrent != "" {
		title += "  ·  " + s.popupCurrent
	}
	rows = append(rows, row(title, false))
	separator := normal + "├" + strings.Repeat("─", w-2) + "┤\x1b[0m"
	if searchLines {
		rows = append(rows, separator)
	}
	rows = append(rows, popupSearchRow(w, normal, s.popupQuery, s.popupSearchHint))
	if searchLines {
		rows = append(rows, separator)
	}
	indent := "  "
	if s.pickerKeys {
		indent += "    "
	}
	widths := largeColumnWidths(w - 4 - len(indent))
	if s.popupSessionColumns {
		widths = sessionColumnWidths(w - 4 - len(indent))
	}
	if len(s.popupHeaders) > 0 {
		header := formatLargeColumns(s.popupHeaders, widths)
		if s.popupSessionColumns && len(widths) == 1 && len(s.popupHeaders) > 1 {
			header = formatLargeColumns(s.popupHeaders[1:], widths)
		}
		rows = append(rows, row(indent+header, false))
	}
	for i := 0; i < listHeight; i++ {
		idx := s.popupScroll + i
		if s.popupPinFirst && i == 0 {
			idx = 0
		}
		text := ""
		if idx < len(s.suggestions) {
			mark := "  "
			if idx == s.selected {
				mark = "› "
			}
			if idx < len(s.popupChoices) {
				mark += s.pickerLabel(i)
			}
			text = mark + s.suggestions[idx].Label
			if idx < len(s.popupChoices) {
				choice := s.popupChoices[idx]
				model := choice.Label
				if choice.Favoritable {
					if choice.Favorite {
						model = "★ " + model
					} else {
						model = "  " + model
					}
				}
				if choice.Current {
					model = "✓ " + model
				}
				if len(s.popupHeaders) > 0 {
					values := append([]string{model, choice.Right}, choice.Columns...)
					if len(choice.TableColumns) > 0 {
						values = append([]string(nil), choice.TableColumns...)
						if s.popupSessionColumns && len(widths) == 1 && len(values) > 1 {
							values = []string{values[1]}
						}
						if choice.Current {
							values[0] = "✓ " + values[0]
						}
					}
					text = mark + formatLargeColumns(values, widths)
				} else {
					text = mark + model
					if choice.Right != "" {
						text += "  ·  " + choice.Right
					}
				}
			}
		}
		rows = append(rows, row(text, idx == s.selected && idx < len(s.suggestions)))
	}
	rows = append(rows, normal+"├"+strings.Repeat("─", w-2)+"┤\x1b[0m")
	detail := ""
	if s.selected >= 0 && s.selected < len(s.suggestions) {
		detail = s.suggestions[s.selected].Label
	}
	if s.selected >= 0 && s.selected < len(s.popupChoices) {
		choice := s.popupChoices[s.selected]
		detail = choice.Label
		if choice.Right != "" {
			detail += " · " + choice.Right
		}
		if choice.Detail != "" && choice.Detail != choice.Label {
			detail += " · " + choice.Detail
		}
	}
	wrapped := strings.Split(ansi.Wrap(singleLine(detail), w-4, ""), "\n")
	for i := 0; i < 2; i++ {
		text := ""
		if i < len(wrapped) {
			text = wrapped[i]
		}
		if i == 1 && len(wrapped) > 2 {
			text = ansi.Truncate(strings.Join(wrapped[1:], " "), w-4, "…")
		}
		rows = append(rows, row(text, false))
	}
	rows = append(rows, row(s.popupControls, false))
	rows = append(rows, normal+"╰"+strings.Repeat("─", w-2)+"╯\x1b[0m")
	if s.paintOverlay == nil && s.popupHeight > 0 && (s.popupTop != top || s.popupLeft != left || s.popupWidth != w || s.popupHeight != h) {
		if err := s.clearPopup(); err != nil {
			return err
		}
	}
	if s.paintOverlay != nil {
		s.presentPopupOverlay(top, left, rows)
	} else {
		var b strings.Builder
		b.WriteString("\x1b7")
		for i, text := range rows {
			if i < len(s.popupRows) && s.popupRows[i] == text {
				continue
			}
			fmt.Fprintf(&b, "\x1b[%d;%dH%s", top+i, left, text)
		}
		b.WriteString("\x1b8")
		if _, err := io.WriteString(s.out, b.String()); err != nil {
			return err
		}
	}
	s.popupTop, s.popupLeft, s.popupWidth, s.popupHeight = top, left, w, h
	s.popupRows = rows
	s.popupLargeDrawn = true
	return nil
}
