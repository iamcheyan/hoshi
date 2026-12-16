//go:build linux

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/flock"
)

const startupLogHint = "Hoshi startup logs:"

func startDiagnosticPTY(p *draftTabPTY, name string, extra ...string) {
	p.t.Helper()
	args := []string{"-f", "/dev/null", "new-session", "-d", "-s", name, "-x", "160", "-y", "36", "-c", p.work,
		"sh", "-c", `"$@"; rc=$?; printf '\nPTY-EXIT=%s\n' "$rc"; sleep 30`, "hoshi-test",
		p.binary, "--debug-startup", "--session-dir", p.sessions, "--harness", "chat"}
	p.mustRun(append(args, extra...)...)
}

func waitForDiagnostics(t *testing.T, label string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(40 * time.Millisecond) {
		if check() {
			return
		}
	}
	t.Fatal("timed out waiting for " + label)
}

func diagnosticScreen(p *draftTabPTY, name, text string) string {
	p.t.Helper()
	var screen string
	waitForDiagnostics(p.t, "PTY "+name+" to show "+text, func() bool {
		screen = p.mustRun("capture-pane", "-p", "-t", name)
		return strings.Contains(screen, text)
	})
	return screen
}

func diagnosticStateDir(p *draftTabPTY) string {
	return filepath.Join(p.dir, "home", "state", "hoshi")
}

func diagnosticWorkspaceDir(p *draftTabPTY) string {
	return filepath.Join(diagnosticStateDir(p), "tabs", "workspaces", tabKey(p.work))
}

func diagnosticLogs(t *testing.T, dir, role string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, role+"-*.log"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func diagnosticFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func singleDiagnosticFile(t *testing.T, dir, role string) string {
	t.Helper()
	files := diagnosticLogs(t, dir, role)
	if len(files) != 1 {
		t.Fatalf("want one %s log, got %d", role, len(files))
	}
	return diagnosticFile(t, files[0])
}

func requireDiagnosticEvents(t *testing.T, log string, events ...string) {
	t.Helper()
	for _, event := range events {
		if !strings.Contains(log, " "+event) {
			t.Errorf("missing diagnostic event %q", event)
		}
	}
}

func verifyDiagnosticPrivacy(t *testing.T, dirs []string, markers ...string) {
	t.Helper()
	linePattern := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T[0-9:.]+Z \+\d+ms [a-z_.]+(?: [a-z_]+=(?:[a-z_]+|-?\d+))*$`)
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0700 {
			t.Fatal("diagnostic directory must have mode 0700", err)
		}
		for _, file := range diagnosticLogs(t, dir, "*") {
			info, err := os.Stat(file)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("diagnostic file must have mode 0600", err)
			}
			log := diagnosticFile(t, file)
			for i, marker := range markers {
				if marker != "" && strings.Contains(log, marker) {
					t.Errorf("private test marker %d appeared in %s", i, filepath.Base(file))
				}
			}
			for _, line := range strings.Split(strings.TrimSpace(log), "\n") {
				if !linePattern.MatchString(line) {
					t.Errorf("unexpected diagnostic line format in %s", filepath.Base(file))
				}
			}
		}
	}
}

func TestStartupDiagnosticsSharedPTY(t *testing.T) {
	t.Setenv("HOSHI_SHARED_TABS", "1")
	const prompt = "private-prompt-marker"
	const reply = "private-response-marker"
	const system = "private-system-marker"
	const env = "private-environment-token-marker"
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		draftPTYReply(w, reply)
	}))
	defer backend.Close()
	p := newDraftTabPTY(t, backend.URL)
	p.env = append(p.env, "OPENAI_API_KEY="+env)
	startupLock := flock.New(filepath.Join(diagnosticWorkspaceDir(p), "startup.lock"))
	if err := startupLock.Lock(); err != nil {
		t.Fatal(err)
	}
	defer startupLock.Close()
	startDiagnosticPTY(p, "first", "--system-prompt", system)
	startDiagnosticPTY(p, "second", "--system-prompt", system)
	dirPattern := filepath.Join(diagnosticStateDir(p), "diagnostics", "run-*")
	var dirs []string
	waitForDiagnostics(t, "both isolated frontend logs to record the held startup lock", func() bool {
		dirs, _ = filepath.Glob(dirPattern)
		if len(dirs) != 2 {
			return false
		}
		for _, dir := range dirs {
			files := diagnosticLogs(t, dir, "frontend")
			if len(files) != 1 || !strings.Contains(diagnosticFile(t, files[0]), "frontend.startup_lock.wait") {
				return false
			}
		}
		return true
	})
	if err := startupLock.Unlock(); err != nil {
		t.Fatal(err)
	}
	// Either frontend may win startup and own the native editor.
	for _, name := range []string{"first", "second"} {
		diagnosticScreen(p, name, "Main")
	}
	var endpoint tabHostEndpoint
	if err := json.Unmarshal([]byte(diagnosticFile(t, filepath.Join(diagnosticWorkspaceDir(p), "frontend.json"))), &endpoint); err != nil || endpoint.Token == "" {
		t.Fatal("failed to read synthetic endpoint metadata", err)
	}
	var native, private string
	waitForDiagnostics(t, "one writer and one read-only frontend", func() bool {
		for _, name := range []string{"first", "second"} {
			screen, _ := p.run("capture-pane", "-p", "-t", name)
			if strings.Contains(string(screen), startupLogHint) {
				t.Fatal("diagnostic path appeared inside the live TUI")
			}
			if strings.Contains(string(screen), "Read-only ·") {
				private = name
			} else if strings.Contains(string(screen), "draft-fixture") {
				native = name
			}
		}
		return native != "" && private != "" && native != private
	})
	p.mustRun("send-keys", "-t", private, "-l", "observer-blocked")
	p.mustRun("send-keys", "-t", native, "i")
	p.mustRun("send-keys", "-t", native, "-l", prompt)
	p.mustRun("send-keys", "-t", native, "Enter")
	diagnosticScreen(p, native, reply)
	if strings.Contains(diagnosticScreen(p, private, reply), "observer-blocked") {
		t.Fatal("observer input reached the shared PTY")
	}
	p.mustRun("send-keys", "-t", private, "M-q")
	diagnosticScreen(p, private, "PTY-EXIT=0")
	p.mustRun("send-keys", "-t", native, "i")
	p.mustRun("send-keys", "-t", native, "-l", "/quit")
	p.mustRun("send-keys", "-t", native, "Enter")
	for _, name := range []string{"first", "second"} {
		if !strings.Contains(diagnosticScreen(p, name, "PTY-EXIT=0"), startupLogHint) {
			t.Fatal("frontend did not show where to retrieve its logs after exit")
		}
	}

	first, second := diagnosticLogs(t, dirs[0], "owner"), diagnosticLogs(t, dirs[1], "owner")
	if len(first)+len(second) != 1 {
		t.Fatal("concurrent frontends must create exactly one owner log")
	}
	ownerFile := append(first, second...)[0]
	waitForDiagnostics(t, "owner process exit", func() bool {
		return strings.Contains(diagnosticFile(t, ownerFile), "process.exit code=0")
	})
	owner := diagnosticFile(t, ownerFile)
	requireDiagnosticEvents(t, owner, "owner.lifetime_lock result=ok", "owner.endpoint.publish result=ok",
		"owner.frontend.attached count=2", "owner.child.pty.end result=ok", "owner.frontend.detached count=1",
		"owner.stop.controller_quit", "owner.child.exit", "owner.lifetime_lock.release result=ok")
	child := singleDiagnosticFile(t, filepath.Dir(ownerFile), "child")
	requireDiagnosticEvents(t, child, "process.start pid=", "session.select result=ok", "ui.ready result=ok", "process.exit code=0")
	_, childStart, _ := strings.Cut(child, " process.start ")
	childPID, _, _ := strings.Cut(childStart, "\n")
	requireDiagnosticEvents(t, owner, "owner.child.spawned "+childPID, "owner.child.exit "+childPID+" result=ok")
	for _, dir := range dirs {
		front := singleDiagnosticFile(t, dir, "frontend")
		requireDiagnosticEvents(t, front, "frontend.startup_lock result=ok", "frontend.connect.end result=ok", "frontend.run.end result=ok", "process.exit code=0")
	}
	verifyDiagnosticPrivacy(t, dirs, prompt, reply, system, env, p.dir, backend.URL, endpoint.Address, endpoint.Token, "draft-fixture")
}

func TestStartupDiagnosticsFailuresPTY(t *testing.T) {
	t.Setenv("HOSHI_SHARED_TABS", "1")
	t.Run("owner", func(t *testing.T) {
		p := newDraftTabPTY(t, "http://127.0.0.1:1")
		// Force state.Load to return an *os.PathError containing a private path.
		if err := os.Mkdir(filepath.Join(diagnosticWorkspaceDir(p), "state.json"), 0700); err != nil {
			t.Fatal(err)
		}
		startDiagnosticPTY(p, "owner-failure")
		screen := diagnosticScreen(p, "owner-failure", "PTY-EXIT=1")
		if !strings.Contains(screen, startupLogHint) || !strings.Contains(screen, "workspace startup failed") {
			t.Fatal("expected the startup error and diagnostic path after owner failure")
		}
		dir := filepath.Join(diagnosticStateDir(p), "diagnostics", "run-*")
		owner := singleDiagnosticFile(t, dir, "owner")
		front := singleDiagnosticFile(t, dir, "frontend")
		requireDiagnosticEvents(t, owner, "owner.state.load result=error", "owner.serve.end result=error", "process.exit code=1")
		requireDiagnosticEvents(t, front, "frontend.owner_early_exit pid=", "result=process_failed exit_code=1", "frontend.connect.end result=error", "process.exit code=1")
		dirs, _ := filepath.Glob(dir)
		verifyDiagnosticPrivacy(t, dirs, p.dir, "state.json", "is a directory")
	})
	t.Run("child", func(t *testing.T) {
		p := newDraftTabPTY(t, "http://127.0.0.1:1")
		override := filepath.Join(p.work, "private-system-file")
		p.write(override, "private-system-content\x00")
		startDiagnosticPTY(p, "child-failure", "--append-system-prompt", override)
		diagnosticScreen(p, "child-failure", "Tab process exited")
		p.mustRun("send-keys", "-t", "child-failure", "M-q")
		diagnosticScreen(p, "child-failure", "PTY-EXIT=0")
		dir := filepath.Join(diagnosticStateDir(p), "diagnostics", "run-*")
		child := singleDiagnosticFile(t, dir, "child")
		owner := singleDiagnosticFile(t, dir, "owner")
		requireDiagnosticEvents(t, child, "startup.system_override result=error", "process.exit code=2")
		requireDiagnosticEvents(t, owner, "owner.child.exit pid=", "result=process_failed exit_code=2")
		dirs, _ := filepath.Glob(dir)
		verifyDiagnosticPrivacy(t, dirs, p.dir, "private-system-file", "private-system-content", "UTF-8 text")
	})
	t.Run("credentialed_endpoint", func(t *testing.T) {
		p := newDraftTabPTY(t, "http://127.0.0.1:1")
		const credential = "private-url-credential-marker"
		const endpoint = "http://private-user:" + credential + "@127.0.0.1:1/v1/chat/completions?private-query"
		startDiagnosticPTY(p, "credentialed-endpoint", "--endpoint", endpoint)
		if screen := diagnosticScreen(p, "credentialed-endpoint", "PTY-EXIT=1"); !strings.Contains(screen, startupLogHint) {
			t.Fatal("expected diagnostic path after configuration failure")
		}
		dir := filepath.Join(diagnosticStateDir(p), "diagnostics", "run-*")
		front := singleDiagnosticFile(t, dir, "frontend")
		requireDiagnosticEvents(t, front, "config.load result=error", "process.exit code=1")
		dirs, _ := filepath.Glob(dir)
		verifyDiagnosticPrivacy(t, dirs, endpoint, "private-user", credential, "private-query", p.dir)
	})
	t.Run("unavailable", func(t *testing.T) {
		p := newDraftTabPTY(t, "http://127.0.0.1:1")
		p.write(filepath.Join(diagnosticStateDir(p), "diagnostics"), "blocked")
		startDiagnosticPTY(p, "logs-unavailable")
		if screen := diagnosticScreen(p, "logs-unavailable", "draft-fixture"); strings.Contains(screen, "Hoshi startup log") {
			t.Fatal("log failure interrupted the live TUI")
		}
		p.mustRun("send-keys", "-t", "logs-unavailable", "M-q")
		if screen := diagnosticScreen(p, "logs-unavailable", "PTY-EXIT=0"); !strings.Contains(screen, "Hoshi startup log unavailable") {
			t.Fatalf("missing log failure message after exit: %s", screen)
		}
	})
}
