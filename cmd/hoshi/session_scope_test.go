package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/pimsg"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func newScopedSession(t *testing.T, history store.Store, name, cwd string) store.Session {
	t.Helper()
	session := history.New(name, "test-model")
	session.Cwd = cwd
	if err := history.State(&session); err != nil {
		t.Fatal(err)
	}
	if err := history.SaveTurn(&session, store.Turn{User: "q-" + name, Assistant: "a-" + name, Status: "complete"}, nil); err != nil {
		t.Fatal(err)
	}
	return session
}

func TestResumeMergesEndpointScopedHistoriesForWorkspace(t *testing.T) {
	root := chdirProject(t)
	state := t.TempDir()
	current := filepath.Join(state, "hoshi-openai-current")
	otherEndpoint := filepath.Join(state, "hoshi-openai-other")
	currentStore := store.Store{Root: current, Enabled: true}
	otherStore := store.Store{Root: otherEndpoint, Enabled: true}
	currentSession := newScopedSession(t, currentStore, "current endpoint", root)
	otherModelSession := newScopedSession(t, otherStore, "other model", root)
	otherProjectSession := newScopedSession(t, otherStore, "other project", t.TempDir())
	a := &app{
		cfg:     store.Settings{Provider: "openai", History: true},
		history: currentStore,
		session: currentStore.New("active", "current-model"),
	}

	sessions, err := a.resumeSessions("", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || !containsSession(sessions, currentSession.ID) || !containsSession(sessions, otherModelSession.ID) || containsSession(sessions, otherProjectSession.ID) {
		t.Fatalf("workspace resume across endpoint roots = %+v", sessions)
	}
	sessions, err = a.resumeSessions("other model", false)
	if err != nil || len(sessions) != 1 || !containsSession(sessions, otherModelSession.ID) {
		t.Fatalf("search across endpoint roots = %+v, %v", sessions, err)
	}
}

func TestResumeListsOnlyCurrentDirectoryHistory(t *testing.T) {
	root := chdirProject(t)
	history := store.Store{Root: filepath.Join(root, "history"), Enabled: true}
	here := newScopedSession(t, history, "here", root)
	other := newScopedSession(t, history, "other", t.TempDir())
	legacy := history.New("legacy", "test-model")
	if err := history.State(&legacy); err != nil {
		t.Fatal(err)
	}

	a := &app{cfg: store.Settings{History: true}, history: history, session: here}
	// Model metadata is deliberately varied: workspace listing must include
	// sessions from every model while excluding another cwd.
	otherModel := newScopedSession(t, history, "other-model-here", root)
	otherModel.Model = "different-model"
	if err := history.State(&otherModel); err != nil {
		t.Fatal(err)
	}
	sessions, err := a.resumeSessions("", false)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, s := range sessions {
		ids[s.ID] = true
	}
	if len(sessions) != 2 || !ids[here.ID] || !ids[otherModel.ID] {
		t.Fatalf("resume leaked sessions outside the current workspace: %+v", sessions)
	}

	// /resume --all keeps the escape hatch for sessions from other projects.
	sessions, err = a.resumeSessions("", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 4 || !containsSession(sessions, other.ID) || !containsSession(sessions, legacy.ID) || !containsSession(sessions, otherModel.ID) {
		t.Fatalf("resume --all = %+v", sessions)
	}

	// A missing cwd cannot be assigned to a workspace; listing does not
	// depend on which model/session happens to be active.
	a.session = legacy
	sessions, err = a.resumeSessions("", false)
	if err != nil || containsSession(sessions, legacy.ID) || containsSession(sessions, other.ID) || !containsSession(sessions, here.ID) {
		t.Fatalf("legacy session handling = %+v, %v", sessions, err)
	}
}

func TestResumeNativePiSkipsOtherWorkspacesAndKeepsContentSearch(t *testing.T) {
	cwd := chdirProject(t)
	dir := t.TempDir()
	history := store.Store{PiDir: dir, Enabled: true}
	here := newScopedPiSession(t, history)
	other := here
	func() {
		previous, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.Chdir(previous); err != nil {
				t.Error(err)
			}
		}()
		other = newScopedPiSession(t, history)
	}()
	a := app{history: history}
	local, err := a.resumeSessions("saved prompt", false)
	if err != nil || len(local) != 1 || local[0].ID != here.ID || local[0].Cwd != cwd || len(local[0].Turns) == 0 {
		t.Fatalf("local content results = %+v, %v", local, err)
	}
	all, err := a.resumeSessions("saved prompt", true)
	if err != nil || !containsSession(all, here.ID) || !containsSession(all, other.ID) {
		t.Fatalf("global content results = %+v, %v", all, err)
	}
}

func containsSession(sessions []store.Session, id string) bool {
	for _, s := range sessions {
		if s.ID == id {
			return true
		}
	}
	return false
}

func TestPiSessionBrowseFallsBackWithoutPluginPolicy(t *testing.T) {
	// The built-in default browser policy must not block opening Pi sessions.
	policy := terminal.DefaultBrowserPolicy()
	if _, err := terminal.ParseBrowserPolicy(mustJSONPolicy(t, policy)); err != nil {
		t.Fatalf("default policy is not valid: %v", err)
	}

	editor := terminal.New(nil, io.Discard)
	a := &app{editor: editor, out: io.Discard, lang: "en", session: store.Session{ID: "local"}}
	a.browsePiSession(store.Session{ID: "pi-x", Name: "Pi", Turns: []store.Turn{{User: "u", Assistant: "a"}}})
	if editor.BrowserPolicy != nil {
		t.Fatal("temporary fallback policy was not restored")
	}
}

func mustJSONPolicy(t *testing.T, policy terminal.BrowserPolicy) []byte {
	t.Helper()
	var b strings.Builder
	b.WriteString(`{"bindings":{`)
	first := true
	for key, action := range policy.Bindings {
		if !first {
			b.WriteString(",")
		}
		first = false
		b.WriteString(strconvQuote(key) + ":" + strconvQuote(action))
	}
	b.WriteString(`}}`)
	return []byte(b.String())
}

func strconvQuote(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

func TestSessionCwdPersists(t *testing.T) {
	root := t.TempDir()
	history := store.Store{Root: filepath.Join(root, "history"), Enabled: true}
	session := history.New("scoped", "m")
	session.Cwd = root
	if err := history.State(&session); err != nil {
		t.Fatal(err)
	}
	loaded, err := history.Load(session.ID)
	if err != nil || loaded.Cwd != root {
		t.Fatalf("cwd roundtrip: %q %v", loaded.Cwd, err)
	}
	if _, err := os.Stat(filepath.Join(root, "history")); err != nil {
		t.Fatal(err)
	}
}

func TestResumeKeepsWorkspaceHistoryWhenSwitchingModelEndpoints(t *testing.T) {
	cwd := chdirProject(t)
	state := filepath.Join(t.TempDir(), "hoshi")
	piDir := filepath.Join(t.TempDir(), "custom-sessions")
	cfg := store.Settings{StateDir: state, ConversationDir: state, History: true}
	active := store.Store{Root: state, PiDir: piDir, Enabled: true}
	pi := newScopedPiSession(t, active)
	legacy := store.Store{Root: state + "-openai-old", Enabled: true}
	old := newScopedSession(t, legacy, "old endpoint", cwd)
	other := newScopedSession(t, legacy, "other project", t.TempDir())
	a := &app{cfg: cfg, history: active, prefs: store.Store{Root: state, Enabled: true}}
	for _, target := range []struct{ url, model string }{
		{"http://localhost:9000/v1/chat/completions", "model-a"},
		{"http://localhost:9001/v1/chat/completions", "model-b"},
	} {
		if err := a.useOpenAIEndpoint(target.url, target.model); err != nil {
			t.Fatal(err)
		}
		if a.history.PiDir != piDir {
			t.Fatalf("model switch changed the session directory: %+v", a.history)
		}
		list, err := a.resumeSessions("", false)
		if err != nil || !containsSession(list, old.ID) || !containsSession(list, pi.ID) || containsSession(list, other.ID) {
			t.Fatalf("workspace sessions: %+v, %v", list, err)
		}
	}
	selected, err := a.findWorkspaceSession(old.ID[:8])
	if err != nil {
		t.Fatal(err)
	}
	a.restoreSession(selected)
	if a.history.Root != legacy.Root || a.history.PiDir != "" {
		t.Fatalf("legacy session opened with the wrong store: %+v", a.history)
	}
	selected.Name = "renamed in original history"
	if err := a.history.State(&selected); err != nil {
		t.Fatal(err)
	}
	saved, err := legacy.Load(old.ID)
	if err != nil || saved.Name != selected.Name {
		t.Fatalf("legacy write-back: %+v, %v", saved, err)
	}
	selected, err = a.findWorkspaceSession(pi.ID)
	if err != nil || selected.Pi == nil || selected.ExternalPi {
		t.Fatalf("open Hoshi Pi session: %+v, %v", selected, err)
	}
	a.restoreSession(selected)
	if a.history.PiDir != piDir {
		t.Fatalf("did not restore Pi history: %+v", a.history)
	}
}

func newScopedPiSession(t *testing.T, history store.Store) store.Session {
	t.Helper()
	s := history.New("saved in Pi format", "first-model")
	if err := history.State(&s); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pi.AppendMessage(pimsg.Message{Role: pimsg.RoleUser, Content: []byte(`"saved prompt"`)}); err != nil {
		t.Fatal(err)
	}
	return s
}
