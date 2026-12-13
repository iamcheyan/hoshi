package main

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/theme"
)

// queueRows mirrors Pi's pending-message display: steering first, followed by
// follow-ups and the shortcut for returning everything to the editor.
func (a *app) queueRows(width int) []string {
	messages := a.queuedMessages()
	if len(messages) == 0 || width < 2 {
		return nil
	}
	rows := make([]string, 0, len(messages)+1)
	for _, followUp := range []bool{false, true} {
		for _, msg := range messages {
			if msg.FollowUp != followUp {
				continue
			}
			label := "Steering: "
			if followUp {
				label = "Follow-up: "
			}
			text := strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return ' '
				}
				return r
			}, ansi.Strip(msg.Text))
			if strings.TrimSpace(text) == "" && len(msg.Images) > 0 {
				text = fmt.Sprintf("[%d image(s)]", len(msg.Images))
			}
			rows = append(rows, ansi.Truncate(" "+label+strings.TrimSpace(text), width-1, "…"))
		}
	}
	rows = append(rows, ansi.Truncate(" ↳ Alt+↑ to edit all queued messages", width-1, "…"))
	if a.color {
		for i := range rows {
			rows[i] = "\x1b[" + theme.Current().Muted + "m" + rows[i] + "\x1b[0m"
		}
	}
	return rows
}

func (a *app) queueSummary() string {
	var rows []string
	for _, m := range a.queuedMessages() {
		label := "Steering: "
		if m.FollowUp {
			label = "Follow-up: "
		}
		rows = append(rows, label+strings.TrimSpace(m.Text))
	}
	return strings.Join(rows, "\n")
}
