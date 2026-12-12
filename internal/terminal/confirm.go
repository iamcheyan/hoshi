package terminal

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

// Confirm asks for approval with ordinary terminal lines at the bottom of the
// transcript. It does not create a selector, popup, or floating panel.
func (e *Editor) Confirm(label, prompt string) (allowed bool, err error) {
	if e == nil || e.in == nil || e.out == nil {
		return false, fmt.Errorf("confirmation requires an interactive terminal")
	}
	fd := int(e.in.Fd())
	if !term.IsTerminal(fd) {
		return false, fmt.Errorf("confirmation requires an interactive terminal")
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		return false, err
	}
	defer term.Restore(fd, state)
	e.input.fd = fd
	e.input.alt = false
	e.input.discardPending()

	clearNotice := func() {}
	if e.ApprovalNotice != nil {
		e.ApprovalNotice(label, prompt)
		clearNotice = func() { e.ApprovalNotice("", "") }
	} else {
		rows, showErr := e.showInlineApproval(fd, label, prompt)
		if showErr != nil {
			return false, showErr
		}
		clearNotice = func() {
			if rows > 0 {
				fmt.Fprintf(e.out, "\x1b[%dA\r\x1b[J", rows)
			}
		}
	}
	defer clearNotice()

	for {
		k, text, readErr := e.input.nextRaw()
		if readErr != nil {
			return false, readErr
		}
		if k == 3 || k == 4 || k == 0x1b || k == 13 || k == 10 {
			return false, nil
		}
		if k == keyText {
			switch strings.ToLower(text) {
			case "y":
				return true, nil
			case "n":
				return false, nil
			}
		}
	}
}

func (e *Editor) showInlineApproval(fd int, label, prompt string) (int, error) {
	width, _, err := term.GetSize(fd)
	if err != nil || width < 12 {
		width = 80
	}
	rows := wrapConfirmLabel(label, width-1)
	rows = append(rows, wrapConfirmLabel(prompt, width-1)...)
	for _, row := range rows {
		if _, err := fmt.Fprintln(e.out, row); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

func wrapConfirmLabel(label string, width int) []string {
	var lines []string
	for _, raw := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(label, "\r\n", "\n"), "\r", ""), "\n") {
		plain := safeTopLine(raw, 1<<20)
		wrapped := strings.Split(ansi.Hardwrap(plain, max(1, width), true), "\n")
		lines = append(lines, wrapped...)
	}
	return lines
}
