package terminal

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

func wordUnderCursor(row string, column int) string {
	plain := ansi.Strip(row)
	type cell struct {
		start, end int
		text       string
		word       bool
	}
	var cells []cell
	col := 0
	graphemes := uniseg.NewGraphemes(plain)
	for graphemes.Next() {
		text := graphemes.Str()
		r, _ := utf8.DecodeRuneInString(text)
		cells = append(cells, cell{col, col + graphemes.Width(), text, unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'})
		col += graphemes.Width()
	}
	at := -1
	for i, c := range cells {
		if column >= c.start && column < c.end {
			at = i
			break
		}
	}
	if at < 0 || !cells[at].word {
		return ""
	}
	start, end := at, at+1
	for start > 0 && cells[start-1].word {
		start--
	}
	for end < len(cells) && cells[end].word {
		end++
	}
	var b strings.Builder
	for _, c := range cells[start:end] {
		b.WriteString(c.text)
	}
	return b.String()
}

func (v *transcriptView) searchWordAtCursor(backward bool, visible int) bool {
	word := wordUnderCursor(v.rows[v.row], v.column)
	if word == "" {
		return false
	}
	v.searchQuery, v.searchEditing, v.searchBackward = word, false, backward
	matches := transcriptMatches(v.rows, word)
	if len(matches) == 0 {
		return false
	}
	step := effectiveCount(v.countPrefix)
	if backward {
		step = -step
	}
	for i, match := range matches {
		if match.row == v.row && match.col <= v.column && v.column < match.end {
			v.searchIndex = i
			v.searchSelect(step, visible)
			return true
		}
	}
	return false
}

func (e *Editor) normalTabCommand(k key, text string, visual bool) string {
	if !e.TabNavigation || visual || k != keyText {
		return ""
	}
	switch text {
	case "H":
		return "/tabprev"
	case "L":
		return "/tabnext"
	}
	return ""
}

// vimScroll handles viewport motions on rendered screen rows.
func (v *transcriptView) vimScroll(k key, text string, height int, pending *string) bool {
	if len(v.rows) == 0 {
		*pending = ""
		return false
	}
	height = max(1, height)
	if k == keyText && len(text) == 1 && ((text[0] >= '1' && text[0] <= '9') || text[0] == '0' && v.countPrefix > 0) {
		v.countPrefix = appendCountDigit(v.countPrefix, rune(text[0]))
		return true
	}
	if *pending != "" {
		p := *pending
		*pending = ""
		if p == "g" && k == keyText && text == "g" {
			if v.countPrefix > 0 {
				v.row = min(len(v.rows)-1, v.countPrefix-1)
			} else {
				v.row = 0
			}
			v.countPrefix = 0
			v.top = min(v.top, v.row)
			v.viewportDetached = false
			v.move(keyHome, "", 1)
			return true
		}
		if p == "z" && k == keyText {
			v.countPrefix = 0
			switch text {
			case "t":
				v.top = v.row
			case "z", ".":
				v.top = v.row - height/2
			case "b", "-":
				v.top = v.row - height + 1
			default:
				return false
			}
			v.top = max(0, min(v.top, len(v.rows)-height))
			v.viewportDetached = false
			return true
		}
	}
	if k == keyText && (text == "g" || text == "z") {
		*pending = text
		return true
	}
	if k == keyText && text == "G" {
		count := v.countPrefix
		v.countPrefix = 0
		if count > 0 {
			v.row = min(len(v.rows)-1, count-1)
		} else {
			v.row = len(v.rows) - 1
		}
		v.viewportDetached = false
		v.move(keyHome, "", 1)
		clampTranscriptViewport(v, height)
		return true
	}
	if k == keyText && text == "0" && v.countPrefix == 0 {
		v.column, v.preferred = 0, 0
		return true
	}
	count := effectiveCount(v.countPrefix)
	if k == 4 || k == 21 || k == 6 || k == 2 || k == 5 || k == 25 {
		v.countPrefix = 0
	}
	delta := 0
	switch k {
	case 4:
		delta = max(1, height/2) * count
	case 21:
		delta = -max(1, height/2) * count
	case 6:
		delta = max(1, height-2) * count
	case 2:
		delta = -max(1, height-2) * count
	case 5:
		delta = count
	case 25:
		delta = -count
	}
	if delta != 0 {
		// Live output can leave the remembered cursor above the visible viewport.
		// Reattach before paging, otherwise the redraw clamp snaps back to it.
		if v.viewportDetached {
			v.row = min(max(v.row, v.top), min(len(v.rows)-1, v.top+height-1))
		}
		oldTop := v.top
		v.top = max(0, min(v.top+delta, len(v.rows)-height))
		if k == 5 || k == 25 {
			v.row = max(v.top, min(v.row, v.top+height-1))
		} else {
			v.row = max(0, min(len(v.rows)-1, v.row+v.top-oldTop))
		}
		v.viewportDetached = false
		v.move(keyIgnore, "", 1)
		return true
	}
	if k == keyText && (text == "w" || text == "b" || text == "e" || text == "^" || text == "{" || text == "}") {
		for range count {
			row, col := v.row, v.column
			v.basicMotion(text)
			if v.row == row && v.column == col {
				break
			}
		}
		v.countPrefix = 0
		clampTranscriptViewport(v, height)
		return true
	}
	if k == keyText {
		switch text {
		case "H":
			v.row = v.top
		case "M":
			v.row = min(len(v.rows)-1, v.top+height/2)
		case "L":
			v.row = min(len(v.rows)-1, v.top+height-1)
		default:
			return false
		}
		v.viewportDetached = false
		v.move(keyIgnore, "", 1)
		return true
	}
	return false
}

func (v *transcriptView) basicMotion(action string) {
	if action == "{" || action == "}" {
		step := 1
		if action == "{" {
			step = -1
		}
		row := v.row + step
		for row >= 0 && row < len(v.rows) && strings.TrimSpace(ansi.Strip(v.rows[row])) != "" {
			row += step
		}
		v.row = max(0, min(len(v.rows)-1, row))
		v.column = 0
		v.preferred = 0
		return
	}
	if v.row < 0 || v.row >= len(v.rows) {
		return
	}
	type point struct{ col, kind int }
	var points []point
	row := v.row
	// Keep only the current row's points, reusing the buffer if a motion
	// crosses a row boundary.
	loadRow := func() {
		points = points[:0]
		g := uniseg.NewGraphemes(ansi.Strip(v.rows[row]))
		col := 0
		for g.Next() {
			r, _ := utf8.DecodeRuneInString(g.Str())
			kind := 2
			if unicode.IsSpace(r) {
				kind = 0
			} else if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
				kind = 1
			}
			points = append(points, point{col, kind})
			col += g.Width()
		}
		// The end of each row separates words even without trailing spaces.
		points = append(points, point{col, 0})
	}
	loadRow()
	i := 0
	for j, p := range points {
		if p.col > v.column {
			break
		}
		i = j
	}
	next := func() bool {
		if i+1 < len(points) {
			i++
		} else if row+1 < len(v.rows) {
			row++
			loadRow()
			i = 0
		} else {
			return false
		}
		return true
	}
	prev := func() bool {
		if i > 0 {
			i--
		} else if row > 0 {
			row--
			loadRow()
			i = len(points) - 1
		} else {
			return false
		}
		return true
	}
	switch action {
	case "^":
		for j, p := range points {
			if p.kind != 0 {
				i = j
				break
			}
		}
	case "w":
		if kind := points[i].kind; kind != 0 {
			// A nonblank run cannot cross the end-of-row separator.
			for points[i].kind == kind {
				i++
			}
		}
		for points[i].kind == 0 && next() {
		}
	case "b":
		prev()
		for points[i].kind == 0 && prev() {
		}
		kind := points[i].kind
		for i > 0 && points[i-1].kind == kind {
			i--
		}
	case "e":
		next()
		for points[i].kind == 0 && next() {
		}
		kind := points[i].kind
		for i+1 < len(points) && points[i+1].kind == kind {
			i++
		}
	}
	v.row, v.column, v.preferred = row, points[i].col, points[i].col
	v.viewportDetached = false
}
