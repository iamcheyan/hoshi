package terminal

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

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
	if *pending != "" {
		p := *pending
		*pending = ""
		if p == "g" && k == keyText && text == "g" {
			v.row = 0
			v.top = 0
			v.viewportDetached = false
			v.move(keyHome, "", 1)
			return true
		}
		if p == "z" && k == keyText {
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
	delta := 0
	switch k {
	case 4:
		delta = max(1, height/2)
	case 21:
		delta = -max(1, height/2)
	case 6:
		delta = max(1, height-2)
	case 2:
		delta = -max(1, height-2)
	case 5:
		delta = 1
	case 25:
		delta = -1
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
		v.basicMotion(text)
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
