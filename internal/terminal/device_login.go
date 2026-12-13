package terminal

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/theme"
	"golang.org/x/term"
)

// DeviceLoginPopup shows short-lived authorization instructions without adding
// them to the conversation. The result channel must be buffered.
func (e *Editor) DeviceLoginPopup(ctx context.Context, title, address, code, waiting, cancelHint, url, copySent, copyFailed string, done <-chan error) (error, bool) {
	if e == nil || e.in == nil || !term.IsTerminal(int(e.in.Fd())) {
		return fmt.Errorf("device sign-in requires an interactive terminal"), true
	}
	fd := int(e.in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return err, true
	}
	defer term.Restore(fd, state)
	e.input.fd, e.input.alt = fd, false
	s := screen{out: e.out, fd: fd, anchor: &e.anchor, restore: e.RestoreFrame, restoreRegion: e.RestoreRegion, paintOverlay: e.PaintOverlay}
	defer func() { _ = s.clearPopup(); e.PaintBottom() }()
	copyStatus := ""
	draw := func() {
		width, height := terminalSize(fd)
		w := min(74, width-2)
		if w < 8 || height < 7 {
			return
		}
		lines := []string{title}
		for _, text := range []string{address, code, waiting, cancelHint} {
			lines = append(lines, strings.Split(ansi.Hardwrap(singleLine(ansi.Strip(text)), w-4, true), "\n")...)
		}
		if copyStatus != "" {
			lines = append(lines, strings.Split(ansi.Hardwrap(copyStatus, w-4, true), "\n")...)
		}
		h := min(max(7, len(lines)+2), height-2)
		p := theme.Current()
		fg, bg := p.MenuFG, p.MenuBG
		if fg == "" {
			fg = "37"
		}
		if bg == "" {
			bg = "48;2;24;24;24"
		}
		style := "\x1b[" + fg + ";" + bg + "m"
		row := func(text string) string {
			text = ansi.Truncate(singleLine(ansi.Strip(text)), w-4, "…")
			return style + "│ " + text + strings.Repeat(" ", max(0, w-3-visibleWidth(text))) + "│\x1b[0m"
		}
		rows := []string{style + "╭" + strings.Repeat("─", w-2) + "╮\x1b[0m"}
		for i := 0; i < h-2; i++ {
			text := ""
			if i < len(lines) {
				text = lines[i]
			}
			rows = append(rows, row(text))
		}
		rows = append(rows, style+"╰"+strings.Repeat("─", w-2)+"╯\x1b[0m")
		top, left := (height-h)/2+1, (width-w)/2+1
		if s.popupHeight > 0 && (s.popupTop != top || s.popupLeft != left || s.popupWidth != w || s.popupHeight != h) {
			_ = s.clearPopup()
		}
		if s.paintOverlay != nil {
			s.presentPopupOverlay(top, left, rows)
		} else {
			var b strings.Builder
			b.WriteString("\x1b7")
			for i, text := range rows {
				fmt.Fprintf(&b, "\x1b[%d;%dH%s", top+i, left, text)
			}
			b.WriteString("\x1b8")
			_, _ = io.WriteString(s.out, b.String())
		}
		s.popupTop, s.popupLeft, s.popupWidth, s.popupHeight = top, left, w, h
	}
	draw()
	defer func() { _, _ = io.WriteString(e.out, "\x1b[?25l\x1b[0 q") }()
	for {
		select {
		case err := <-done:
			return err, false
		case <-ctx.Done():
			return ctx.Err(), true
		default:
		}
		if !e.input.ready(100) {
			draw()
			continue
		}
		k, text, err := e.input.next()
		if err != nil {
			return err, true
		}
		if k == 3 || k == 0x1b {
			return context.Canceled, true
		}
		if k == keyText && (text == "y" || text == "Y") {
			_, err := fmt.Fprintf(e.out, "\x1b]52;c;%s\a", base64.StdEncoding.EncodeToString([]byte(url)))
			if err != nil {
				copyStatus = copyFailed
			} else {
				copyStatus = copySent
			}
			draw()
		}
		time.Sleep(time.Millisecond)
	}
}
