package tabs

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/theme"
)

func (p *frontend) claim(s *Session) bool {
	if s == nil {
		return false
	}
	owner, exists := p.shared.native[s]
	if !exists || owner == nil {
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

func (p *frontend) readOnlyInput(session *Session, _ []byte) bool {
	for _, v := range p.host.views {
		if v.Session != session {
			continue
		}
		if !v.Open {
			return true
		}
		return !p.claim(session)
	}
	return true
}

func ownerStatus(p *frontend, session *Session) string {
	if p == nil {
		return "available to take over"
	}
	for _, v := range p.host.views {
		if v.Session == session {
			return fmt.Sprintf("window %s · %s", v.ID, v.Status)
		}
	}
	return "another window"
}

// privateView renders the shared PTY snapshot without exposing an input path.
// The notice identifies the current writer so a secondary window is visibly
// read-only while still observing output in real time.
func (p *frontend) privateView(v View, rows []string) bool {
	if v.Session == nil {
		return false
	}
	if _, exists := p.shared.native[v.Session]; !exists && p.host.active == v.ID {
		p.claim(v.Session)
	}
	if p.shared.native[v.Session] == p {
		return false
	}
	if len(rows) < 2 {
		return true
	}
	width := p.host.width
	body := strings.Split(strings.ReplaceAll(v.Session.render(), "\r\n", "\n"), "\n")
	room := max(0, len(rows)-2)
	for i, line := range body[max(0, len(body)-room):] {
		rows[1+i] = ansi.Truncate(line, width, "")
	}
	role := theme.Current().Muted
	rows[len(rows)-1] = paint(role, ansi.Truncate("Read-only · "+ownerStatus(p.shared.native[v.Session], v.Session), width, "…"))
	return true
}

// Keep the old method name at the input seam so host routing remains explicit.
func (p *frontend) privateInput(session *Session, data []byte) bool {
	return p.readOnlyInput(session, data)
}
