package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestChildCloseRequestAndStopPreserveData(t *testing.T) {
	root := t.TempDir()
	session := filepath.Join(root, "session.jsonl")
	if err := os.WriteFile(session, []byte("session"), 0600); err != nil {
		t.Fatal(err)
	}
	st := tabstate.NewWindow(root)
	tab := tabstate.Tab{Name: "running", Worktree: root, SessionPath: session, Status: tabstate.StatusInitializing}
	if err := st.Add(&tab); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &tabController{state: st, active: tab.ID, initializing: map[string]context.CancelFunc{tab.ID: cancel}}
	c.event(tabEvent{Action: "close", ID: tab.ID})
	if got := c.TakeClose(); got != tab.ID {
		t.Fatalf("close request = %q", got)
	}
	if got := c.TakeClose(); got != "" {
		t.Fatalf("close request repeated: %q", got)
	}
	before, _ := c.lookup(tab.ID)
	if !before.Open {
		t.Fatal("request closed tab without confirmation")
	}
	c.Action("close-stop", tab.ID)
	if !c.quit {
		t.Fatal("closing the last tab must exit the host")
	}
	if ctx.Err() == nil {
		t.Fatal("initialization not canceled")
	}
	after, err := c.lookup(tab.ID)
	if err != nil || after.Open || after.SessionPath != session || after.Worktree != root {
		t.Fatalf("tab metadata: %+v, %v", after, err)
	}
	if _, err := os.Stat(session); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
}
