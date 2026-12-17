package tabstate

import (
	"path/filepath"
	"sync"
	"testing"
)

func TestStoreLifecycleAndRecovery(t *testing.T) {
	dir := t.TempDir()
	store := NewWindow(dir)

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
	if loaded.Workspace != dir || loaded.ActiveTab != tab.ID {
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

func TestConcurrentUpdatesPreserveBothChanges(t *testing.T) {
	store := NewWindow(t.TempDir())
	tab := Tab{Name: "shared"}
	if err := store.Add(&tab); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := store.Update(tab.ID, func(tab *Tab) error { tab.Name += string(rune('a' + i)); return nil }); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	state, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.Tabs[0].Name != "sharedab" && state.Tabs[0].Name != "sharedba" {
		t.Fatalf("lost concurrent update: %q", state.Tabs[0].Name)
	}
}

func TestMissingWorktree(t *testing.T) {
	dir := t.TempDir()
	store := NewWindow(dir)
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
