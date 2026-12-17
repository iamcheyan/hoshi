package terminal

import (
	"slices"
	"strings"
)

// commandLine belongs to the reader, never the INSERT or queued draft.
type commandLine struct {
	text         []rune
	pos, history int
	scratch      string
	hints        []Completion
	matches      []Completion
	cycle        int
}

func (c *commandLine) set(text string) {
	c.text = []rune(singleLine(text))
	c.pos = len(c.text)
}

func (c *commandLine) suggest(e *Editor) {
	c.hints = nil
	c.matches = nil
	c.cycle = 0
	if e.Suggest == nil {
		return
	}
	for _, item := range e.Suggest("/" + string(c.text)) {
		if !item.Disabled && item.Value != "" {
			c.matches = append(c.matches, item)
		}
	}
	c.hints = c.matches
	// Some providers put usage only on the command's own label.
	if name, _, args := strings.Cut(string(c.text), " "); args && len(c.hints) == 0 && name != "" {
		for _, item := range e.Suggest("/" + name) {
			if !item.Disabled && strings.TrimSpace(item.Value) == "/"+name {
				c.hints = []Completion{item}
				break
			}
		}
	}
}

func (c *commandLine) handle(e *Editor, k key, text string) (value string, closed bool) {
	h := e.colonHistory
	switch k {
	case 0x1b, 3:
		return "", true
	case '\r', '\n':
		cmd := strings.TrimSpace(string(c.text))
		if cmd == "" {
			return "", true
		}
		if len(h) == 0 || h[len(h)-1] != cmd {
			e.colonHistory = append(h, cmd)
		}
		return "/" + cmd, true
	case '\t':
		// Keep the original prefix's candidates until the next edit.
		if len(c.matches) > 0 {
			matches, index := c.matches, c.cycle
			c.set(strings.TrimPrefix(matches[index].Value, "/"))
			c.suggest(e)
			if len(c.hints) == 0 {
				c.hints = matches[index : index+1]
			}
			if len(matches) > 1 || len(c.matches) == 0 {
				c.matches, c.cycle = matches, (index+1)%len(matches)
			}
		}
		return "", false
	case keyUp, keyDown:
		if c.history == len(h) {
			c.scratch = string(c.text)
		}
		if k == keyUp {
			c.history = max(0, c.history-1)
		} else {
			c.history = min(len(h), c.history+1)
		}
		if c.history == len(h) {
			c.set(c.scratch)
		} else {
			c.set(h[c.history])
		}
	case keyText, keyPaste:
		r := []rune(singleLine(text))
		c.text = slices.Insert(c.text, c.pos, r...)
		c.pos += len(r)
	case keyBackspace, 127:
		if c.pos > 0 {
			c.text = slices.Delete(c.text, c.pos-1, c.pos)
			c.pos--
		}
	case keyDelete, 4:
		if c.pos < len(c.text) {
			c.text = slices.Delete(c.text, c.pos, c.pos+1)
		}
	case keyLeft, 2:
		c.pos = max(0, c.pos-1)
	case keyRight, 6:
		c.pos = min(len(c.text), c.pos+1)
	case keyHome, 1:
		c.pos = 0
	case keyEnd, 5:
		c.pos = len(c.text)
	case 21:
		c.text = c.text[c.pos:]
		c.pos = 0
	default:
		return "", false
	}
	c.suggest(e)
	return "", false
}

func (c *commandLine) render(width int) (string, int) {
	start := c.pos
	col := 2
	for start > 0 {
		w := visibleWidth(string(c.text[start-1]))
		if col+w > width {
			break
		}
		col += w
		start--
	}
	line := ":" + string(c.text[start:])
	for _, item := range c.hints {
		label := strings.TrimSpace(item.Label)
		if label == "" {
			label = strings.TrimSpace(item.Value)
		}
		if strings.HasPrefix(label, "/") {
			label = ":" + label[1:]
		} else if !strings.HasPrefix(label, ":") {
			label = ":" + strings.TrimSpace(strings.TrimPrefix(item.Value, "/")) + " " + label
		}
		line += "  " + singleLine(label)
		if visibleWidth(line) >= width {
			break
		}
	}
	return truncatePlain(line, max(0, width-1)), min(width, col)
}
