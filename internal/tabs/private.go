package tabs

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/theme"
)

const MaxPrivatePrompt = 64 << 10

type privateDraft struct {
	text    string
	pending <-chan error
	notice  string
}

func (p *frontend) claim(s *Session) bool {
	if s == nil {
		return false
	}
	if _, ok := p.controller.Controller.(PrivateComposer); !ok {
		return true
	}
	owner, exists := p.shared.native[s]
	if !exists {
		p.shared.native[s] = p
		return true
	}
	return owner == p
}

func (p *frontend) ownsTab(id string) bool {
	for _, v := range p.host.views {
		if v.ID == id && v.Session != nil {
			return p.shared.native[v.Session] == p
		}
	}
	return false
}

func (p *frontend) draft(id string) *privateDraft {
	d := p.drafts[id]
	if d == nil {
		d = &privateDraft{}
		p.drafts[id] = d
	}
	return d
}

func (p *frontend) pollDrafts() {
	for _, d := range p.drafts {
		if d.pending == nil {
			continue
		}
		select {
		case err := <-d.pending:
			d.pending = nil
			if err == nil {
				d.text, d.notice = "", "Sent"
			} else {
				d.notice = err.Error()
			}
		default:
		}
	}
}

func (p *frontend) privateInput(session *Session, data []byte) bool {
	for _, v := range p.host.views {
		if v.Session != session {
			continue
		}
		if !v.Open {
			return true
		}
		if p.claim(session) {
			return false
		}
		d := p.draft(v.ID)
		if d.pending != nil {
			return true
		}
		s := string(data)
		switch s {
		case "\r", "\n":
			if strings.TrimSpace(d.text) == "" {
				return true
			}
			done, err := p.controller.Controller.(PrivateComposer).SubmitPrompt(v.ID, session, d.text)
			if err != nil {
				d.notice = err.Error()
			} else {
				d.pending, d.notice = done, "Queued for this tab"
			}
		case "\x7f", "\b":
			_, n := utf8.DecodeLastRuneInString(d.text)
			d.text = d.text[:len(d.text)-n]
			d.notice = ""
		case "\x03":
			d.text, d.notice = "", ""
		default:
			if payload, ok := strings.CutPrefix(s, bracketedPasteStart); ok {
				s, _ = strings.CutSuffix(payload, bracketedPasteEnd)
				s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
			} else if strings.HasPrefix(s, "\x1b") {
				return true
			}
			s = strings.Map(func(r rune) rune {
				if unicode.IsControl(r) && r != '\n' && r != '\t' {
					return -1
				}
				return r
			}, s)
			if len(d.text)+len(s) > MaxPrivatePrompt {
				d.notice = "Draft limit reached; text not inserted"
				return true
			}
			if s != "" {
				d.text += s
				d.notice = ""
			}
		}
		return true
	}
	return true // stale mouse or paste target
}

// Secondary viewers never render the PTY: even cropped PTY output can contain
// a native composer, a search, a tool approval, or an inline selector.
func (p *frontend) privateView(v View, rows []string) bool {
	composer, ok := p.controller.Controller.(PrivateComposer)
	if !ok || p.claim(v.Session) {
		return false
	}
	if len(rows) < 2 {
		return true
	}
	d := p.draft(v.ID)
	width := p.host.width
	pal := theme.Current()
	note := "Private draft · " + v.Status + " · Enter sends"
	if d.notice != "" {
		note = "Private draft · " + d.notice
	}
	transcript := composer.Transcript(v.ID, v.Session)
	lines := strings.Split(transcript, "\n")
	room := max(0, len(rows)-3)
	for i, line := range lines[max(0, len(lines)-room):] {
		rows[1+i] = ansi.Truncate(plain(line), width, "…")
	}
	if len(rows) > 2 {
		rows[len(rows)-2] = paint(pal.Muted, ansi.Truncate(note, width, "…"))
	}
	text := strings.NewReplacer("\n", " ↵ ", "\t", " ").Replace(d.text)
	if text == "" {
		text = "Type a private text prompt"
	}
	if width > 2 {
		rows[len(rows)-1] = paint(pal.Prompt, "› "+ansi.Truncate(text, width-2, "…"))
	}
	return true
}
