package webchat

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestOrganizationSnapshotsAndConcurrentUpdates(t *testing.T) {
	s := &Server{History: store.Store{Root: t.TempDir(), Enabled: true}}
	if err := s.updateOrganization(func(o *sessionOrganization) { o.Pinned["one"] = true; o.Groups = []string{"work"} }); err != nil {
		t.Fatal(err)
	}
	snapshot := s.loadOrganization()
	snapshot.Pinned["one"] = false
	snapshot.Groups[0] = "changed"
	if got := s.loadOrganization(); !got.Pinned["one"] || got.Groups[0] != "work" {
		t.Fatalf("snapshot aliases live state: %+v", got)
	}
	const workers, updates = 12, 10
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < updates; j++ {
				snapshot := s.loadOrganization()
				_ = snapshot.Pinned["one"]
				key := fmt.Sprintf("session-%d-%d", i, j)
				if err := s.updateOrganization(func(o *sessionOrganization) { o.Folders[key] = "work" }); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	reloaded := (&Server{History: s.History}).loadOrganization()
	if !reloaded.Pinned["one"] || len(reloaded.Folders) != workers*updates {
		t.Fatalf("organization did not persist: %+v", reloaded)
	}
	for i := range workers {
		for j := range updates {
			key := fmt.Sprintf("session-%d-%d", i, j)
			if reloaded.Folders[key] != "work" {
				t.Errorf("missing folder assignment for %s", key)
			}
		}
	}
}

func TestOrganizationFailedSaveDoesNotCommit(t *testing.T) {
	root := t.TempDir()
	s := &Server{History: store.Store{Root: root, Enabled: true}}
	_ = s.loadOrganization()
	if err := os.Mkdir(filepath.Join(root, "webchat-organization.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.updateOrganization(func(o *sessionOrganization) { o.Pinned["one"] = true }); err == nil {
		t.Fatal("expected persistence error")
	}
	if s.loadOrganization().Pinned["one"] {
		t.Fatal("failed save changed live state")
	}
}
