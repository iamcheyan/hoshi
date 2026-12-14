package terminal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

// Confirm asks for approval with ordinary terminal lines at the bottom of the
// transcript. It does not create a selector, popup, or floating panel.
func (e *Editor) Confirm(label, prompt string) (bool, error) {
	return e.confirm(context.Background(), label, prompt, "")
}

// ConfirmChallenge requires an unpredictable response, so input queued before
// the approval request cannot accidentally authorize it, on any platform.
func (e *Editor) ConfirmChallenge(label, prompt string) (bool, error) {
	return e.ConfirmChallengeContext(context.Background(), label, prompt)
}

// ConfirmChallengeContext denies approval if ctx is canceled while awaiting input.
func (e *Editor) ConfirmChallengeContext(ctx context.Context, label, prompt string) (bool, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return false, fmt.Errorf("confirmation challenge: %w", err)
	}
	challenge := hex.EncodeToString(nonce[:])
	return e.confirm(ctx, label, prompt+" "+challenge, challenge)
}

func (e *Editor) confirm(ctx context.Context, label, prompt, challenge string) (allowed bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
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

	matched := 0
	for {
		if challenge != "" {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if !e.input.ready(100) {
				continue
			}
			// Read one byte: rune and escape-sequence parsing can block on
			// incomplete input, preventing cancellation of the approval.
			b, readErr := e.input.readByte()
			if readErr != nil {
				return false, readErr
			}
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if b == '\r' || b == '\n' {
				return matched == len(challenge), nil
			}
			if matched >= len(challenge) || b != challenge[matched] {
				return false, nil
			}
			matched++
			continue
		}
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
