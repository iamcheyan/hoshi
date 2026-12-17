//go:build linux

package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

type draftTabPTY struct {
	t                                         *testing.T
	dir, work, sessions, binary, socket, tmux string
	env                                       []string
	state                                     *tabstate.Store
}

func newDraftTabPTY(t *testing.T, endpoint string) *draftTabPTY {
	t.Helper()
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux unavailable")
	}
	dir := t.TempDir()
	home, work := filepath.Join(dir, "home"), filepath.Join(dir, "work")
	config, stateDir, sessions := filepath.Join(home, ".config"), filepath.Join(home, "state"), filepath.Join(dir, "sessions")
	for _, p := range []string{filepath.Join(config, "hoshi"), work, sessions} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	p := &draftTabPTY{t: t, dir: dir, work: work, sessions: sessions, binary: filepath.Join(dir, "hoshi"), socket: filepath.Join(dir, "socket"), tmux: tmux}
	p.env = []string{"HOSHI_SHARED_TABS=" + os.Getenv("HOSHI_SHARED_TABS"), "PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + config, "XDG_STATE_HOME=" + stateDir,
		"PI_CODING_AGENT_DIR=" + filepath.Join(home, "pi"), "TERM=xterm-256color", "GIT_CONFIG_NOSYSTEM=1"}
	settings := fmt.Sprintf("[chat]\nprovider=\"openai\"\n[openai]\nendpoint=%q\nmodel_id=\"draft-fixture\"\n[ui]\nlanguage=\"en\"\nfullscreen=true\n", endpoint+"/v1/chat/completions")
	p.write(filepath.Join(config, "hoshi", "config.toml"), settings)
	p.git(work, "init", "-q")
	p.git(work, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "initial")
	if out, err := exec.Command("go", "build", "-o", p.binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	p.state, err = tabstate.Open(work, filepath.Join(stateDir, "hoshi", "tabs", "workspaces", tabKey(work)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = p.run("kill-server") })
	return p
}

func (p *draftTabPTY) write(path, data string) {
	p.t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		p.t.Fatal(err)
	}
}

func (p *draftTabPTY) git(cwd string, args ...string) string {
	p.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = cwd, p.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		p.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (p *draftTabPTY) refs() string {
	return p.git(p.work, "for-each-ref", "--format=%(refname)", "refs/heads")
}

func (p *draftTabPTY) worktrees() string {
	return p.git(p.work, "worktree", "list", "--porcelain")
}

func (p *draftTabPTY) run(args ...string) ([]byte, error) {
	cmd := exec.Command(p.tmux, append([]string{"-S", p.socket}, args...)...)
	cmd.Env = p.env
	return cmd.CombinedOutput()
}

func (p *draftTabPTY) mustRun(args ...string) string {
	p.t.Helper()
	out, err := p.run(args...)
	if err != nil {
		p.t.Fatalf("tmux %v: %v: %s", args, err, out)
	}
	return string(out)
}

func (p *draftTabPTY) waitScreen(label string, match func(string) bool) string {
	p.t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	var screen string
	for time.Now().Before(deadline) {
		screen = p.mustRun("capture-pane", "-p")
		if match(screen) {
			return screen
		}
		time.Sleep(50 * time.Millisecond)
	}
	p.t.Fatalf("%s: %s", label, screen)
	return ""
}

func (p *draftTabPTY) waitText(text string) string {
	p.t.Helper()
	return p.waitScreen(text, func(screen string) bool { return strings.Contains(screen, text) })
}

func (p *draftTabPTY) keys(args ...string) {
	p.t.Helper()
	p.mustRun(append([]string{"send-keys"}, args...)...)
}

func (p *draftTabPTY) typeText(text string) { p.t.Helper(); p.keys("-l", text) }

func (p *draftTabPTY) start() {
	p.t.Helper()
	p.mustRun("-f", "/dev/null", "new-session", "-d", "-x", "120", "-y", "36", "-c", p.work, p.binary, "--session-dir", p.sessions, "--harness", "chat")
	p.waitText("draft-fixture")
}

func (p *draftTabPTY) restart() {
	p.t.Helper()
	p.keys("M-q")
	for deadline := time.Now().Add(8 * time.Second); ; time.Sleep(40 * time.Millisecond) {
		if _, err := p.run("list-sessions"); err != nil {
			break
		}
		if time.Now().After(deadline) {
			p.t.Fatal("isolated host failed to exit")
		}
	}
	p.start()
}

func draftPTYReply(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
}

func TestDraftTabPTYRetriesFirstSubmission(t *testing.T) {
	t.Setenv("HOSHI_SHARED_TABS", "1") // inspect the persistent layout
	requests := make(chan json.RawMessage, 8)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var request json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&request)
		requests <- request
		draftPTYReply(w, "draft-fixture-ok")
	}))
	defer backend.Close()
	p := newDraftTabPTY(t, backend.URL)
	dir, work, sessions := p.dir, p.work, p.sessions
	write, refs, worktrees := p.write, p.refs, p.worktrees
	originalRefs, originalWorktrees := refs(), worktrees()
	write(filepath.Join(work, ".git", "info", "exclude"), "attachment.txt\nimage.png\ninline.png\n")
	attachment := filepath.Join(work, "attachment.txt")
	write(attachment, "original-file-data")
	picture, err := os.Create(filepath.Join(work, "image.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(picture, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	if err := picture.Close(); err != nil {
		t.Fatal(err)
	}
	pictureData, err := os.ReadFile(picture.Name())
	if err != nil {
		t.Fatal(err)
	}
	inline := filepath.Join(work, "inline.png")
	write(inline, string(pictureData))

	mustRun, waitScreen, waitText, keys, typeText := p.mustRun, p.waitScreen, p.waitText, p.keys, p.typeText
	p.start()
	keys("M-n")
	waitScreen("draft editor ready", func(screen string) bool {
		return strings.Contains(screen, "Main") && strings.Contains(screen, "New") && strings.Contains(screen, "draft-fixture")
	})
	keys("i")
	typeText("   ")
	keys("Enter")
	keys("Escape")
	time.Sleep(150 * time.Millisecond) // Keep Escape separate from the following colon.
	typeText(":help")
	keys("Enter")
	waitText("[1] Commands")
	keys("Enter")
	if refs() != originalRefs || worktrees() != originalWorktrees {
		t.Fatal("opening the draft, blank input, or :help changed Git")
	}

	keys("i")
	typeText("before ")
	typeText("@attachment.txt")
	keys("Enter")
	typeText(" ")
	typeText("@image.png")
	keys("Enter")
	paste := filepath.Join(dir, "paste")
	pasted := "/help\n" + strings.Repeat("paste-fixture\n", 11) + "paste-end"
	write(paste, pasted)
	mustRun("load-buffer", paste)
	mustRun("paste-buffer", "-p", "-r", "-d")
	typeText(" inline.png")
	waitScreen("file, image and paste in composer", func(screen string) bool {
		return strings.Contains(screen, "attachment.txt") && strings.Contains(screen, "image.png") && strings.Contains(screen, "Pasted #")
	})
	// Fail when the host publishes the new session. The shared checkout and
	// the editor's original parts must survive.
	if err := os.Rename(sessions, sessions+".saved"); err != nil {
		t.Fatal(err)
	}
	write(sessions, "blocks session publication")
	keys("Enter")
	waitText("Tab initialization failed. Draft kept")
	list, err := p.state.List(false)
	if err != nil || len(list) != 2 {
		t.Fatalf("read draft state: %v, tabs: %d", err, len(list))
	}
	failed := list[1]
	if failed.Status != tabstate.StatusFailed || failed.Worktree == "" || failed.SessionPath != "" {
		t.Fatalf("unexpected state after failed initialization: %+v", failed)
	}
	select {
	case <-requests:
		t.Fatal("prompt reached the model before initialization finished")
	default:
	}
	if err := os.Remove(sessions); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(sessions+".saved", sessions); err != nil {
		t.Fatal(err)
	}
	write(attachment, "replacement-file-data")
	for _, path := range []string{picture.Name(), inline} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	keys("i", "Enter")
	select {
	case request := <-requests:
		var payload struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(request, &payload); err != nil {
			t.Fatal(err)
		}
		var text, images string
		for _, message := range payload.Messages {
			if message.Role != "user" {
				continue
			}
			var parts []struct {
				Text  string `json:"text"`
				Image struct {
					URL string `json:"url"`
				} `json:"image_url"`
			}
			if err := json.Unmarshal(message.Content, &parts); err != nil {
				t.Fatal(err)
			}
			for _, part := range parts {
				text += part.Text
				images += part.Image.URL
			}
		}
		if want := "before \n<file path=\"attachment.txt\">\noriginal-file-data\n</file>\n " + pasted + " [attached image: inline.png]"; text != want {
			t.Fatalf("prompt text = %q, want %q", text, want)
		}
		if strings.Count(images, "data:image/png;base64,") != 2 {
			t.Fatal("expected the original picker image and inline image in the prompt")
		}
	case <-time.After(8 * time.Second):
		t.Fatalf("retry did not send the prompt: %s", mustRun("capture-pane", "-p"))
	}
	waitText("draft-fixture-ok")
	list, err = p.state.List(false)
	if err != nil || len(list) != 2 {
		t.Fatalf("read activated tab: %v, tabs: %d", err, len(list))
	}
	active := list[1]
	if active.ID != failed.ID || active.Snapshot != failed.Snapshot || active.Worktree != failed.Worktree || active.Fork {
		t.Fatalf("retry replaced the draft or its snapshot: %+v", active)
	}
	opened, err := store.OpenPiPath(active.SessionPath)
	if err != nil || opened.Cwd != active.Worktree {
		t.Fatalf("new session cwd differs from %q: %q, %v", active.Worktree, opened.Cwd, err)
	}
	if active.Worktree != work || active.Branch != "" || active.Snapshot != "" || refs() != originalRefs || worktrees() != originalWorktrees {
		t.Fatal("new session changed the shared checkout or created a branch")
	}
	select {
	case <-requests:
		t.Fatal("first submission was sent twice")
	default:
	}
}
