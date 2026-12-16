package terminal

import (
	"fmt"
	"io"
	"strings"

	"github.com/iamcheyan/hoshi/internal/theme"
)

// handleContextClick opens the left or right status details above their slot.
func (e *Editor) handleContextClick(row, col int) bool {
	if !e.InAltScreen || !e.anchor.active || e.PaintOverlay == nil || e.RestoreRegion == nil {
		return false
	}
	var rows []string
	side := 0
	if row == e.anchor.height-1 && col >= 0 {
		if e.ContextDetails != nil {
			width, details := e.ContextDetails(e.anchor.width)
			if col < width {
				side, rows = 1, details
			}
		}
		if side == 0 && e.ModelDetails != nil {
			start, details := e.ModelDetails(e.anchor.width)
			if col >= start && col < e.anchor.width {
				side, rows = 2, details
			}
		}
	}
	if e.contextPopupHeight > 0 {
		inside := row+1 >= e.contextPopupTop && row+1 < e.contextPopupTop+e.contextPopupHeight && col+1 >= e.contextPopupLeft && col+1 < e.contextPopupLeft+e.contextPopupWidth
		if inside {
			return true
		}
		e.closeContextPopup()
		if side != 0 {
			return true
		}
	}
	if side == 0 || e.activeScreen == nil || len(rows) == 0 {
		return false
	}
	s := e.activeScreen
	_ = s.clearPopup()
	available := e.anchor.height - 1
	cardHeight := min(len(rows)+2, available)
	cardWidth := min(e.anchor.width-1, 48)
	if cardWidth < 12 || cardHeight < 3 {
		return true
	}
	e.contextPopupRows = rows
	e.contextPopupScroll = 0
	top := available - cardHeight + 1
	left := 1
	if side == 2 {
		left = e.anchor.width - cardWidth + 1
	}
	e.contextPopupTop, e.contextPopupLeft, e.contextPopupWidth, e.contextPopupHeight, e.contextPopupSide = top, left, cardWidth, cardHeight, side
	e.paintContextPopup()
	return true
}

func (e *Editor) paintContextPopup() {
	cardWidth, cardHeight := e.contextPopupWidth, e.contextPopupHeight
	if cardHeight < 3 {
		return
	}
	rows := e.contextPopupRows
	start := min(e.contextPopupScroll, max(0, len(rows)-(cardHeight-2)))
	pal := theme.Current()
	// The card shares the chat surface rather than the contrasting menu tint.
	fg := pal.OverlayFG
	_, bg := documentColors(pal, true)
	if bg == "" {
		bg = "49"
	}
	style := "\x1b[" + fg + ";" + bg + "m"
	lines := []string{style + "╭" + strings.Repeat("─", cardWidth-2) + "╮\x1b[0m"}
	for _, raw := range rows[start:min(len(rows), start+cardHeight-2)] {
		if raw == "---" {
			lines = append(lines, style+"├"+strings.Repeat("─", cardWidth-2)+"┤\x1b[0m")
			continue
		}
		text := truncatePlain(singleLine(raw), cardWidth-4)
		lines = append(lines, fmt.Sprintf("%s│ %s%s │\x1b[0m", style, text, strings.Repeat(" ", max(0, cardWidth-4-visibleWidth(text)))))
	}
	bottom := strings.Repeat("─", cardWidth-2)
	if len(rows) > cardHeight-2 {
		hint := " ↓ "
		if start > 0 && start+cardHeight-2 < len(rows) {
			hint = " ↑↓ "
		} else if start > 0 {
			hint = " ↑ "
		}
		bottom = strings.Repeat("─", max(0, cardWidth-2-visibleWidth(hint))) + hint
	}
	lines = append(lines, style+"╰"+bottom+"╯\x1b[0m")
	// ChatWindow's overlay only covers document rows. The card is anchored
	// above the status bar and may also cover composer and queued-message rows.
	var frame strings.Builder
	frame.WriteString("\x1b7")
	for i, line := range lines {
		fmt.Fprintf(&frame, "\x1b[%d;%dH%s", e.contextPopupTop+i, e.contextPopupLeft, line)
	}
	frame.WriteString("\x1b8")
	_, _ = io.WriteString(e.out, frame.String())
}

func (e *Editor) scrollContextPopup(k key, text string) bool {
	if e.contextPopupHeight == 0 || (k != keyWheelUp && k != keyWheelDown) {
		return false
	}
	col, row, ok := mousePosition(text)
	if !ok || row+1 < e.contextPopupTop || row+1 >= e.contextPopupTop+e.contextPopupHeight || col+1 < e.contextPopupLeft || col+1 >= e.contextPopupLeft+e.contextPopupWidth {
		return false
	}
	step := 3
	if k == keyWheelUp {
		step = -3
	}
	e.contextPopupScroll = max(0, min(len(e.contextPopupRows)-(e.contextPopupHeight-2), e.contextPopupScroll+step))
	e.paintContextPopup()
	return true
}

func (e *Editor) closeContextPopup() {
	if e.contextPopupHeight == 0 {
		return
	}
	if !e.contextReader && e.RestoreRegion != nil {
		e.RestoreRegion(e.contextPopupTop, e.contextPopupLeft, e.contextPopupWidth, e.contextPopupHeight)
	}
	if s := e.activeScreen; s != nil {
		s.composerRows = nil
		if e.anchor.active {
			s.reserve(e.anchor.width, e.anchor.height)
		}
	}
	e.contextPopupTop, e.contextPopupLeft, e.contextPopupWidth, e.contextPopupHeight, e.contextPopupSide = 0, 0, 0, 0, 0
	e.contextPopupRows, e.contextPopupScroll = nil, 0
}
