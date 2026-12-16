package store

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResumeProjectionCacheRefreshAndCorruption(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	path := filepath.Join(t.TempDir(), "session.jsonl")
	header := `{"type":"session","version":3,"id":"test-id","cwd":"/project","timestamp":"2026-01-01T00:00:00Z"}` + "\n"
	message := `{"type":"message","id":"a","parentId":null,"timestamp":"2026-01-01T00:00:01Z","message":{"role":"user","content":"first"}}` + "\n"
	if err := os.WriteFile(path, []byte(header+message), 0600); err != nil {
		t.Fatal(err)
	}
	first, ok := resumeProjection(path)
	if !ok || len(first.Turns) != 1 || first.Turns[0].User != "first" || first.ListPath != path {
		t.Fatalf("bad initial projection: %+v", first)
	}
	cache := resumeCachePath(path)
	if runtime.GOOS == "windows" {
		if cache != "" {
			t.Fatal("expected uncached projection on Windows")
		}
		return
	}
	st, err := os.Stat(cache)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("cache permissions: %v %v", st, err)
	}
	second, ok := resumeProjection(path)
	if !ok || second.Turns[0].User != "first" {
		t.Fatal("cached projection failed")
	}
	summary, ok := ResumeSummary(path)
	if !ok || len(summary.Turns) != 1 || summary.Turns[0].User != "first" || summary.Turns[0].Assistant != "" {
		t.Fatal("invalid summary")
	}
	if !strings.Contains(ResumeSearchText(path), "first") {
		t.Fatal("search text missing")
	}
	if err := os.WriteFile(path, []byte(header+strings.Replace(message, "first", "second message", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	changed, ok := resumeProjection(path)
	if !ok || changed.Turns[0].User != "second message" {
		t.Fatal("source change not detected")
	}
	if err := os.WriteFile(cache, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	rebuilt, ok := resumeProjection(path)
	if !ok || rebuilt.Turns[0].User != "second message" {
		t.Fatal("corrupt cache not rebuilt")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := resumeProjection(path); ok {
		t.Fatal("deleted source matched cache")
	}
}
