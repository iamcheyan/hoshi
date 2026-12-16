//go:build linux

package main

import (
	"context"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/tabs"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestCloseStopCancelsInitializationAndClosesChild(t *testing.T) {
	root := t.TempDir()
	state, err := tabstate.Open(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tab := tabstate.Tab{Name: "initializing", Worktree: root, Status: tabstate.StatusInitializing}
	if err := state.Add(&tab); err != nil {
		t.Fatal(err)
	}
	child, err := tabs.Start(context.Background(), "/bin/sh", []string{"-c", "sleep 60"}, root, nil, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &tabController{state: state, active: tab.ID, sessions: map[string]*tabs.Session{tab.ID: child}, initializing: map[string]context.CancelFunc{tab.ID: cancel}}
	c.Action("close-stop", tab.ID)
	if ctx.Err() == nil {
		t.Fatal("initialization was not canceled")
	}
	done := make(chan struct{})
	go func() { c.workers.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("child was not closed")
	}
	select {
	case <-child.Done:
	default:
		t.Fatal("child is still running")
	}
}
