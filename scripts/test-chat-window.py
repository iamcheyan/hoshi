#!/usr/bin/env python3
"""Real terminal regression: python3 scripts/test-chat-window.py [--binary dist/hoshi].

Requires stdlib Python, tmux and a prebuilt hoshi. Uses a private tmux server,
local SSE fixture and temporary HOME/XDG directories. Does not build or install.
"""

import argparse
import base64
import http.server
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import tempfile
import threading
import time
import unicodedata


PROMPT = "\u203a"
HINT = "Ask a question or describe a task"


class Fixture(http.server.ThreadingHTTPServer):
    daemon_threads = True

    def __init__(self):
        super().__init__(("127.0.0.1", 0), Handler)
        self.release = threading.Event()
        self.partial = threading.Event()
        self.queue_release = threading.Event()
        self.queue_started = threading.Event()
        self.queue_update = threading.Event()
        self.queue_updated = threading.Event()
        self.long_started = threading.Event()
        self.long_continue = threading.Event()
        self.long_updated = threading.Event()
        self.long_finish = threading.Event()
        self.requests = []
        self.errors = []


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_):
        pass

    def do_GET(self):
        body = json.dumps({"object": "list", "data": [
            {"id": "terminal-fixture", "object": "model"},
            {"id": "terminal-next", "object": "model"}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        try:
            request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            self.server.requests.append(request)
            turn = len(self.server.requests)
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Connection", "close")
            self.end_headers()
            self.close_connection = True

            def event(content=None, finish=None):
                chunk = {"id": "fixture", "object": "chat.completion.chunk",
                         "model": "terminal-fixture", "choices": [{"index": 0,
                         "delta": {} if content is None else {"content": content},
                         "finish_reason": finish}]}
                self.wfile.write(("data: " + json.dumps(chunk) + "\n\n").encode())
                self.wfile.flush()

            if "QUEUE-TRIGGER" in json.dumps(request.get("messages", [])) and not self.server.queue_started.is_set():
                event("QUEUE-STARTED")
                self.server.queue_started.set()
                deadline = time.monotonic() + 120
                while not self.server.queue_update.is_set() and not self.server.queue_release.is_set():
                    if time.monotonic() >= deadline:
                        raise TimeoutError("test never requested queue update or release")
                    self.server.queue_update.wait(0.05)
                if self.server.queue_update.is_set():
                    event("-DURING-MENU")
                    self.server.queue_updated.set()
                if not self.server.queue_release.wait(120):
                    raise TimeoutError("test never released queue response")
                event("-COMPLETE")
            elif turn == 1:
                prefix = ""
                if "draft first" in json.dumps(self.server.requests[-1]):
                    prefix = "\n\n".join("SCROLL-LINE-%02d" % i for i in range(55)) + "\n\n"
                event(prefix + "STREAM-FIRST\n\nSTREAM-SECOND\n\nSTREAM-UNFINISHED")
                self.server.partial.set()
                if not self.server.release.wait(25):
                    raise TimeoutError("test never released paused SSE response")
                event("-COMPLETE\n\nSTREAM-END")
            elif turn == 2:
                event("SECOND-ANSWER")
            elif turn == 3:
                event("\n\n".join("HISTORY-LINE-%03d" % i for i in range(50)))
                self.server.long_started.set()
                if not self.server.long_continue.wait(25): raise TimeoutError("long stream not continued")
                event("\n\n" + "\n\n".join("HISTORY-LINE-%03d" % i for i in range(50, 65)))
                self.server.long_updated.set()
                if not self.server.long_finish.wait(25): raise TimeoutError("long stream not completed")
                event("\n\n" + "\n\n".join("HISTORY-LINE-%03d" % i for i in range(65, 75)))
            elif turn == 6:
                event("STEERING-ANSWER")
            elif turn == 7:
                event("FOLLOW-UP-ANSWER")
            else:
                event("FRESH-ANSWER")
            event(finish="stop")
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()
        except (BrokenPipeError, ConnectionResetError):
            self.server.errors.append("client disconnected during fixture response")
        except Exception as exc:
            self.server.errors.append(repr(exc))


class Regression:
    def __init__(self, socket, timeout):
        self.socket = socket
        self.timeout = timeout
        self.failures = []
        self.passed = 0

    def tmux(self, *args, check=True):
        return subprocess.run(["tmux", "-S", self.socket, *args], check=check,
                              capture_output=True, text=True, timeout=10).stdout

    def screen(self, styled=False):
        args = ["capture-pane", "-p", "-t", "chat:0.0"]
        if styled:
            args.append("-e")
        return self.tmux(*args)

    def wait(self, predicate, timeout=None):
        deadline = time.monotonic() + (self.timeout if timeout is None else timeout)
        while time.monotonic() < deadline:
            screen = self.screen()
            if predicate(screen):
                return screen
            time.sleep(0.08)
        raise AssertionError("timed out waiting for terminal state")

    def check(self, name, predicate):
        try:
            result = predicate()
            if result is False:
                raise AssertionError("assertion returned false")
        except Exception as exc:
            self.failures.append(name)
            print("FAIL:", name, "-", exc, flush=True)
            try:
                print("--- pane ---\n" + self.screen() + "--- end ---", flush=True)
            except Exception:
                pass
        else:
            self.passed += 1
            print("PASS:", name, flush=True)

    def keys(self, *keys):
        self.tmux("send-keys", "-t", "chat:0.0", *keys)

    def inline_theme(self):
        self.tmux("set-option", "-w", "-t", "chat:0", "window-active-style", "fg=#151515,bg=#eeeeee")
        self.wait(lambda s: "New session[n]" in s)
        self.keys("n")
        self.keys("i")
        self.text("INLINE-DRAFT")
        self.wait(lambda s: "INLINE-DRAFT" in s)
        self.keys("C-u")
        self.submit("/theme")
        self.wait(lambda s: "Color theme" in s and "kanagawa" in s)
        self.keys("Escape")
        self.wait(lambda s: "Color theme" not in s)
        self.check("closing the inline theme picker leaves no black fill", lambda:
                   "48;2;0;0;0m" not in self.screen(styled=True))

    def delete_current(self, server):
        server.release.set()
        self.wait(lambda s: "New session" in s)
        self.keys("n")
        self.wait(lambda s: HINT in s)
        self.keys("i")
        self.submit("DELETE-OLD-PROMPT")
        self.wait(lambda s: "STREAM-END" in s and HINT in s)
        self.keys("i")
        self.submit("/delete")
        self.wait(lambda s: "Choose a session to delete" in s)
        self.keys("Enter")
        self.wait(lambda s: "Delete session" in s)
        self.keys("Down", "Enter")
        self.check("deleting current session clears transcript", lambda: self.wait(
            lambda s: "Deleted" in s and HINT in s and "DELETE-OLD-PROMPT" not in s
            and "STREAM-END" not in s))
        self.keys("i", "Up")
        time.sleep(0.3)
        self.check("deleting current session clears editor history", lambda:
                   "DELETE-OLD-PROMPT" not in self.screen())
        self.submit("DELETE-NEW-PROMPT")
        self.check("deleted session is absent from next request", lambda:
                   self.wait(lambda s: "SECOND-ANSWER" in s and HINT in s)
                   and "DELETE-NEW-PROMPT" in json.dumps(server.requests[-1].get("messages", []))
                   and "DELETE-OLD-PROMPT" not in json.dumps(server.requests[-1].get("messages", [])))

    def mouse_wheel(self, down=False):
        # SGR wheel reports are CSI < 64/65 ; x ; y M. Send through the real
        # pane PTY so the application's terminal input decoder handles it.
        code = 65 if down else 64
        data = b"\x1b[<" + str(code).encode() + b";1;1M"
        self.tmux("send-keys", "-H", "-t", "chat:0.0",
                  *("0x%02x" % b for b in data))
        time.sleep(0.15)

    def mouse_event(self, button, x, y, release=False):
        data = ("\x1b[<%d;%d;%d%s" % (button, x, y, "m" if release else "M")).encode()
        self.tmux("send-keys", "-H", "-t", "chat:0.0", *("0x%02x" % b for b in data))
        time.sleep(0.12)

    def text(self, text):
        self.tmux("send-keys", "-t", "chat:0.0", "-l", "--", text)

    def submit(self, text):
        self.text(text)
        self.keys("Enter")

    def idle(self, marker):
        return self.wait(lambda s: marker in s and HINT in s)

    def no_menu(self):
        return not any(label in self.screen() for label in (
            "Tool permissions", "Open settings menu", "Select or download a model",
            "Change thinking mode", "Export a session", "Set session display name",
            "Show session info and stats", "Start a new session"))

    def styled_cells(self):
        # tmux keeps SGR attributes across captured lines. -N keeps trailing
        # spaces so a black gap cannot escape a text-only assertion.
        raw = self.tmux("capture-pane", "-p", "-e", "-N", "-t", "chat:0.0")
        columns = int(self.tmux("display-message", "-p", "-t", "chat:0.0", "#{pane_width}"))
        bg, rows = None, []
        for line in raw.splitlines():
            cells, at = [], 0
            for match in re.finditer(r"\x1b\[([0-9;]*)m", line):
                for char in line[at:match.start()]:
                    width = 0 if unicodedata.combining(char) else (2 if unicodedata.east_asian_width(char) in "WF" else 1)
                    if width:
                        cells.append((char, bg))
                        cells.extend(("", bg) for _ in range(width-1))
                params = [int(n or 0) for n in match[1].split(";")]
                i = 0
                while i < len(params):
                    code = params[i]
                    if code in (0, 49): bg = None
                    elif 40 <= code <= 47 or 100 <= code <= 107: bg = (code,)
                    elif code in (38, 48) and i+1 < len(params):
                        count = 3 if params[i+1] == 2 else 1
                        color = tuple(params[i+1:i+count+2])
                        if code == 48: bg = color
                        i += count+1
                    i += 1
                at = match.end()
            for char in line[at:]:
                width = 0 if unicodedata.combining(char) else (2 if unicodedata.east_asian_width(char) in "WF" else 1)
                if width:
                    cells.append((char, bg))
                    cells.extend(("", bg) for _ in range(width-1))
            # tmux omits never-written default blanks, even with -N. They
            # represent the same cells as explicitly painted default spaces.
            cells.extend((" ", None) for _ in range(max(0, columns-len(cells))))
            rows.append(cells)
        return rows

    def in_reader(self):
        # The normal caret is in the composer; the reader uses a block
        # cursor in the body (or hides it while scrolling away from focus).
        y, visible = map(int, self.tmux(
            "display-message", "-p", "-t", "chat:0.0",
            "#{cursor_y} #{cursor_flag}").split())
        rows = self.screen().splitlines()
        composer = max((i for i, row in enumerate(rows) if row.startswith(PROMPT) or re.match(r"[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏] ", row)), default=len(rows)-2)
        return not visible or y < composer

    def document_caret(self):
        style = r"\x1b\[(?:[0-9]+;)*(?:7|47)(?:;[0-9]+)*m"
        return [(i, re.findall(style + r"([^\x1b]+)", line))
                for i, line in enumerate(self.screen(styled=True).splitlines())
                if re.search(style, line)]

    def reader_controls(self, server):
        normal = lambda _: self.in_reader()
        self.wait(lambda s: 'Recent sessions' in s)
        # Capture what the pane receives so a clear-and-repaint can't pass
        # merely because capture-pane happens after the final frame.
        raw_path = Path(self.socket).with_suffix(".frames")
        self.tmux("pipe-pane", "-t", "chat:0.0", "cat > " + shlex.quote(str(raw_path)))
        self.keys("Space")
        self.wait(lambda s: "SPC" in s and "Recent sessions" in s)
        before = raw_path.stat().st_size
        self.keys("Down")
        self.wait(lambda s: "›" in s)
        time.sleep(0.1)
        delta = raw_path.read_bytes()[before:]
        self.check("welcome menu selection neither clears nor redraws the dashboard", lambda:
                   bool(delta) and b"\x1b[2J" not in delta and b"Recent sessions" not in delta)
        self.keys("Escape")
        self.wait(lambda s: "SPC" not in s and "Recent sessions" in s)
        self.keys('Enter')
        self.check('chat starts in NORMAL', lambda:
                   self.wait(lambda s: normal(s) and HINT in s))
        self.keys("Space")
        self.wait(lambda s: "SPC" in s)
        self.keys("v")
        self.wait(lambda s: "SPC v" in s)
        self.keys("Down", "Escape")
        self.wait(lambda s: "SPC" in s and "SPC v" not in s)
        self.keys("Escape")
        self.check("chat menu group changes and dismissal restore the body", lambda:
                   self.wait(lambda s: "SPC" not in s and HINT in s))
        self.keys('i')
        self.wait(lambda s: not normal(s))
        self.text('draft first')
        self.keys('M-Enter')
        self.text('draft last')
        draft_intact = lambda s: 'draft first' in s and 'draft last' in s
        self.wait(draft_intact)
        self.keys('Escape')
        self.check('Esc enters NORMAL without changing the draft', lambda:
                   self.wait(lambda s: normal(s) and draft_intact(s)))
        for width, height in ((72, 24), (100, 36)):
            self.tmux('resize-window', '-t', 'chat:0', '-x', str(width), '-y', str(height))
            self.check('resizing to %dx%d preserves NORMAL and draft' % (width, height), lambda:
                       self.wait(lambda s: len(s.splitlines()) == height and normal(s) and draft_intact(s)))
        self.mouse_wheel(down=True)
        self.check('scrolling to the bottom keeps NORMAL', lambda:
                   self.wait(lambda s: normal(s) and draft_intact(s)))
        self.keys('Enter')
        self.check('Enter returns to the unchanged draft', lambda:
                   self.wait(lambda s: not normal(s) and draft_intact(s)))
        self.keys('Enter')
        self.check('generation starts in NORMAL', lambda:
                   self.wait(lambda s: normal(s) and 'SCROLL-LINE-54' in s))
        top_before = next(line for line in self.screen().splitlines() if "SCROLL-LINE-" in line)
        before = raw_path.stat().st_size
        self.mouse_wheel()
        self.check("scrolling a long live reply moves the viewport without clearing it", lambda:
                   self.wait(lambda s: next((line for line in s.splitlines() if "SCROLL-LINE-" in line), "") != top_before)
                   and b"\x1b[2J" not in raw_path.read_bytes()[before:])
        self.mouse_wheel(down=True)
        self.wait(lambda s: "SCROLL-LINE-54" in s)
        self.tmux("pipe-pane", "-t", "chat:0.0")
        self.keys('G', 'k', 'k')
        cursor = lambda: self.tmux('display-message', '-p', '-t', 'chat:0.0', '#{cursor_flag}').strip()
        self.check('generation hides the hardware cursor in NORMAL', lambda: cursor() == '0')

        def document_caret():
            caret_style = r"\x1b\[(?:[0-9]+;)*(?:7|47)(?:;[0-9]+)*m"
            return [(re.sub(r"\x1b\[[0-9;]*m", "", line).strip(),
                     re.findall(caret_style + r"([^\x1b]+)", line))
                    for line in self.screen(styled=True).splitlines()
                    if re.search(caret_style, line)]

        self.wait(lambda _: bool(document_caret()))
        saved_caret = document_caret()
        self.keys('i')
        self.text('busy draft')
        self.wait(lambda s: 'busy draft' in s and not normal(s))
        self.check('typing shows only the input cursor', lambda:
                   self.wait(lambda _: cursor() == '1' and not document_caret()))
        self.keys('Escape')
        self.check('busy Esc preserves the draft in NORMAL', lambda:
                   self.wait(lambda s: normal(s) and 'busy draft' in s))
        self.check('returning to NORMAL restores the saved document position', lambda:
                   self.wait(lambda _: document_caret() == saved_caret))
        self.keys('Enter')
        self.check('busy Enter restores the draft without submitting', lambda:
                   self.wait(lambda s: not normal(s) and 'busy draft' in s))
        self.keys('C-c')
        server.release.set()

    def completion_overlay(self, server):
        self.wait(lambda s: "New session" in s)
        self.keys("n")
        self.wait(lambda s: HINT in s)
        self.keys("i")
        self.wait(lambda _: not self.in_reader())
        for theme in ("blue", "default"):
            self.submit("/theme " + theme)
            self.wait(lambda s: HINT in s)
            # Fill the viewport: both popup edges cut Chinese double-width
            # glyphs on multiple rows, unlike an empty startup screen.
            self.submit("/name " + "现在状态栏的百分比和 Pi agent 完全一致：縮小と閉じる " * 90)
            self.wait(lambda s: HINT in s)
            time.sleep(.25)
            before = self.styled_cells()
            def background_ok():
                allowed = {(2,0,0,135), (2,0,135,135), (2,255,255,255)}
                return all(bg in allowed for row in self.styled_cells()[1:-2] for _,bg in row)
            def restored():
                after = self.styled_cells()
                if after[1:-2] != before[1:-2]:
                    diffs = [(y,x,a,b) for y,(old,new) in enumerate(zip(before[1:-2],after[1:-2]),1)
                             for x,(a,b) in enumerate(zip(old,new)) if a != b]
                    raise AssertionError("changed cells: " + repr(diffs[:5]) + "; row widths: " + repr([(len(a),len(b)) for a,b in zip(before[1:-2],after[1:-2]) if len(a)!=len(b)]))
                return True
            # Exercise the leader overlay separately from INSERT slash suggestions.
            self.keys("Escape", "Space")
            self.wait(lambda s: "Commands" in s and "╭" in s)
            if theme == "blue":
                self.check("blue leader popup has no black cells at wide glyph edges", background_ok)
            self.keys("Escape", "i")
            self.wait(lambda s: "╭" not in s)
            self.check(theme + " popup close restores every body cell and color", restored)
            self.submit("/clear")
            self.wait(lambda s: HINT in s)

    def busy_model_command(self, server):
        self.wait(lambda s: "New session" in s)
        self.keys("n")
        self.wait(lambda s: HINT in s)
        self.keys("i")
        self.submit("QUEUE-TRIGGER")
        try:
            self.check("response is streaming", lambda: server.queue_started.wait(self.timeout))
            self.keys("i")
            self.submit("QUEUE-ONE")
            self.check("busy prompt queued", lambda: self.wait(lambda s: "Steering: QUEUE-ONE" in s))
            self.keys("i")
            self.submit("/queue later 1")
            self.check("later takes effect before response completes", lambda:
                       self.wait(lambda s: "Follow-up: QUEUE-ONE" in s) and not server.queue_release.is_set())
            self.submit("/queue steer 1")
            self.check("steer takes effect before response completes", lambda:
                       self.wait(lambda s: "Steering: QUEUE-ONE" in s) and not server.queue_release.is_set())
            self.submit("/queue drop 1")
            self.check("drop takes effect before response completes", lambda:
                       self.wait(lambda s: "Dropped queued message." in s) and not server.queue_release.is_set())
            self.submit("QUEUE-TWO")
            self.check("second busy prompt queued", lambda: self.wait(lambda s: "Steering: QUEUE-TWO" in s))
            self.keys("i")
            self.submit("/queue clear")
            self.check("clear takes effect before response completes", lambda:
                       self.wait(lambda s: "Cleared queued messages." in s) and not server.queue_release.is_set())
            self.keys("Escape")
            self.keys("Space")
            self.check("SPC opens the busy command menu", lambda:
                       self.wait(lambda s: "Commands during generation" in s))
            self.keys("i")
            self.check("SPC i executes session info during generation", lambda:
                       self.wait(lambda s: "Session Info" in s))
            self.keys("i")
            self.text("/model terminal-next")
            self.check("SPC inserts a space while generating", lambda:
                       self.wait(lambda s: "/model terminal-next" in s))
            self.keys("Enter")
            self.check("model selection is deferred during generation", lambda:
                       self.wait(lambda s: "Queued command: /model" in s)
                       and "terminal-fixture" in self.screen().splitlines()[-1]
                       and len(server.requests) == 1
                       and server.requests[0]["model"] == "terminal-fixture")
            self.submit("/model")
            self.check("interactive model menu opens before stream completion", lambda:
                       self.wait(lambda s: "→ terminal-fixture" in s and "terminal-next" in s
                                 and "Use model ID or alias from search" in s)
                       and not server.queue_release.is_set() and len(server.requests) == 1)
            server.queue_update.set()
            self.check("stream sends an update while menu is open", lambda: server.queue_updated.wait(self.timeout))
            self.keys("Down", "Enter")
            self.check("interactive choice is deferred", lambda:
                       self.wait(lambda s: "Model change queued" in s)
                       and "terminal-fixture" in self.screen().splitlines()[-1])
        finally:
            server.queue_release.set()
        self.check("stream update survives the selector", lambda:
                   self.wait(lambda s: "QUEUE-STARTED-DURING-MENU-COMPLETE" in s))
        self.check("deferred model is applied after completion", lambda:
                   self.wait(lambda s: "Use model ID or alias from search" not in s
                             and "terminal-next" in s.splitlines()[-1] and HINT in s))
        self.keys("i")
        self.submit("next prompt")
        self.check("next prompt uses selected model", lambda:
                   self.wait(lambda s: len(server.requests) >= 2)
                   and server.requests[1]["model"] == "terminal-next")

    def run(self, server):
        self.tmux("set-option", "-w", "-t", "chat:0", "window-active-style", "fg=#151515,bg=#eeeeee")
        self.wait(lambda s: "New session" in s)
        self.keys("n")
        self.wait(lambda s: HINT in s)
        self.check("startup placeholder and prompt", lambda: PROMPT in self.screen())
        self.check("startup placeholder is gray", lambda: bool(re.search(
            r"\x1b\[(?:90|38;5;8)m[^\x1b]*" + HINT, self.screen(True))))
        self.check("alternate screen entered", lambda:
                   self.tmux("display-message", "-p", "-t", "chat:0.0",
                             "#{alternate_on}").strip() == "1")

        self.check("startup is NORMAL", lambda: self.in_reader())
        self.keys("i")
        self.wait(lambda s: not self.in_reader())
        self.text("/re")
        # Composer controls follow the draft on the same row. Match that row
        # without accepting completion labels or consuming adjacent newlines.
        slash_draft = lambda s: re.search(
            r"^" + PROMPT + r"[ \t]*/re[ \t]*(?:\[(?:Expand|Restore)\])?[ \t]*$", s, re.M)
        slash_suggestions = lambda s: all(re.search(
            r"^[ \t]*[→ ]?[ \t]*/" + command + r"\b", s, re.M)
            for command in ("resume", "rename", "reload"))
        self.check("INSERT slash suggestions appear immediately", lambda:
                   self.wait(lambda s: slash_draft(s) and slash_suggestions(s)
                             and not self.in_reader() and "╭" not in s and self.no_menu()))
        self.check("full-screen draft is white on a light terminal", lambda:
                   "\x1b[38;2;255;255;255m/re" in self.screen(styled=True))
        self.keys("Escape")
        self.check("Escape dismisses suggestions and preserves INSERT draft", lambda:
                   self.wait(lambda s: slash_draft(s) and not slash_suggestions(s)
                             and not self.in_reader()))
        self.keys("Escape")
        self.check("Escape preserves slash draft in NORMAL", lambda:
                   self.wait(lambda s: self.in_reader() and slash_draft(s)))
        self.keys("Space")
        self.check("NORMAL Space opens command menu", lambda:
                   self.wait(lambda s: "SPC" in s and "Open settings menu" in s))
        self.keys("Escape")
        self.check("closing command menu preserves draft", lambda:
                   self.wait(lambda s: self.in_reader() and "SPC" not in s
                             and slash_draft(s)))
        self.keys("i", "C-u")
        self.submit("/settings")
        self.check("settings opens a single bordered second-level page", lambda: self.wait(
            lambda s: "│ Settings" in s and s.count("╭") == 1 and s.count("╰") == 1))
        self.keys("Escape")
        self.check("settings returns to command menu", lambda: self.wait(
            lambda s: HINT in s and "SPC · Commands" in s))
        self.keys("Escape")
        self.check("command menu closes after settings", lambda: self.wait(
            lambda s: HINT in s and "SPC · Commands" not in s and self.in_reader()))
        self.keys("i")
        self.wait(lambda s: not self.in_reader())
        self.submit("USER-TURN-ONE")
        try:
            self.check("fixture received streaming request", lambda:
                       server.partial.wait(self.timeout) and server.requests[0].get("stream") is True)
            self.check("unfinished multiline response visible before completion", lambda:
                       self.wait(lambda s: all(t in s for t in (
                           "STREAM-FIRST", "STREAM-SECOND", "STREAM-UNFINISHED"))
                           and "STREAM-END" not in s))
            self.tmux("resize-window", "-t", "chat:0", "-x", "72", "-y", "24")
        finally:
            server.release.set()
        self.check("completed response returns to input", lambda: self.idle("STREAM-END"))
        self.check("streaming resize preserves prompt and reply", lambda:
                   "STREAM-FIRST" in self.screen() and HINT in self.screen())
        self.check("completed response is not duplicated", lambda: all(
            self.screen().count(t) == 1 for t in (
                "STREAM-FIRST", "STREAM-SECOND", "STREAM-UNFINISHED-COMPLETE", "STREAM-END")))
        self.keys("i")
        self.submit("USER-TURN-TWO")
        self.check("second turn completes", lambda: self.idle("SECOND-ANSWER"))
        self.check("both user echoes occur once", lambda: all(
            sum(line.strip() == PROMPT + " " + t for line in self.screen().splitlines()) == 1
            for t in ("USER-TURN-ONE", "USER-TURN-TWO")))
        self.check("second turn keeps conversation context", lambda:
                   len(server.requests) == 2 and all(t in json.dumps(
                       server.requests[1].get("messages", [])) for t in (
                           "USER-TURN-ONE", "STREAM-END", "USER-TURN-TWO")))

        # Give the editor one idle redraw after the previous request's final
        # status frame before the next fixture turn is entered.
        time.sleep(0.35)
        self.keys("i")
        self.submit("USER-TURN-LONG")
        try:
            self.check("long stream begins before completion", lambda: server.long_started.wait(self.timeout) and self.wait(lambda s: "HISTORY-LINE-049" in s))
            for _ in range(4): self.mouse_wheel()
            self.check("wheel scrolls while model is generating", lambda: self.wait(lambda s: "HISTORY-LINE-049" not in s and "HISTORY-LINE-" in s))
            generating_frame = self.screen(styled=True)
            self.mouse_event(0, 3, 2)
            self.mouse_event(32, 14, 2)
            self.check("mouse drag selects transcript while model is generating", lambda:
                       self.wait(lambda _s: self.screen(styled=True) != generating_frame))
            self.mouse_event(0, 14, 2, release=True)
            stream_anchor = next((line.strip() for line in self.screen().splitlines() if "HISTORY-LINE-" in line), "")
            server.long_continue.set()
            self.check("generation continues without moving scrolled viewport", lambda: server.long_updated.wait(self.timeout) and (time.sleep(0.5) or True) and self.wait(lambda s: stream_anchor and stream_anchor in s))
        finally:
            server.long_continue.set()
            server.long_finish.set()
        self.check("completion keeps scrolled viewport", lambda: self.wait(lambda s: stream_anchor and stream_anchor in s and HINT in s))
        for _ in range(12): self.keys("NPage")
        self.check("long response completes", lambda: self.idle("HISTORY-LINE-074"))
        time.sleep(0.2)
        self.keys("i")
        self.text("DRAFT-SURVIVES")
        self.wait(lambda s: "DRAFT-SURVIVES" in s)
        bottom = self.screen()
        self.keys("PPage")
        self.check("PgUp scrolls body and retains draft", lambda: self.wait(
            lambda s: "DRAFT-SURVIVES" in s and "HISTORY-LINE-074" not in s
            and "HISTORY-LINE-" in s and s != bottom))
        visible_before = next((line.strip() for line in self.screen().splitlines() if "HISTORY-LINE-" in line), "")
        self.keys("Escape")
        self.check("reader inherits current visible transcript position", lambda:
                   visible_before and visible_before in self.screen())
        self.keys("a")
        self.check("return to insert mode keeps same viewport position", lambda:
                   self.wait(lambda s: "DRAFT-SURVIVES" in s and visible_before in s))
        for _ in range(8):
            self.keys("NPage")
        self.check("PgDn restores bottom and retains draft", lambda: self.wait(
            lambda s: "HISTORY-LINE-074" in s and "DRAFT-SURVIVES" in s))
        normal_before = self.screen(styled=True)
        self.mouse_event(0, 3, 2)
        self.mouse_event(32, 8, 2)
        self.check("normal mouse drag highlights selected text", lambda: self.wait(
            lambda _s: self.screen(styled=True) != normal_before))
        self.mouse_event(0, 8, 2, release=True)
        self.check("normal mouse release clears selection and preserves draft", lambda: self.wait(
            lambda s: "DRAFT-SURVIVES" in s and "HISTORY-LINE-074" in s))
        self.mouse_wheel()
        self.check("mouse wheel scrolls transcript up", lambda: self.wait(
            lambda s: "HISTORY-LINE-074" not in s and "DRAFT-SURVIVES" in s))
        self.mouse_wheel(down=True)
        self.check("mouse wheel scrolls transcript back down", lambda: self.wait(
            lambda s: "HISTORY-LINE-074" in s and "DRAFT-SURVIVES" in s))
        self.keys("Escape")
        self.wait(lambda s: self.in_reader())
        self.mouse_wheel()
        wheel_anchor = next((line.strip() for line in self.screen().splitlines() if "HISTORY-LINE-" in line), "")
        self.keys("Escape")
        self.check("reader wheel viewport survives returning to input", lambda: self.wait(
            lambda s: wheel_anchor and wheel_anchor in s and "DRAFT-SURVIVES" in s))
        self.mouse_wheel(down=True)
        self.check("normal wheel continues from reader position", lambda: self.wait(
            lambda s: "HISTORY-LINE-074" in s and "DRAFT-SURVIVES" in s))

        for width, height in ((64, 22), (112, 38)):
            self.tmux("resize-window", "-t", "chat:0", "-x", str(width), "-y", str(height))
            # tmux reports the new pane size before the application handles SIGWINCH.
            # Wait for the right-aligned footer to be painted at the new width too.
            self.check("resize %dx%d retains body and draft" % (width, height), lambda:
                       self.wait(lambda s: "HISTORY-LINE-074" in s
                                 and "DRAFT-SURVIVES" in s and len(s.splitlines()) >= height
                                 and len(s.splitlines()[-1].rstrip()) >= width - 2))
        reader_return_anchor = next((line.strip() for line in self.screen().splitlines() if "HISTORY-LINE-" in line), "")
        self.keys("Escape")
        self.check("reader opens without leaving alternate screen", lambda:
                   self.wait(lambda s: self.in_reader()) and self.tmux("display-message", "-p", "-t", "chat:0.0", "#{alternate_on}").strip() == "1")
        self.check("reader leaves draft visible without a help prompt", lambda: self.wait(
                   lambda s: self.in_reader() and "DRAFT-SURVIVES" in s and "Reading session" not in s))
        self.keys("j")
        self.wait(lambda _: bool(self.document_caret()))
        # Click an actual transcript glyph, not an intervening blank line.
        rows = self.screen().splitlines()
        click_row = next(i for i, line in enumerate(rows) if "HISTORY-LINE-" in line)
        click_col = rows[click_row].index("HISTORY-LINE-") + 1
        self.mouse_event(0, click_col + 1, click_row + 1)
        self.mouse_event(0, click_col + 1, click_row + 1, release=True)
        self.check("reader mouse click positions visible cursor", lambda: self.wait(
            lambda _s: self.document_caret() == [(click_row, ["I"])]))
        reader_start = self.screen(styled=True)
        self.mouse_wheel()
        self.check("mouse wheel moves within reader", lambda: self.wait(
                   lambda _s: self.screen(styled=True) != reader_start))
        reader_scrolled = self.screen(styled=True)
        self.mouse_wheel(down=True)
        self.check("mouse wheel down moves reader back", lambda: self.wait(
                   lambda _s: self.screen(styled=True) != reader_scrolled))
        # Inspect selected cells and the actual OSC 52 clipboard payload. A
        # surviving document caret alone does not prove selection retention.
        clipboard_path = Path(self.socket).with_suffix(".clipboard")
        self.tmux("pipe-pane", "-t", "chat:0.0", "cat > " + shlex.quote(str(clipboard_path)))

        def selected_cells():
            return [(y, x, char) for y, row in enumerate(self.styled_cells()[:-2])
                    for x, (char, bg) in enumerate(row)
                    if bg == (47,) and char.strip()]

        def clipboard_since(offset):
            payloads = re.findall(rb"\x1b\]52;c;([^\x07]*)\x07", clipboard_path.read_bytes()[offset:])
            return [base64.b64decode(payload).decode() for payload in payloads]

        self.keys("v", "j")
        self.check("Vim visual selection highlights session lines", lambda: self.wait(
            lambda s: len(selected_cells()) > 1))
        visual_cells = selected_cells()
        clipboard_offset = clipboard_path.stat().st_size
        self.keys("y")
        self.check("y copies selected session text and retains visual selection", lambda:
                   self.wait(lambda s: self.in_reader() and selected_cells() == visual_cells
                             and len(visual_cells) > 1 and bool(clipboard_since(clipboard_offset))))
        self.keys("V", "j")
        self.check("V selects whole lines with block cursor", lambda:
                   self.wait(lambda s: bool(self.document_caret()) and len(selected_cells()) > 1))
        linewise_cells = selected_cells()
        clipboard_offset = clipboard_path.stat().st_size
        self.keys("y")
        self.check("V y copies whole lines and retains linewise selection", lambda:
                   self.wait(lambda s: self.in_reader() and selected_cells() == linewise_cells
                             and any(text.endswith("\n") for text in clipboard_since(clipboard_offset))))
        self.tmux("pipe-pane", "-t", "chat:0.0")
        self.keys("j")
        time.sleep(0.15)
        moved_reader = self.document_caret()
        self.keys("k")
        self.check("j/k navigate transcript in browser mode", lambda: self.wait(
            lambda _s: bool(self.document_caret()) and self.document_caret() != moved_reader))
        self.keys("k", "a")
        self.check("reader returns with draft intact", lambda:
                   self.wait(lambda s: "DRAFT-SURVIVES" in s and reader_return_anchor in s))
        self.keys("C-u")
        self.submit("/theme blue")
        self.check("blue theme refresh keeps transcript", lambda:
                   self.wait(lambda s: HINT in s and reader_return_anchor in s))
        self.check("blue theme paints background", lambda:
                   bool(re.search(r"\x1b\[[0-9;]*48;(?:2;0;0;135|5;18)(?:;|m)",
                                  self.screen(True))))
        self.keys("i")
        self.submit("/theme default")
        self.check("default theme refresh keeps transcript", lambda:
                   self.wait(lambda s: HINT in s and reader_return_anchor in s))
        self.check("default theme clears blue background", lambda:
                   not re.search(r"48;(?:2;0;0;135|5;18)(?:;|m)", self.screen(True)))

        self.keys("i")
        self.submit("/new")
        self.check("new clears all old chat", lambda: self.wait(lambda s:
                   HINT in s and not any(t in s for t in (
                       "USER-TURN-", "STREAM-", "SECOND-ANSWER", "HISTORY-LINE-"))))
        self.keys("i")
        self.submit("USER-FRESH")
        self.check("new session accepts conversation", lambda: self.idle("FRESH-ANSWER"))
        self.check("new resets request context", lambda: len(server.requests) == 4
                   and "USER-FRESH" in json.dumps(server.requests[-1].get("messages", []))
                   and "USER-TURN-" not in json.dumps(server.requests[-1].get("messages", [])))
        self.keys("i")
        self.submit("QUEUE-TRIGGER")
        try:
            self.check("busy editor starts with a running response", lambda: server.queue_started.wait(self.timeout))
            self.keys("i")
            self.text("QUEUED-FOLLOW-UP")
            self.keys("M-Enter")
            self.check("Alt+Enter queues a follow-up", lambda: self.wait(lambda s: "Follow-up: QUEUED-FOLLOW-UP" in s))
            self.keys("i")
            self.submit("QUEUED-STEERING")
            self.check("Enter queues steering", lambda: self.wait(lambda s: "Steering: QUEUED-STEERING" in s))
        finally:
            server.queue_release.set()
        self.check("steering and follow-up run in Pi queue order", lambda: self.idle("FOLLOW-UP-ANSWER")
                   and len(server.requests) == 7
                   and server.requests[5]["messages"][-1]["content"] == "QUEUED-STEERING"
                   and server.requests[6]["messages"][-1]["content"] == "QUEUED-FOLLOW-UP")
        self.keys("i", "C-d")
        self.check("Ctrl-D exits normally and restores terminal modes", lambda:
                   self.wait(lambda s: "HOSHI-EXIT=0 MODES=restored" in s))
        self.check("primary screen restored", lambda:
                   "PRIMARY-SCREEN-SENTINEL" in self.screen()
                   and "FRESH-ANSWER" not in self.screen()
                   and self.tmux("display-message", "-p", "-t", "chat:0.0",
                                 "#{alternate_on} #{cursor_flag}").strip() == "0 1")
        self.check("fixture has no server errors", lambda: not server.errors)


def main():
    root = Path(__file__).resolve().parents[1]
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=root / "dist/hoshi")
    parser.add_argument("--timeout", type=float, default=8)
    parser.add_argument("--completion-overlay-only", action="store_true")
    parser.add_argument('--reader-controls-only', action='store_true')
    parser.add_argument('--busy-model-only', action='store_true')
    parser.add_argument('--delete-current-only', action='store_true')
    parser.add_argument('--inline-theme-only', action='store_true')
    args = parser.parse_args()
    binary = args.binary.resolve()
    if not binary.is_file() or not os.access(binary, os.X_OK):
        parser.error("build the executable first: go build -o dist/hoshi ./cmd/hoshi")
    if not shutil.which("tmux"):
        parser.error("tmux is required")
    server = Fixture()
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        with tempfile.TemporaryDirectory(prefix="hoshi-terminal-") as tmp:
            test = Regression(str(Path(tmp) / "tmux.sock"), args.timeout)
            try:
                env = {k: v for k, v in os.environ.items() if k in (
                    "PATH", "LANG", "LC_ALL", "LC_CTYPE", "TZ")}
                env.update({"HOME": tmp, "XDG_CONFIG_HOME": tmp + "/config",
                            "XDG_STATE_HOME": tmp + "/state", "XDG_DATA_HOME": tmp + "/data",
                            "XDG_CACHE_HOME": tmp + "/cache", "TERM": "xterm-256color",
                            "COLORTERM": "truecolor"})
                command = [str(binary), "--no-tabs", "--provider", "openai", "--model", "terminal-fixture",
                           "--endpoint", "http://127.0.0.1:%d/v1/chat/completions" % server.server_port,
                           "--no-tools", "--lang", "en", "--theme", "default", "--thinking", "off"]
                if args.inline_theme_only:
                    command.append("--no-fullscreen")
                launch = shlex.join(["env", "-i", *[k + "=" + v for k, v in env.items()], *command])
                shell = ("printf 'PRIMARY-SCREEN-SENTINEL\\n'; before=$(stty -g); " + launch
                         + "; result=$?; after=$(stty -g); modes=CHANGED; "
                         "[ \"$before\" = \"$after\" ] && modes=restored; "
                         "printf '\\nHOSHI-EXIT=%s MODES=%s\\n' \"$result\" \"$modes\"; sleep 60")
                test.tmux("-f", "/dev/null", "new-session", "-d", "-s", "chat", "-x", "100",
                          "-y", "30" if args.inline_theme_only else "36", "-c", tmp,
                          shlex.join(["/bin/sh", "-c", shell]))
                print("Binary:", binary, "mtime:", time.ctime(binary.stat().st_mtime), flush=True)
                if args.inline_theme_only:
                    test.inline_theme()
                elif args.delete_current_only:
                    test.delete_current(server)
                elif args.busy_model_only:
                    test.busy_model_command(server)
                elif args.reader_controls_only:
                    test.reader_controls(server)
                elif args.completion_overlay_only:
                    test.completion_overlay(server)
                else:
                    test.run(server)
            except Exception as exc:
                test.failures.append("test infrastructure")
                print("FAIL: test infrastructure -", repr(exc), flush=True)
                try:
                    print(test.screen(), flush=True)
                except Exception:
                    pass
            finally:
                server.release.set()
                server.long_continue.set()
                server.long_finish.set()
                test.tmux("kill-server", check=False)
            print("\n%d passed; %d failed" % (test.passed, len(test.failures)), flush=True)
            return bool(test.failures)
    finally:
        server.release.set()
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)


if __name__ == "__main__":
    raise SystemExit(main())
