package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/testutil"
)

func TestResumeProjectionCacheRefreshAndCorruption(t *testing.T) {
	for _, cached := range []bool{true, false} {
		t.Run(fmt.Sprintf("cached=%t", cached), func(t *testing.T) {
			root := testutil.CacheDir(t)
			if !cached {
				if err := os.MkdirAll(root, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "hoshi"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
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
			if cached {
				testutil.RequirePrivate(t, cache, false)
			} else if cache != "" {
				t.Fatal("cache should be unavailable")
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
			if cached {
				if err := os.WriteFile(cache, []byte("broken"), 0600); err != nil {
					t.Fatal(err)
				}
				rebuilt, ok := resumeProjection(path)
				if !ok || rebuilt.Turns[0].User != "second message" {
					t.Fatal("corrupt cache not rebuilt")
				}
				if data, err := os.ReadFile(cache); err != nil || !json.Valid(data) {
					t.Fatal("cache file was not repaired")
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if _, ok := resumeProjection(path); ok {
				t.Fatal("deleted source matched cache")
			}
		})
	}
}

func TestResumeCacheRejectsSharedParent(t *testing.T) {
	root := testutil.CacheDir(t)
	parent := filepath.Join(root, "hoshi")
	if err := os.MkdirAll(parent, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0755); err != nil {
		t.Fatal(err)
	}
	unchanged := testutil.UnchangedPermissions(t, parent)
	if got := resumeCachePath("session.jsonl"); got != "" {
		t.Fatalf("accepted untrusted cache directory %q", got)
	}
	unchanged()
	mustNotExist(t, filepath.Join(parent, "resume-v1"))
}
