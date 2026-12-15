#!/usr/bin/env python3
"""End-to-end tab regression using a private tmux PTY and local OpenAI fixture.

Usage: python3 scripts/test-tabs.py [--binary dist/hoshi] [--timeout 12]
Build the executable first with ``go build -o dist/hoshi ./cmd/hoshi``.
"""

import argparse
import http.server
import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import tempfile
import threading
import time


class Fixture(http.server.ThreadingHTTPServer):
    daemon_threads = True

    def __init__(self):
        super().__init__(("127.0.0.1", 0), Handler)
        self.lock = threading.Lock()
        self.prompts = []
        self.handoffs = []
        self.handoff_started = threading.Event()
        self.alpha_started = threading.Event()
        self.release = threading.Event()


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_):
        pass

    def do_GET(self):
        body = json.dumps({"object": "list", "data": [{"id": "tabs-fixture"}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        try:
            request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            messages = request["messages"]
            prompt = messages[-1]["content"]
            with self.server.lock:
                self.server.prompts.append(prompt)
                index = len(self.server.prompts)
                if prompt.startswith("Create a factual handoff"):
                    self.server.handoffs.append(prompt)
                    self.server.handoff_started.set()
                    if "RETRY-SOURCE" in prompt and len(self.server.handoffs) == 1:
                        self.send_error(400, "HANDOFF-REFUSED")
                        return
            if index == 2 and prompt.startswith("Create a factual handoff") and "BLOCK-INIT" in prompt:
                self.server.release.wait()  # Keep initialization pending until stop or exit.
            if prompt == "explore-task" and "GENERATED-CHECKPOINT-ONLY" in json.dumps(messages[:-1]):
                answer = "EXPLORE-ANSWER"
            elif prompt.startswith("Create a factual handoff") and "HANDOFF-MARKER" in prompt:
                answer = "GENERATED-CHECKPOINT-ONLY"
            elif prompt.startswith("Create a factual handoff") and "HISTORY-SOURCE" in prompt:
                answer = "HISTORY-CHECKPOINT"
            elif prompt == "parallel-alpha":
                self.server.alpha_started.set()
                self.server.release.wait()  # Released by beta or test cleanup.
                answer = "PARALLEL-ALPHA-ANSWER"
            elif prompt == "parallel-beta":
                self.server.release.set()
                answer = "PARALLEL-BETA-ANSWER"
            elif prompt == "fork check" and "GENERATED-CHECKPOINT-ONLY" in json.dumps(messages[:-1]):
                answer = "FORK-HANDOFF-USED"
            elif prompt == "history check" and "HISTORY-CHECKPOINT" in json.dumps(messages[:-1]):
                answer = "HISTORY-HANDOFF-USED"
            else:
                answer = "FIXTURE-ANSWER-%d" % index
            payload = {"id": "fixture-%d" % index, "object": "chat.completion",
                       "model": "tabs-fixture", "choices": [{"index": 0,
                       "message": {"role": "assistant", "content": answer},
                       "finish_reason": "stop"}]}
            body = json.dumps(payload).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        except (BrokenPipeError, ConnectionResetError):
            pass


class Test:
    def __init__(self, socket, timeout):
        self.socket = socket
        self.timeout = timeout
        self.passed = 0
        self.failed = []

    def tmux(self, *args, check=True):
        return subprocess.run(["tmux", "-S", self.socket, *args], check=check,
                              capture_output=True, text=True, timeout=10).stdout

    def screen(self):
        return self.tmux("capture-pane", "-p", "-t", "tabs:0.0")

    def wait(self, predicate, timeout=None):
        end = time.monotonic() + (self.timeout if timeout is None else timeout)
        while time.monotonic() < end:
            value = self.screen()
            if predicate(value):
                return value
            time.sleep(0.08)
        raise AssertionError("timed out waiting for terminal state (predicate line %s)\n%s" % (getattr(getattr(predicate, "__code__", None), "co_firstlineno", "?"), self.screen().rstrip()))

    def ready(self, *markers, tab="", absent=()):
        def matches(screen):
            bar, _, body = screen.partition("\n")
            return (tab in bar and "Ask a question or describe a task" in body
                    and all(m in body for m in markers)
                    and not any(m in screen for m in (*absent, "Welcome", "Recent sessions", "HOSHI-EXIT")))
        return self.wait(matches)

    def list_status(self, status, tab=None):
        self.keys("M-t")
        marker = (tab + " [open] " + status) if tab else status
        try:
            screen = self.wait(lambda s: marker in s.partition("\n")[2])
            assert status not in screen.partition("\n")[0], "status leaked into bar"
            return screen
        finally:
            self.keys("Escape")
            self.wait(lambda s: marker not in s.partition("\n")[2])

    def history(self, query, key):
        self.keys("Space", "d", "h")
        self.wait(lambda s: "Search sessions (blank shows all)" in s)
        self.text(query)
        self.keys("Enter")
        self.wait(lambda s: "Ctrl+T Fork" in s and query in s)
        self.keys(key)

    def keys(self, *keys):
        self.tmux("send-keys", "-t", "tabs:0.0", *keys)

    def text(self, value):
        self.tmux("send-keys", "-t", "tabs:0.0", "-l", "--", value)

    def submit(self, value):
        self.keys("i")
        self.text(value)
        self.keys("Enter")

    def check(self, label, action):
        try:
            action()
        except Exception as exc:
            self.failed.append(label)
            print("FAIL:", label, "-", exc, flush=True)
        else:
            self.passed += 1
            print("PASS:", label, flush=True)


def running_fork(test, fixture, restart, sessions):
    test.submit("parallel-alpha")
    assert fixture.alpha_started.wait(test.timeout), "parent never started"
    test.keys("M-f")
    test.wait(lambda s: "Fork" in s.partition("\n")[0])
    assert not fixture.handoff_started.wait(0.5), "handoff started during parent turn"
    assert "Ask a question or describe a task" not in test.screen(), "fork already editable"
    fixture.release.set()
    test.ready(tab="Fork")
    assert len(fixture.handoffs) == 1 and "PARALLEL-ALPHA-ANSWER" in fixture.handoffs[0], \
        "handoff missing completed parent answer"


def retry_fork(test, fixture, restart, sessions):
    test.submit("RETRY-SOURCE HANDOFF-MARKER")
    test.ready("FIXTURE-ANSWER-1")
    test.keys("M-f")
    test.wait(lambda s: "HTTP 400" in s)
    test.list_status("failed", "Fork")
    test.keys("M-Left")
    test.ready("FIXTURE-ANSWER-1")
    test.submit("LATER-PARENT")
    test.ready("FIXTURE-ANSWER-3")
    test.keys("M-Right")
    # Returning to the failed tab may replace its original error message.
    test.wait(lambda s: "Fork" in s.partition("\n")[0] and "LATER-PARENT" not in s)
    test.list_status("failed", "Fork")
    test.keys("M-r")
    test.ready(tab="Fork", absent=("LATER-PARENT",))
    first, retry = fixture.handoffs
    assert first == retry and "FIXTURE-ANSWER-1" in retry and "LATER-PARENT" not in retry, \
        "retry did not use original checkpoint"
    test.submit("fork check")
    test.ready("FORK-HANDOFF-USED")


def tree_fork(test, fixture, restart, sessions):
    later = ("LATER-PARENT", "FIXTURE-ANSWER-2")
    test.submit("HANDOFF-MARKER")
    test.ready("FIXTURE-ANSWER-1")
    test.submit(later[0])
    test.ready(*later)
    test.submit("/tree")
    test.wait(lambda s: "› assistant · FIXTURE-ANSWER-2" in s)
    test.keys("Up", "Up")
    test.wait(lambda s: "› assistant · FIXTURE-ANSWER-1" in s)
    test.keys("Enter")
    test.ready("FIXTURE-ANSWER-1", absent=later)
    test.keys("M-f")
    test.ready(tab="Fork", absent=("FIXTURE-ANSWER-1",))
    handoff, = fixture.handoffs
    assert "FIXTURE-ANSWER-1" in handoff, "selected assistant missing from handoff"
    test.submit("fork check")
    test.ready("FORK-HANDOFF-USED")
    restart()
    test.ready("FORK-HANDOFF-USED", tab="Fork")
    test.keys("M-Left")
    main = test.ready("FIXTURE-ANSWER-1", tab="Main")
    leaks = [where for where, contents in (("handoff", handoff), ("restored Main", main))
             if any(marker in contents for marker in later)]
    assert not leaks, "later turn leaked into " + " and ".join(leaks)


def start_blocked_fork(test, fixture):
    test.submit("BLOCK-INIT HANDOFF-MARKER")
    test.ready("FIXTURE-ANSWER-1")
    test.submit("/tabfork explore-task")
    assert fixture.handoff_started.wait(test.timeout), "handoff never started"
    test.list_status("initializing", "Fork")
    assert len(fixture.prompts) == 2, "unexpected request before initialization finished"


def stop_retry_initializing(test, fixture, restart, sessions):
    start_blocked_fork(test, fixture)
    test.keys("M-s")
    test.list_status("interrupted", "Fork")
    assert len(fixture.prompts) == 2, "stopped fork replayed without retry"
    test.keys("M-r")
    test.ready("EXPLORE-ANSWER", tab="Fork")
    fixture.release.set()
    first, retry = fixture.handoffs
    assert first == retry, "retry changed the handoff"
    assert fixture.prompts.count("explore-task") == 1, "expected exactly one task after retry"
    before = fixture.prompts.copy()
    restart()
    test.ready("EXPLORE-ANSWER", tab="Fork")
    assert fixture.prompts == before, "retried fork replayed on restart"


def exit_initializing(test, fixture, restart, sessions):
    start_blocked_fork(test, fixture)
    before = fixture.prompts.copy()
    restart()
    fixture.release.set()
    test.wait(lambda s: "Fork" in s.partition("\n")[0])
    test.keys("M-Left")
    test.ready("FIXTURE-ANSWER-1", tab="Main")
    test.keys("M-q")
    test.wait(lambda s: "HOSHI-EXIT=0" in s)
    assert fixture.prompts == before, "handoff or task replayed after exit during initialization"


def fork_task(test, fixture, restart, sessions):
    test.submit("HANDOFF-MARKER")
    test.ready("FIXTURE-ANSWER-1")
    test.submit("/tabfork explore-task")
    test.ready("EXPLORE-ANSWER", tab="Fork")
    before = fixture.prompts.copy()
    assert before.count("explore-task") == 1, "expected exactly one task request"
    restart()
    test.ready("EXPLORE-ANSWER", tab="Fork")
    test.keys("M-Left")
    test.ready("FIXTURE-ANSWER-1", absent=("EXPLORE-ANSWER",))
    test.keys("M-Right")
    test.ready("EXPLORE-ANSWER")
    test.keys("M-q")
    test.wait(lambda s: "HOSHI-EXIT=0" in s)
    assert fixture.prompts == before, "backend requests replayed on restart"


def custom_dir(test, fixture, restart, sessions):
    test.submit("HANDOFF-MARKER")
    test.ready("FIXTURE-ANSWER-1")
    test.keys("M-f")
    test.ready(tab="Fork", absent=("FIXTURE-ANSWER-1",))
    test.submit("fork check")
    test.ready("FORK-HANDOFF-USED")
    restart()
    test.ready("FORK-HANDOFF-USED")
    test.keys("M-Left")
    test.ready("FIXTURE-ANSWER-1")
    logs = [p.read_text() for p in sessions.glob("*.jsonl")]
    parent, = [i for i, log in enumerate(logs) if "FIXTURE-ANSWER-1" in log]
    child, = [i for i, log in enumerate(logs) if "FORK-HANDOFF-USED" in log]
    assert parent != child, "expected separate Main and Fork sessions in --session-dir"


def main():
    repo = Path(__file__).resolve().parents[1]
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=repo / "dist/hoshi")
    parser.add_argument("--timeout", type=float, default=12)
    args = parser.parse_args()
    binary = args.binary.resolve()
    if not binary.is_file() or not os.access(binary, os.X_OK):
        parser.error("build the executable first: go build -o dist/hoshi ./cmd/hoshi")
    if not shutil.which("tmux"):
        parser.error("tmux is required")

    passed = failed = 0
    for scenario in (running_fork, retry_fork, fork_task, custom_dir, tree_fork,
                     stop_retry_initializing, exit_initializing, None):
        with Fixture() as fixture:
            thread = threading.Thread(target=fixture.serve_forever, daemon=True)
            thread.start()
            try:
                test = run_suite(binary, args.timeout, fixture, scenario)
            finally:
                fixture.release.set()
                fixture.shutdown()
                thread.join(timeout=5)
            passed += test.passed
            failed += len(test.failed)
    print("\n%d passed; %d failed" % (passed, failed), flush=True)
    return int(bool(failed))


def run_suite(binary, timeout, fixture, scenario):
    with tempfile.TemporaryDirectory(prefix="hoshi-tabs-") as tmp:
        test = Test(str(Path(tmp) / "tmux.sock"), timeout)
        env = {key: value for key, value in os.environ.items()
               if key in ("PATH", "LANG", "LC_ALL", "LC_CTYPE", "TZ")}
        env.update({"HOME": tmp, "XDG_CONFIG_HOME": tmp + "/config",
                    "XDG_STATE_HOME": tmp + "/state", "XDG_DATA_HOME": tmp + "/data",
                    "XDG_CACHE_HOME": tmp + "/cache", "TERM": "xterm-256color",
                    "COLORTERM": "truecolor"})
        project = Path(tmp) / "project"
        project.mkdir()
        git_env = dict(env, GIT_AUTHOR_NAME="Test", GIT_AUTHOR_EMAIL="test@example.com",
                       GIT_COMMITTER_NAME="Test", GIT_COMMITTER_EMAIL="test@example.com")

        def git(*args):
            return subprocess.check_output(["git", *args], cwd=project, env=git_env, text=True)

        git("init", "-q")
        (project / "edit.py").write_text("value = 0\n")
        git("add", "edit.py")
        git("commit", "-qm", "fixture")
        files = {"edit.py": "value = 1\n", "staged.py": "stage = 2\n", "untracked.py": "extra = 3\n"}
        for name, content in files.items():
            (project / name).write_text(content)
        git("add", "staged.py")

        def parent_state():
            return (git("rev-parse", "HEAD"), git("ls-files", "--stage"), git("status", "--porcelain", "-b"),
                    {name: (project / name).read_text() for name in files})

        original = parent_state()
        seen = {project.resolve()}

        def inherited_worktree():
            deadline = time.monotonic() + test.timeout
            while time.monotonic() < deadline:
                entries = git("worktree", "list", "--porcelain", "-z").split("\0")
                trees = {Path(e.split(" ", 1)[1]) for e in entries if e.startswith("worktree ")}
                candidates = trees - seen
                if candidates:
                    child, = candidates
                    seen.add(child)
                    child.resolve().relative_to(Path(tmp).resolve())
                    for name, content in files.items():
                        assert (child / name).read_text() == content, f"{name} was not inherited"
                    return child
                time.sleep(0.08)
            raise AssertionError("new worktree was not created")

        command = [str(binary), "--lang", "en", "--provider", "openai", "--endpoint",
                   "http://127.0.0.1:%d/v1/chat/completions" % fixture.server_port,
                   "--model", "tabs-fixture", "--stream=false"]
        sessions = Path(tmp) / "custom sessions"
        if scenario is custom_dir:
            command.extend(["--session-dir", str(sessions)])
        launch = shlex.join(["env", "-i", *[key + "=" + value for key, value in env.items()], *command])
        shell = launch + '; status=$?; printf "\\nHOSHI-EXIT=%s\\n" "$status"; sleep 60'
        pane = shlex.join(["/bin/sh", "-c", shell])
        try:
            test.tmux("-f", "/dev/null", "new-session", "-d", "-s", "tabs", "-x", "112",
                      "-y", "38", "-c", str(project), pane)
            def quit_host():
                test.keys("M-q")
                test.wait(lambda s: "HOSHI-EXIT=0" in s)

            def relaunch():
                quit_host()
                test.tmux("respawn-pane", "-k", "-t", "tabs:0.0", "-c", str(project), pane)

            if scenario:
                def isolated():
                    test.ready(tab="Main")
                    scenario(test, fixture, relaunch, sessions)
                test.check(scenario.__name__, isolated)
                return test

            test.check("starts directly in Main without welcome", lambda: test.ready(tab="Main"))

            def send_initial():
                test.submit("HANDOFF-MARKER")
                test.ready("FIXTURE-ANSWER-1")
            test.check("Main can send a prompt", send_initial)

            def new_tab():
                test.keys("M-n")
                test.ready(tab="New", absent=("HANDOFF-MARKER",))
                inherited_worktree()
            test.check("Alt+n inherits unstaged, staged and untracked code", new_tab)

            def fork_tab():
                test.keys("M-Left")
                test.ready("FIXTURE-ANSWER-1")
                test.keys("M-f")
                test.ready(tab="Fork", absent=("FIXTURE-ANSWER-1",))
                # Fork handoff runs a model request, and must be present in the
                # child's actual subsequent chat request, not just the UI.
                test.submit("fork check")
                test.ready("FORK-HANDOFF-USED")
            test.check("Alt+f fork handoff reaches following request", fork_tab)

            def inherited_diff():
                child = inherited_worktree()
                (child / "edit.py").write_text("value = 42\n")
                test.keys("M-d")
                try:
                    diff = test.wait(lambda s: "diff --git" in s or "No changes since fork" in s)
                finally:
                    test.keys("Escape")
                    test.ready("FORK-HANDOFF-USED")
                assert diff.count("diff --git") == 1 and "diff --git a/edit.py b/edit.py" in diff, diff
                assert {"-value = 1", "+value = 42"} <= set(diff.splitlines()), diff
            test.check("Fork inherits dirty code and Alt+d shows only child edits", inherited_diff)

            def navigate_tabs():
                test.keys("M-Left")
                test.ready(tab="New", absent=("FORK-HANDOFF-USED", "HANDOFF-MARKER"))
                test.keys("M-Right")
                test.ready("FORK-HANDOFF-USED")
            test.check("Alt+Left and Alt+Right switch tabs", navigate_tabs)

            def reopen():
                test.keys("M-t")
                test.wait(lambda s: "Main [open]" in s and "New [closed] idle" in s and "Fork [open]" in s)
                test.keys("j", "Enter")  # New follows Main in creation order.
                test.ready("PARALLEL-ALPHA-ANSWER", tab="New")
                assert fixture.prompts.count("parallel-alpha") == 1, "hidden prompt resubmitted"

            def concurrent_tabs():
                test.keys("M-Left")
                test.ready(tab="New", absent=("FORK-HANDOFF-USED", "HANDOFF-MARKER"))
                test.submit("parallel-alpha")
                if not fixture.alpha_started.wait(test.timeout):
                    raise AssertionError("alpha never started")
                test.keys("M-w")
                test.ready("FIXTURE-ANSWER-1", absent=("New",))
                test.keys("M-t")
                test.wait(lambda s: "New [closed] running" in s)
                test.keys("Escape")
                test.ready("FIXTURE-ANSWER-1")
                # Only beta releases alpha, so the hidden child must survive the overlap.
                test.submit("parallel-beta")
                test.ready("PARALLEL-BETA-ANSWER")
                reopen()
                test.keys("M-w")
                test.ready("PARALLEL-BETA-ANSWER", absent=("New",))
            test.check("Alt+w hides a busy tab without stopping concurrent work", concurrent_tabs)

            def history_switch():
                test.submit("/new second")
                test.ready(tab="Main", absent=("PARALLEL-BETA-ANSWER",))
                test.submit("HISTORY-SOURCE")
                test.ready("HISTORY-SOURCE", "FIXTURE-ANSWER")
                test.history("HANDOFF-MARKER", "Enter")
                test.ready("Resumed session", "PARALLEL-BETA-ANSWER", absent=("HISTORY-SOURCE",))
            test.check("History Enter restores a different session in Main", history_switch)

            def history_fork():
                test.history("HISTORY-SOURCE", "C-t")
                screen = test.ready(tab="Fork", absent=("PARALLEL-BETA-ANSWER",))
                assert screen.partition("\n")[0].count("Fork") == 2, "missing history fork"
                test.submit("history check")
                test.ready("HISTORY-HANDOFF-USED")
                test.keys("M-Right")
                test.ready("PARALLEL-BETA-ANSWER")
            test.check("History Ctrl+T forks the selected inactive session", history_fork)

            def restart():
                relaunch()
                test.ready("PARALLEL-BETA-ANSWER", tab="Main", absent=("New",))
                for answer in ("FORK-HANDOFF-USED", "HISTORY-HANDOFF-USED", "PARALLEL-BETA-ANSWER"):
                    test.keys("M-Right")
                    test.ready(answer)

            def reopen_after_restart():
                reopen()
                test.keys("i")
                test.text("REOPEN-DRAFT")
                test.wait(lambda s: "REOPEN-DRAFT" in s and "PARALLEL-ALPHA-ANSWER" in s)

            before = len(fixture.prompts)
            test.check("Alt+q and restart restore open transcripts", restart)
            test.check("Alt+t reopens the closed transcript and editor after restart", reopen_after_restart)

            def no_replay():
                quit_host()
                assert len(fixture.prompts) == before, "unexpected backend requests on restart/reopen"
            test.check("restart and reopen do not replay prompts", no_replay)

            def parent_untouched():
                assert parent_state() == original, "parent HEAD, index or files changed"
            test.check("parent checkout stays untouched", parent_untouched)
        except Exception as exc:
            test.failed.append("test infrastructure")
            print("FAIL: test infrastructure -", repr(exc), flush=True)
            try:
                print(test.screen(), flush=True)
            except Exception:
                pass
        finally:
            fixture.release.set()
            test.tmux("kill-server", check=False)
        return test


if __name__ == "__main__":
    raise SystemExit(main())
