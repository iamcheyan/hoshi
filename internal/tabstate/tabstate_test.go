package tabstate

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func TestStoreLifecycleAndRecovery(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if mode := fileMode(t, filepath.Join(dir, ".hoshi", "tabstate")); runtime.GOOS != "windows" && mode != 0o700 {
		t.Fatalf("state dir mode = %o", mode)
	}

	tab := Tab{Name: "first", SessionPath: "/sessions/a", Worktree: filepath.Join(dir, "tree"), Branch: "feature/a", Status: StatusRunning}
	if err := store.Add(&tab); err != nil {
		t.Fatal(err)
	}
	if tab.ID == "" || tab.Status != StatusRunning {
		t.Fatalf("tab was not assigned stable identity: %+v", tab)
	}
	if err := store.Update(tab.ID, func(tab *Tab) error { tab.Status = StatusInitializing; return nil }); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != Version || loaded.ActiveTab != tab.ID {
		t.Fatalf("unexpected state: %+v", loaded)
	}
	if loaded.Tabs[0].Status != StatusInterrupted {
		t.Fatalf("restart recovery status = %q", loaded.Tabs[0].Status)
	}

	if err := store.Close(tab.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Reopen(tab.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Select(tab.ID); err != nil {
		t.Fatal(err)
	}
	all, err := store.List(true)
	if err != nil || len(all) != 1 || !all[0].Open {
		t.Fatalf("close/reopen/list failed: %v %+v", err, all)
	}
}

func TestCorruptStateIsNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Add(&Tab{Name: "safe"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".hoshi", "tabstate", "state.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil {
		t.Fatal("expected corruption error")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{" {
		t.Fatalf("corrupt state was overwritten: %q", data)
	}
}

func TestConcurrentUpdatesPreserveBothChanges(t *testing.T) {
	dir := t.TempDir()
	one, _ := Open(dir)
	tab := Tab{Name: "shared"}
	if err := one.Add(&tab); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s, err := Open(dir)
			if err != nil {
				t.Error(err)
				return
			}
			if err := s.Update(tab.ID, func(tab *Tab) error { tab.Name += string(rune('a' + i)); return nil }); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	state, err := one.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.Tabs[0].Name != "sharedab" && state.Tabs[0].Name != "sharedba" {
		t.Fatalf("lost concurrent update: %q", state.Tabs[0].Name)
	}
}

func TestMissingWorktree(t *testing.T) {
	dir := t.TempDir()
	store, _ := Open(dir)
	path := filepath.Join(dir, "gone")
	tab := Tab{Worktree: path}
	if err := store.Add(&tab); err != nil {
		t.Fatal(err)
	}
	missing, err := store.MissingWorktrees()
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0].ID != tab.ID {
		t.Fatalf("missing worktree detection = %+v", missing)
	}
}

func fileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}
