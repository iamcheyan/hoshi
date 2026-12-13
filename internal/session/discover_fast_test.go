package session

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestFindUniqueLocalID(t *testing.T) {
	dir, cwd := t.TempDir(), t.TempDir()
	put := func(name, id, project string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(fmt.Sprintf("{\"type\":\"session\",\"id\":%q,\"cwd\":%q}\n{bad body\n", id, project)), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	want := put("a.jsonl", "exact-id", cwd)
	put("b.jsonl", "other", cwd)
	if got := FindUniqueLocalID(dir, "exact-id", cwd); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := FindUniqueLocalID(dir, "exact", cwd); got != "" {
		t.Fatalf("prefix matched: %q", got)
	}
	if got := FindUniqueLocalID(dir, "exact-id", t.TempDir()); got != "" {
		t.Fatalf("foreign matched: %q", got)
	}
	put("c.jsonl", "exact-id", cwd)
	if got := FindUniqueLocalID(dir, "exact-id", cwd); got != "" {
		t.Fatalf("ambiguous matched: %q", got)
	}
}
