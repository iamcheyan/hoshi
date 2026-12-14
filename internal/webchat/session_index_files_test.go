package webchat

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestIndexRefreshesRealWorkspaceFiles(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := t.TempDir()
	h := store.Store{Root: t.TempDir(), PiDir: filepath.Join(root, "project"), Enabled: true}
	session := h.New("First", "model")
	if err := h.State(&session); err != nil {
		t.Fatal(err)
	}
	if err := session.Pi.SaveEmpty(); err != nil {
		t.Fatal(err)
	}
	s := &Server{History: store.Store{Root: h.Root, PiDir: root, Enabled: true}}
	handler := s.Handler()
	get := func(query string) ([]sessionView, string) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/api/sessions"+query, nil))
		var rows []sessionView
		if w.Code != 200 {
			t.Fatalf("HTTP %d", w.Code)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		return rows, w.Header().Get("X-Hoshi-Index-Status")
	}
	wait := func() []sessionView {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			rows, status := get("")
			if status == "ready" {
				return rows
			}
			if status == "error" || time.Now().After(deadline) {
				t.Fatalf("index status %s", status)
			}
			time.Sleep(time.Millisecond)
		}
	}
	rows := wait()
	if len(rows) != 1 || rows[0].ID != session.ID {
		t.Fatalf("initial: %+v", rows)
	}
	session.Name = "Renamed"
	if err := h.State(&session); err != nil {
		t.Fatal(err)
	}
	get("?refresh=1")
	rows = wait()
	if len(rows) != 1 || rows[0].Name != "Renamed" {
		t.Fatalf("renamed: %+v", rows)
	}
	if err := os.Remove(session.Pi.Path()); err != nil {
		t.Fatal(err)
	}
	get("?refresh=1")
	rows = wait()
	if len(rows) != 0 {
		t.Fatalf("deleted: %+v", rows)
	}
}
