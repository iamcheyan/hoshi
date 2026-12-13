package terminal

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
	"strings"
	"unicode"
)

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
	type point struct{ row, col, kind int }
	var points []point
	for row, line := range v.rows {
		g := uniseg.NewGraphemes(ansi.Strip(line))
		col := 0
		for g.Next() {
			r := []rune(g.Str())[0]
			kind := 2
			if unicode.IsSpace(r) {
				kind = 0
			} else if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
				kind = 1
			}
			points = append(points, point{row, col, kind})
			col += g.Width()
		}
		points = append(points, point{row, col, 0})
	}
	if len(points) == 0 {
		return
	}
	i := 0
	for j, p := range points {
		if p.row < v.row || p.row == v.row && p.col <= v.column {
			i = j
		} else {
			break
		}
	}
	switch action {
	case "^":
		for j, p := range points {
			if p.row == v.row && p.kind != 0 {
				i = j
				break
			}
		}
	case "w":
		kind := points[i].kind
		if kind != 0 {
			for i < len(points)-1 && points[i].kind == kind {
				i++
			}
		}
		for i < len(points)-1 && points[i].kind == 0 {
			i++
		}
	case "b":
		if i > 0 {
			i--
		}
		for i > 0 && points[i].kind == 0 {
			i--
		}
		kind := points[i].kind
		for i > 0 && points[i-1].kind == kind {
			i--
		}
	case "e":
		if i < len(points)-1 {
			i++
		}
		for i < len(points)-1 && points[i].kind == 0 {
			i++
		}
		kind := points[i].kind
		for i < len(points)-1 && points[i+1].kind == kind {
			i++
		}
	}
	v.row, v.column, v.preferred = points[i].row, points[i].col, points[i].col
	v.viewportDetached = false
}
