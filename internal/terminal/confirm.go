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

// Confirm displays a scrollable permission popup; only an explicit y approves.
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

	if e.ApprovalNotice != nil {
		e.ApprovalNotice(label, prompt)
		defer e.ApprovalNotice("", "")
	}

	s := screen{out: e.out, fd: e.displayFD(), anchor: &e.anchor, color: e.Color, composer: e.ComposerRows, restore: e.RestoreFrame, restoreRegion: e.RestoreRegion, paintOverlay: e.PaintOverlay, popupTitle: " Permission · ↑↓ PgUp/PgDn "}
	defer func() { _ = s.clearPopup(); e.PaintBottom() }()
	selected := 0
	matched := 0
	escape := ""
	for {
		width, height := e.Size()
		// The border, padding and selection marker reserve six columns.
		lines := wrapConfirmLabel(prompt+"\n"+label, max(1, min(72, width-2)-6))
		s.suggestions = make([]Completion, len(lines))
		for i, line := range lines {
			s.suggestions[i] = Completion{Label: line}
		}
		s.selected = min(selected, len(lines)-1)
		if err := s.drawPopup(nil, width, height); err != nil {
			return false, err
		}
		if s.popupHeight == 0 {
			return false, fmt.Errorf("terminal too small for permission confirmation")
		}
		if challenge != "" {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if !e.input.ready(100) {
				if escape != "" {
					return false, nil
				}
				continue
			}
			// Read one byte at a time so incomplete escape sequences cannot block cancellation.
			b, readErr := e.input.readByte()
			if readErr != nil {
				return false, readErr
			}
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if escape != "" {
				escape += string(b)
				switch challengeEscape(escape) {
				case "pending":
					continue
				case "up":
					selected = max(0, s.selected-1)
				case "down":
					selected = min(len(lines)-1, s.selected+1)
				case "pageup":
					selected = max(0, s.selected-max(1, s.popupContentHeight-1))
				case "pagedown":
					selected = min(len(lines)-1, s.selected+max(1, s.popupContentHeight-1))
				default:
					return false, nil
				}
				escape = ""
				continue
			}
			if b == 0x1b {
				escape = "\x1b"
				continue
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
		switch k {
		case 3, 4, 0x1b, 13, 10:
			return false, nil
		case keyUp, keyWheelUp:
			selected = max(0, s.selected-1)
		case keyDown, keyWheelDown:
			selected = min(len(lines)-1, s.selected+1)
		case keyPageUp:
			selected = max(0, s.selected-max(1, s.popupContentHeight-1))
		case keyPageDown:
			selected = min(len(lines)-1, s.selected+max(1, s.popupContentHeight-1))
		case keyText:
			switch strings.ToLower(text) {
			case "y":
				return true, nil
			case "n":
				return false, nil
			}
		}
	}
}

// Challenge input permits only navigation sequences; everything else denies.
func challengeEscape(seq string) string {
	switch seq {
	case "\x1b[", "\x1b[5", "\x1b[6":
		return "pending"
	case "\x1b[A":
		return "up"
	case "\x1b[B":
		return "down"
	case "\x1b[5~":
		return "pageup"
	case "\x1b[6~":
		return "pagedown"
	default:
		return "deny"
	}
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
