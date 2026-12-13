package terminal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/theme"
	"github.com/rivo/uniseg"
	"golang.org/x/term"
)

// BrowserPolicy describes navigation bindings supplied by a browser plugin manifest.
// Actions: quit, up, down, page-up, page-down, top, bottom, left, right, home, end, export.
type BrowserPolicy struct {
	Bindings map[string]string `json:"bindings"`
}

// ParseBrowserPolicy decodes manifest behavior data without granting it terminal ownership.
func ParseBrowserPolicy(data []byte) (BrowserPolicy, error) {
	var p BrowserPolicy
	if err := json.Unmarshal(data, &p); err != nil {
		return BrowserPolicy{}, err
	}
	if len(p.Bindings) == 0 {
		return BrowserPolicy{}, errors.New("browser policy has no bindings")
	}
	for key, action := range p.Bindings {
		if len([]rune(key)) != 1 || !validBrowserAction(action) {
			return BrowserPolicy{}, fmt.Errorf("invalid browser binding %q: %q", key, action)
		}
	}
	return p, nil
}

// DefaultBrowserPolicy is the built-in read-only navigation for session
// browsing. It keeps explicit browsing (Esc while browsing is enabled, or
// opening a session from /resume) working with Vim-style keybindings.
func DefaultBrowserPolicy() BrowserPolicy {
	return BrowserPolicy{Bindings: map[string]string{
		"q": "quit", "i": "quit", "I": "quit", "a": "quit", "A": "quit", "o": "quit", "O": "quit",
		"k": "up", "j": "down", "K": "page-up", "J": "page-down", "v": "visual", "y": "copy",
		"g": "top", "G": "bottom", "h": "left", "l": "right",
		"0": "home", "$": "end", "e": "export",
	}}
}

func validBrowserAction(action string) bool {
	switch action {
	case "quit", "browse", "up", "down", "page-up", "page-down", "top", "bottom", "left", "right", "home", "end", "export", "visual", "copy":
		return true
	}
	return false
}

type transcriptView struct {
	rows                        []string
	row, column, preferred, top int
	policy                      BrowserPolicy
	visual                      bool
	visualLine                  bool
	visualStart                 int
	visualColumn                int
	mouseRow, mouseColumn       int
	viewportDetached            bool
	followLatest                bool
	newRowsBelow                int
	autoReturn                  bool
}

// Wheel scrolling moves the viewport alone, leaving the reading cursor and any
// visual selection anchored to their original document rows.
func (v *transcriptView) scrollViewport(lines, visible int) {
	v.top = max(0, min(v.top+lines, len(v.rows)-visible))
	v.viewportDetached = true
}

// enableReaderMouse scopes mouse reporting to interactive input in the primary
// screen. A nested reader shares the outer editor's reporting session.
func (e *Editor) enableReaderMouse() func() {
	if e.InAltScreen || e.readerMouse || e.BrowserPolicy == nil || e.Transcript == nil {
		return func() {}
	}
	e.readerMouse = true
	_, _ = io.WriteString(e.out, "\x1b[?1000h\x1b[?1002h\x1b[?1006h")
	return func() {
		_, _ = io.WriteString(e.out, "\x1b[?1006l\x1b[?1002l\x1b[?1000l")
		e.readerMouse = false
	}
}

func (e *Editor) startsReading(k key, menu bool) bool {
	switch k {
	case 0x1b:
		return !menu
	case keyWheelUp:
		return !e.wheelScrollInterrupted(k)
	case keyPageUp, keyPageDown:
		return !menu
	case keyCtrlUp, keyCtrlDown:
		return true
	}
	return false
}

func readerKey(k key) key {
	switch k {
	case keyCtrlUp:
		return keyUp
	case keyCtrlDown:
		return keyDown
	}
	return k
}

func (v *transcriptView) atLatest(visible int) bool {
	return v.top >= max(0, len(v.rows)-visible)
}

func (v *transcriptView) move(k key, text string, page int) bool {
	action := ""
	switch k {
	case 0x1b, 3, '\r', '\n', keyNewline:
		action = "quit"
	case keyUp:
		action = "up"
	case keyDown:
		action = "down"
	case keyPageUp:
		action = "page-up"
	case keyPageDown:
		action = "page-down"
	case keyLeft:
		action = "left"
	case keyRight:
		action = "right"
	case keyHome:
		action = "home"
	case keyEnd:
		action = "end"
	case keyText:
		switch text {
		case "i", "I", "a", "A", "o", "O":
			action = "quit"
		default:
			action = v.policy.Bindings[text]
		}
	}
	step := 0
	switch action {
	case "quit", "export", "browse", "copy":
		return false
	case "up":
		step = -1
	case "down":
		step = 1
	case "page-up":
		step = -page
		v.top += step
	case "page-down":
		step = page
		v.top += step
	case "top":
		step = -v.row
	case "bottom":
		step = len(v.rows) - 1 - v.row
	case "left":
		v.preferred = max(0, v.column-1)
	case "right":
		v.preferred = v.column + 1
	case "home":
		v.preferred = 0
	case "end":
		v.preferred = ansi.StringWidth(v.rows[v.row])
	}
	v.row = max(0, min(len(v.rows)-1, v.row+step))
	line := ansi.Strip(v.rows[v.row])
	limit := v.preferred
	movingRight := action == "right"
	g := uniseg.NewGraphemes(line)
	col := 0
	v.column = 0
	for g.Next() {
		if movingRight && col >= limit {
			v.column = col
			break
		}
		if !movingRight && col > limit {
			break
		}
		v.column = col
		col += g.Width()
	}
	if action == "left" || action == "home" || action == "end" || action == "right" {
		v.preferred = v.column
	}
	return true
}

// BrowseTranscript opens the read-only conversation browser outside an input prompt.
func (e *Editor) BrowseTranscript(transcript func(int) string) (err error) {
	if e.in == nil || transcript == nil || e.BrowserPolicy == nil {
		return errors.New("conversation browser unavailable")
	}
	fd := int(e.in.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("conversation browser requires an interactive terminal")
	}
	// Standalone callers (notably /resume after its selector exits) arrive in
	// cooked mode. The input editor already owns raw mode when it opens the
	// browser through Esc, but a selected Hoshi/Pi session does not.
	state, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, term.Restore(fd, state)) }()
	e.input.fd = fd
	e.input.alt = false
	previous, export := e.Transcript, e.TranscriptExport
	e.Transcript, e.TranscriptExport = transcript, nil
	defer func() { e.Transcript, e.TranscriptExport = previous, export }()
	return e.browseTranscript(fd)
}

var errBusyBrowserPaused = errors.New("busy conversation browser paused for a prompt")

// The full-screen reader borrows the chat body; the inline reader uses a
// temporary alternate buffer so it does not disturb the inline draft.
func (e *Editor) browseTranscript(fd int) error {
	return e.browseTranscriptUntil(fd, nil, nil, nil, keyIgnore, nil)
}

func (e *Editor) browseTranscriptUntil(fd int, pause <-chan bool, stop <-chan struct{}, interrupt func(), initial key, resizeComposer func() error) (err error) {
	if e.BrowserPolicy == nil || e.Transcript == nil {
		return errors.New("conversation browser unavailable")
	}
	restoreMouse := func() {}
	resumingReader := e.resumeReader != nil && e.InAltScreen
	var viewState *transcriptView
	defer func() {
		if e.resumeReader != nil && e.InAltScreen {
			return
		}
		if viewState != nil && e.TranscriptPosition != nil {
			if viewState.followLatest {
				e.TranscriptPosition(-1)
			} else {
				e.TranscriptPosition(viewState.top)
			}
		}
		e.input.alt = false
		if e.OnBrowseMode != nil {
			e.OnBrowseMode(false)
		}
		var restore error
		if !e.InAltScreen {
			_, restore = io.WriteString(e.out, "\x1b[?1049l")
		} else if !e.anchor.active && e.RestoreFrame != nil {
			e.RestoreFrame()
		}
		if !e.InAltScreen && e.anchor.active {
			// DECSTBM can be shared by the main and alternate buffers.
			_, margin := fmt.Fprintf(e.out, "\x1b7\x1b[%d;%dr\x1b8", e.anchor.topLines+1, e.anchor.height-e.anchor.lines-e.anchor.composer)
			restore = errors.Join(restore, margin)
		}
		restoreMouse()
		if e.InAltScreen && e.anchor.active && e.activeScreen != nil {
			s := e.activeScreen
			_, cursor := fmt.Fprintf(e.out, "\x1b[%d;%dH", e.RegionBottom()+1+s.row, 1+s.col)
			restore = errors.Join(restore, cursor)
		}
		_, cursorStyle := io.WriteString(e.out, "\x1b[5 q")
		_, show := io.WriteString(e.out, "\x1b[?25h")
		restore = errors.Join(restore, cursorStyle)
		err = errors.Join(err, restore, show)
	}()
	// Hide before switching screens so the initial cursor position cannot flash.
	if !resumingReader {
		enter := "\x1b[?25l\x1b[?1049h\x1b[?25l\x1b[r"
		if e.InAltScreen {
			enter = "\x1b[?25l"
		}
		if _, err = io.WriteString(e.out, enter); err != nil {
			return err
		}
	}
	restoreMouse = e.enableReaderMouse()
	_, _ = io.WriteString(e.out, "\x1b[2 q")
	if e.OnBrowseMode != nil {
		e.OnBrowseMode(true)
	}
	v := transcriptView{row: -1, policy: *e.BrowserPolicy}
	if e.resumeReader != nil {
		v = *e.resumeReader
		e.resumeReader = nil
	}
	viewState = &v
	var width, previousTop int
	var previous []string
	var exportNotice string
	fullscreenReading := false
	if e.InAltScreen && e.activeScreen != nil {
		if err := e.activeScreen.clearPopup(); err != nil {
			return err
		}
	}

	lastTranscriptRefresh := time.Now()
redraw:
	for {
		select {
		case <-stop:
			e.resumeReader = &v
			return nil
		default:
		}
		w, height := terminalSize(fd)
		var footer []string
		if !fullscreenReading && !e.InAltScreen && e.bottom != nil && height >= 3 {
			footer = e.bottom(w)
			if len(footer) >= height-1 {
				footer = nil
			}
		}
		topRows, bodyRows := 0, height-len(footer)
		if e.InAltScreen && !fullscreenReading {
			if s := e.activeScreen; resizeComposer != nil && s != nil && (s.lastWidth != w || s.lastHeight != height) {
				if err := resizeComposer(); err != nil {
					return err
				}
			}
			if top, bottom := e.BodyRegion(); top > 0 && bottom >= top {
				topRows, bodyRows = top-1, min(height, bottom)-top+1
			} else if e.ComposerRows > 0 {
				bodyRows = height - e.ComposerRows
			}
			bodyRows = max(1, bodyRows)
		}
		notice := exportNotice
		if notice == "" && v.newRowsBelow > 0 && !v.followLatest && e.TranscriptLiveHint != nil {
			notice = e.TranscriptLiveHint(v.newRowsBelow)
		}
		visible := bodyRows
		if (!e.InAltScreen || notice != "") && bodyRows > 1 {
			visible--
		}
		if width != w {
			previous = nil
			width = w
			previousRows := len(v.rows)
			v.rows = e.transcriptRows(width)
			if v.row < 0 {
				entry := len(v.rows) - 1
				if e.TranscriptEntryRow != nil {
					if anchor := e.TranscriptEntryRow(width, visible); anchor >= 0 {
						entry = anchor
					}
				}
				v.row = min(max(0, entry), len(v.rows)-1)
				v.top = max(0, v.row-visible+1)
				v.followLatest = v.top+visible >= len(v.rows)
			} else if v.followLatest {
				v.row = len(v.rows) - 1
				v.top = max(0, v.row-visible+1)
			} else {
				v.row = min(v.row, len(v.rows)-1)
				v.top = min(v.top, max(0, len(v.rows)-visible))
			}
			v.row = min(v.row, len(v.rows)-1)
			v.move(keyIgnore, "", 1)
			if initial == keyPageUp || initial == keyPageDown || initial == keyCtrlUp || initial == keyCtrlDown {
				v.move(readerKey(initial), "", max(1, visible-1))
				v.followLatest = false
				v.autoReturn = true
			} else if initial == keyWheelUp {
				v.scrollViewport(-3, visible)
				v.followLatest = v.atLatest(visible)
				v.autoReturn = true
			}
			if !v.atLatest(visible) {
				v.autoReturn = true
			}
			initial = keyIgnore
			if previousRows > 0 && len(v.rows) > previousRows && !v.followLatest {
				v.newRowsBelow += len(v.rows) - previousRows
			}
		}
		clampTranscriptViewport(&v, visible)
		var frame strings.Builder
		frame.WriteString("\x1b[?25l")
		lines := make([]string, bodyRows)
		for i, row := range v.rows[v.top:min(v.top+visible, len(v.rows))] {
			absolute := v.top + i
			if e.mouseSelecting {
				row = highlightSelection(row, absolute, e.mouseStartRow, e.mouseStartCol, v.mouseRow, v.mouseColumn)
			} else if v.visual {
				row = highlightSelection(row, absolute, v.visualStart, v.visualColumn, v.row, v.column)
			}
			if absolute == v.row && !v.visual && !e.mouseSelecting && !v.viewportDetached && e.Color {
				row = highlightTranscriptRow(row, width)
			}
			lines[i] = row
		}
		if notice != "" && visible < bodyRows {
			line := truncatePlain(singleLine(notice), max(0, width-1))
			if e.Color {
				line = "\x1b[" + theme.Current().Info + "m" + line + "\x1b[0m"
			}
			lines[visible] = line
		}
		lines = append(lines, footer...)
		for i, line := range lines {
			if previousTop != topRows || len(previous) != len(lines) || previous[i] != line {
				fmt.Fprintf(&frame, "\x1b[%d;1H\x1b[2K%s", topRows+i+1, line)
			}
		}
		previous, previousTop = lines, topRows
		if !e.InAltScreen && e.top != nil {
			appendTopOverlay(&frame, e.top(w), w, height)
		}
		if v.row >= v.top && v.row < v.top+visible {
			fmt.Fprintf(&frame, "\x1b[%d;%dH\x1b[2 q\x1b[?25h", topRows+v.row-v.top+1, v.column+1)
		} else {
			frame.WriteString("\x1b[?25l")
		}
		if _, err = io.WriteString(e.out, frame.String()); err != nil {
			return err
		}
		// Refresh a resized viewport before interpreting mouse coordinates.
		// Waiting directly for a key can otherwise leave the old-sized frame
		// on screen until the first click, making that click target stale rows.
		if fd >= 0 {
			for e.input.r.Buffered() == 0 {
				select {
				case <-stop:
					e.resumeReader = &v
					return nil
				case paused := <-pause:
					if paused {
						return errBusyBrowserPaused
					}
				default:
				}
				ready, waitErr := waitTerminalInput(fd, 75*time.Millisecond)
				if waitErr != nil {
					return waitErr
				}
				newWidth, newHeight := terminalSize(fd)
				if newWidth != w || newHeight != height {
					previous = nil
					continue redraw
				}
				if ready {
					break
				}
				if stop != nil && time.Since(lastTranscriptRefresh) >= 120*time.Millisecond {
					lastTranscriptRefresh = time.Now()
					rows := e.transcriptRows(width)
					if !slices.Equal(rows, v.rows) {
						previousRows := len(v.rows)
						v.rows = rows
						if v.followLatest {
							v.row = len(v.rows) - 1
							v.top = max(0, v.row-visible+1)
							v.newRowsBelow = 0
						} else {
							v.row = min(v.row, len(v.rows)-1)
							v.top = min(v.top, max(0, len(v.rows)-visible))
							if len(v.rows) > previousRows {
								v.newRowsBelow += len(v.rows) - previousRows
							}
						}
						continue redraw
					}
				}
			}
		}
		k, text, readErr := e.input.nextRaw()
		if readErr != nil {
			return readErr
		}
		if k == keyFocusIn || k == keyFocusOut {
			if k == keyFocusIn {
				previous = nil
			}
			continue
		}
		if k == 0x1b {
			e.wheelScrollInterrupted(k)
		}
		if k != keyWheelUp && k != keyWheelDown && k != 0x1b {
			e.wheelSuppressedUntil = time.Time{}
		}
		if k == 3 {
			if interrupt != nil {
				interrupt()
			}
			continue
		}
		if k == keyText && (text == "f" || text == "F") {
			fullscreenReading = !fullscreenReading
			previous = nil
			continue
		}
		page := max(1, visible-1)
		if k == keyMousePress || k == keyMouseDrag || k == keyMouseRelease {
			col, row, ok := mousePosition(text)
			if !ok {
				continue
			}
			footerRows := len(footer)
			if e.InAltScreen {
				footerRows = e.anchor.lines
			}
			if k == keyMousePress && e.OnQueueClick != nil && e.OnQueueClick(row, col, w, height, footerRows) {
				previous = nil
				continue
			}
			if k == keyMousePress {
				e.mouseSelecting = row >= topRows && row < topRows+visible && v.top+row-topRows < len(v.rows)
				if e.mouseSelecting {
					v.row = v.top + row - topRows
					v.preferred = col
					v.move(keyIgnore, "", 1)
					v.viewportDetached = false
					v.followLatest = v.row == len(v.rows)-1 && v.top+visible >= len(v.rows)
					if v.followLatest {
						v.newRowsBelow = 0
					}
					e.mouseStartRow, e.mouseStartCol = v.row, v.column
					v.mouseRow, v.mouseColumn = v.row, v.column
				}
			} else if e.mouseSelecting {
				row = max(0, min(row-topRows, visible-1)) + v.top
				v.mouseRow, v.mouseColumn = min(row, len(v.rows)-1), col
				if k == keyMouseRelease {
					e.mouseSelecting = false
					if row != e.mouseStartRow || col != e.mouseStartCol {
						e.copySelection(selectedText(v.rows, e.mouseStartRow, e.mouseStartCol, v.mouseRow, col))
					} else if e.OnDocumentClick != nil && e.OnDocumentClick(row, width) {
						v.rows = e.transcriptRows(width)
						v.row = min(row, len(v.rows)-1)
						v.followLatest = false
						v.move(keyIgnore, "", 1)
					}
				}
			}
			continue
		}
		if k == keyWheelUp || k == keyWheelDown {
			if e.wheelScrollInterrupted(k) {
				continue
			}
			lines := -3
			if k == keyWheelDown {
				lines = 3
			} else {
				v.autoReturn = true
			}
			v.scrollViewport(lines, visible)
			v.followLatest = false
			if k == keyWheelDown && v.atLatest(visible) {
				v.followLatest = true
				return nil
			}
			continue
		}
		if k == keyText && v.policy.Bindings[text] == "export" && e.TranscriptExport != nil {
			path, exportErr := e.TranscriptExport()
			if exportErr != nil {
				return exportErr
			}
			exportNotice = "Exported session to " + cleanText(path)
			continue
		}
		if k == keyText && (text == "v" || text == "V") {
			if v.viewportDetached && !v.visual {
				v.row = min(max(v.row, v.top), min(len(v.rows)-1, v.top+visible-1))
				v.viewportDetached = false
			}
			if v.visual && (text == "v" && !v.visualLine || text == "V" && v.visualLine) {
				v.visual = false
				v.visualLine = false
				_, _ = io.WriteString(e.out, "\x1b[5 q")
				continue
			}
			v.visual = true
			v.visualLine = text == "V"
			v.visualStart = v.row
			v.visualColumn = v.column
			_, _ = io.WriteString(e.out, "\x1b[2 q")
			continue
		}
		if k == keyText && text == "y" && v.visual {
			selected := selectedText(v.rows, v.visualStart, v.visualColumn, v.row, v.column)
			if v.visualLine {
				start, end := min(v.visualStart, v.row), max(v.visualStart, v.row)
				var lines strings.Builder
				for i := start; i <= end && i < len(v.rows); i++ {
					lines.WriteString(ansi.Strip(v.rows[i]))
					lines.WriteByte('\n')
				}
				selected = lines.String()
			}
			e.copySelection(selected)
			v.visual = false
			v.visualLine = false
			_, _ = io.WriteString(e.out, "\x1b[5 q")
			continue
		}
		k = readerKey(k)
		// Keyboard navigation resumes from the visible portion of the document.
		if v.viewportDetached && (k == keyUp || k == keyDown || k == keyPageUp || k == keyPageDown || k == keyLeft || k == keyRight || k == keyHome || k == keyEnd || k == keyText && (v.policy.Bindings[text] == "up" || v.policy.Bindings[text] == "down" || v.policy.Bindings[text] == "page-up" || v.policy.Bindings[text] == "page-down" || v.policy.Bindings[text] == "top" || v.policy.Bindings[text] == "bottom" || v.policy.Bindings[text] == "left" || v.policy.Bindings[text] == "right" || v.policy.Bindings[text] == "home" || v.policy.Bindings[text] == "end")) {
			v.row = min(max(v.row, v.top), min(len(v.rows)-1, v.top+visible-1))
			v.viewportDetached = false
		}
		if !v.move(k, text, page) {
			_, _ = io.WriteString(e.out, "\x1b[5 q")
			// Persist the same viewport that would have been painted after this
			// key. In particular, Esc/a can arrive immediately after j/k, before
			// the next draw iteration has clamped the viewport around the cursor.
			clampTranscriptViewport(&v, visible)
			v.top = max(0, v.top)
			return nil
		}
		if isTranscriptNavigation(k, text, v.policy) {
			clampTranscriptViewport(&v, visible)
			v.followLatest = v.atLatest(visible) && v.row == len(v.rows)-1
			if !v.followLatest {
				v.autoReturn = true
			}
			if v.followLatest {
				v.newRowsBelow = 0
			}
			if !v.visual && isTranscriptDownNavigation(k, text, v.policy) && v.autoReturn && v.followLatest {
				return nil
			}
		}
	}
}

func clampTranscriptViewport(v *transcriptView, visible int) {
	v.top = max(0, min(v.top, len(v.rows)-visible))
	if !v.viewportDetached {
		v.top = max(v.row-visible+1, min(v.top, v.row))
	}
}

func (e *Editor) transcriptRows(width int) []string {
	transcript := e.Transcript(width)
	if e.TranscriptAppend != nil {
		appendix := strings.Trim(e.TranscriptAppend(width), "\n")
		if appendix != "" {
			transcript = strings.TrimRight(transcript, "\n") + "\n" + appendix
		}
	}
	return transcriptRows(transcript, width)
}

func isTranscriptNavigation(k key, text string, policy BrowserPolicy) bool {
	if k == keyUp || k == keyDown || k == keyPageUp || k == keyPageDown || k == keyLeft || k == keyRight || k == keyHome || k == keyEnd {
		return true
	}
	switch policy.Bindings[text] {
	case "up", "down", "page-up", "page-down", "top", "bottom", "left", "right", "home", "end":
		return k == keyText
	}
	return false
}

func isTranscriptDownNavigation(k key, text string, policy BrowserPolicy) bool {
	if k == keyDown || k == keyPageDown || k == keyWheelDown {
		return true
	}
	if k != keyText {
		return false
	}
	switch policy.Bindings[text] {
	case "down", "page-down", "bottom":
		return true
	}
	return false
}

// transcriptHighlightSeq is the reader's focus-row background sequence.
func transcriptHighlightSeq() string { return "\x1b[" + theme.Current().FocusBG + "m" }

func highlightTranscriptRow(row string, width int) string {
	highlight := transcriptHighlightSeq()
	row = strings.ReplaceAll(row, "\x1b[0m", "\x1b[0m"+highlight)
	padding := max(0, width-ansi.StringWidth(row))
	return highlight + row + strings.Repeat(" ", padding) + "\x1b[0m"
}

var transcriptStyle = regexp.MustCompile("\x1b\\[[0-9;]*m")

// Keep SGR colors across wraps and make every row safe to draw independently.
func transcriptRows(text string, width int) []string {
	var safe strings.Builder
	start := 0
	for _, loc := range transcriptStyle.FindAllStringIndex(text, -1) {
		safe.WriteString(cleanText(text[start:loc[0]]))
		safe.WriteString(text[loc[0]:loc[1]])
		start = loc[1]
	}
	safe.WriteString(cleanText(text[start:]))
	wrapped := ansi.Hardwrap(strings.ReplaceAll(strings.TrimRight(safe.String(), "\n"), "\t", "    "), width, true)
	rows := strings.Split(wrapped, "\n")
	var active strings.Builder
	for i, row := range rows {
		rows[i] = active.String() + row
		for _, style := range transcriptStyle.FindAllString(row, -1) {
			if style == "\x1b[0m" || style == "\x1b[m" {
				active.Reset()
			} else {
				active.WriteString(style)
			}
		}
		if active.Len() > 0 {
			rows[i] += "\x1b[0m"
		}
	}
	return rows
}

// TranscriptRows returns the terminal-wrapped rows a transcript occupies.
func TranscriptRows(text string, width int) []string { return transcriptRows(text, width) }
