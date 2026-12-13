package terminal

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// One cell is a text grapheme or an atomic image/paste. A typed label cannot
// create an attachment. seq records insertion order, not position.
type cell struct {
	Part
	seq int
}

func (c cell) atomic() bool { return c.Image != nil || c.Paste != nil || c.File != nil }

func pasteLines(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
}

type draft struct {
	cells []cell
	pos   int
	seq   int
}

func newDraft(parts []Part) draft {
	var d draft
	for _, p := range parts {
		d.insertText(cleanText(p.Text))
		if p.File != nil {
			d.seq++
			d.cells = append(d.cells, cell{Part: Part{File: p.File}, seq: d.seq})
			d.pos++
		}
		if p.Image != nil {
			d.seq++
			d.cells = append(d.cells, cell{Part: Part{Image: p.Image}, seq: d.seq})
			d.pos++
		}
		if p.Paste != nil {
			text := cleanText(*p.Paste)
			d.seq++
			d.cells = append(d.cells, cell{Part: Part{Paste: &text}, seq: d.seq})
			d.pos++
		}
	}
	return d
}

func cleanText(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

func cellsFor(text string) []cell {
	var cells []cell
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		cells = append(cells, cell{Part: Part{Text: g.Str()}})
	}
	return cells
}

// moveDraftVertical uses the same wrapping and display widths as the renderer.
// A negative preferred column starts a new vertical movement sequence.
func moveDraftVertical(d *draft, lead string, width int, label func(cell) string, direction int, preferred *int) bool {
	rows, row, col := layout(lead, d.cells, d.pos, width, label)
	if len(rows) <= 1 {
		return false
	}
	if *preferred < 0 {
		*preferred = col
	}
	target := row + direction
	if target < 0 || target >= len(rows) {
		return true
	}
	best, distance := d.pos, int(^uint(0)>>1)
	// Cursor rows are monotonic. Binary-search the target row and then its
	// nearest column, avoiding a full re-layout for every draft character.
	position := func(i int) (int, int) {
		_, r, c := layout(lead, d.cells, i, width, label)
		return r, c
	}
	lo, hi := 0, len(d.cells)+1
	for lo < hi {
		mid := (lo + hi) / 2
		r, _ := position(mid)
		if r < target {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	for i := lo; i <= len(d.cells); i++ {
		r, c := position(i)
		if r != target {
			break
		}
		delta := c - *preferred
		if delta < 0 {
			delta = -delta
		}
		if delta < distance {
			best, distance = i, delta
		}
		if c >= *preferred {
			break
		}
	}
	if distance != int(^uint(0)>>1) {
		d.pos = best
	}
	return true
}

func foldsPaste(text string) bool {
	return pasteLines(text) > 10 || utf8.RuneCountInString(text) > 1000
}

func (d *draft) insertPaste(text string) {
	if foldsPaste(text) {
		d.seq++
		d.cells = slices.Insert(d.cells, d.pos, cell{Part: Part{Paste: &text}, seq: d.seq})
		d.pos++
		return
	}
	d.insertText(text)
}

func (d *draft) expandPaste() {
	index := d.pos - 1
	if index < 0 || d.cells[index].Paste == nil {
		index = d.pos
	}
	if index >= 0 && index < len(d.cells) && d.cells[index].Paste != nil {
		text := *d.cells[index].Paste
		d.remove(index)
		d.pos = index
		d.insertText(text)
	}
}

func (d *draft) insertText(text string) {
	if text == "" {
		return
	}
	// Re-segment the text around the splice, since e.g. an accent or a ZWJ
	// typed as a new key can join an existing grapheme across the cursor.
	l, r := d.pos, d.pos
	if l > 0 && !d.cells[l-1].atomic() {
		l--
		text = d.cells[l].Text + text
	}
	cursor := len(text)
	if r < len(d.cells) && !d.cells[r].atomic() {
		text += d.cells[r].Text
		r++
	}
	cells := cellsFor(text)
	d.pos = l
	for _, c := range cells {
		if cursor <= 0 {
			break
		}
		d.pos++
		cursor -= len(c.Text)
	}
	d.cells = slices.Replace(d.cells, l, r, cells...)
}

func (d *draft) remove(pos int) {
	if pos >= 0 && pos < len(d.cells) {
		d.deleteRange(pos, pos+1)
	}
}

func (d *draft) deleteRange(start, end int) {
	d.cells = slices.Delete(d.cells, start, end)
	d.pos -= max(0, min(d.pos, end)-start)
	if start > 0 && start < len(d.cells) && !d.cells[start-1].atomic() && !d.cells[start].atomic() {
		if text := d.cells[start-1].Text + d.cells[start].Text; uniseg.GraphemeClusterCount(text) == 1 {
			d.cells[start-1].Text = text
			d.cells = slices.Delete(d.cells, start, start+1)
			if d.pos > start {
				d.pos--
			}
		}
	}
}

func (d *draft) wordBoundary(direction int) int {
	pos := d.pos
	index := func() int { return pos + min(direction, 0) }
	valid := func() bool { return index() >= 0 && index() < len(d.cells) }
	for valid() && wordClass(d.cells[index()]) == 0 {
		pos += direction
	}
	if valid() {
		class := wordClass(d.cells[index()])
		pos += direction
		for class != 3 && valid() && wordClass(d.cells[index()]) == class {
			pos += direction
		}
	}
	return pos
}

func wordClass(c cell) int {
	if c.atomic() {
		return 3
	}
	r, _ := utf8.DecodeRuneInString(c.Text)
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_':
		return 1
	default:
		return 2
	}
}

func (d *draft) dropNewest() {
	newest, seq := -1, 0
	for i, c := range d.cells {
		if c.seq > seq {
			newest, seq = i, c.seq
		}
	}
	d.remove(newest)
}

func (d *draft) recallDraft(recalled draft) {
	// Only the current draft's pending images follow history navigation.
	for _, c := range d.cells {
		if c.Image != nil {
			recalled.seq++
			c.seq = recalled.seq
			recalled.cells = append(recalled.cells, c)
		}
	}
	*d = recalled
}

func (d *draft) recall(text string) {
	// The text history already includes expanded pasted content. Preserve only
	// pending images, not a second copy of a folded paste.
	d.cells = append(cellsFor(text), slices.DeleteFunc(d.cells, func(c cell) bool { return c.Image == nil })...)
	d.pos = len(d.cells)
	for d.pos > 0 && d.cells[d.pos-1].Image != nil {
		d.pos--
	}
}

func (d *draft) parts() []Part {
	var result []Part
	var text strings.Builder
	for _, c := range d.cells {
		if !c.atomic() {
			text.WriteString(c.Text)
			continue
		}
		if text.Len() > 0 {
			result = append(result, Part{Text: text.String()})
			text.Reset()
		}
		result = append(result, c.Part)
	}
	if text.Len() > 0 {
		result = append(result, Part{Text: text.String()})
	}
	return result
}

// hasMessageContent treats pasted text like typed text, while preserving attachments.
func hasMessageContent(parts []Part) bool {
	for _, p := range parts {
		if p.Image != nil || p.File != nil || strings.TrimSpace(p.Text) != "" || (p.Paste != nil && strings.TrimSpace(*p.Paste) != "") {
			return true
		}
	}
	return false
}

func (d *draft) atBoundary() bool {
	return d.pos == 0 || d.cells[d.pos-1].atomic() || strings.TrimSpace(d.cells[d.pos-1].Text) == ""
}

func (d *draft) lineStart() {
	for d.pos > 0 && d.cells[d.pos-1].Text != "\n" {
		d.pos--
	}
}

func (d *draft) lineEnd() {
	for d.pos < len(d.cells) && d.cells[d.pos].Text != "\n" {
		d.pos++
	}
}

func (d *draft) plainSingleLine() bool {
	for _, c := range d.cells {
		if c.atomic() || c.Text == "\n" {
			return false
		}
	}
	return true
}

func (d *draft) plainText() string {
	var b strings.Builder
	for _, c := range d.cells {
		if !c.atomic() {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}
