package webchat

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestLoadSessionPathCacheFallsBackWhenPathIsStale(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := t.TempDir()
	workspace := filepath.Join(root, "project")
	history := store.Store{Root: t.TempDir(), PiDir: workspace, Enabled: true}
	session := history.New("cached lookup", "model")
	if err := history.State(&session); err != nil {
		t.Fatal(err)
	}
	if err := session.Pi.SaveEmpty(); err != nil {
		t.Fatal(err)
	}

	server := &Server{History: store.Store{Root: history.Root, PiDir: root, Enabled: true}}
	server.rememberSessionPath(session.ID, filepath.Join(workspace, "moved-away.jsonl"))
	loaded, err := server.loadSession(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ID != session.ID || loaded.Pi.Path() != session.Pi.Path() {
		t.Fatalf("loaded wrong session/path: id=%q path=%q", loaded.ID, loaded.Pi.Path())
	}
	if cached := server.sessionPath(session.ID); cached != session.Pi.Path() {
		t.Fatalf("fallback did not refresh path cache: got %q want %q", cached, session.Pi.Path())
	}
}

func TestSessionPathCacheHelpers(t *testing.T) {
	server := &Server{}
	server.rememberSessionPath("session", "/sessions/session.jsonl")
	if got := server.sessionPath("session"); got != "/sessions/session.jsonl" {
		t.Fatalf("cached path = %q", got)
	}
	server.forgetSessionPath("session")
	if got := server.sessionPath("session"); got != "" {
		t.Fatalf("forgotten path = %q", got)
	}
}

func TestRemoveFromSessionIndexClearsPathCache(t *testing.T) {
	server := &Server{indexHoshi: []store.Session{{ID: "session"}}, indexPaths: map[string]string{"session": "/session.jsonl"}}
	server.removeFromSessionIndex("session")
	if got := server.sessionPath("session"); got != "" {
		t.Fatalf("deleted session path = %q", got)
	}
}

func TestRefreshZeroDoesNotScheduleIndexScan(t *testing.T) {
	server := &Server{indexLastScan: time.Now().Add(-time.Hour)}
	server.sessionIndexSnapshot("0")
	server.indexMu.Lock()
	defer server.indexMu.Unlock()
	if server.indexScanning {
		t.Fatal("refresh=0 scheduled a scan")
	}
}
