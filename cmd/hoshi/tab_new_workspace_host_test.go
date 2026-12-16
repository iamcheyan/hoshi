package main

import (
	"context"
	"testing"

	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestNewTabDoesNotInheritParentTranscript(t *testing.T) {
	root := t.TempDir()
	state, err := tabstate.Open(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := tabstate.Tab{Worktree: root, SessionPath: "/parent/session.jsonl", Leaf: "parent-leaf"}
	if err := state.Add(&parent); err != nil {
		t.Fatal(err)
	}
	// Prevent process startup while exercising both the host action and metadata.
	c := &tabController{state: state, root: root, ctx: context.Background(), closing: true, messages: map[string]string{}}
	c.Action("new", parent.ID)
	child, err := c.lookup(c.active)
	if err != nil {
		t.Fatal(err)
	}
	if child.ParentSession != "" || child.ParentLeaf != "" {
		t.Fatalf("new tab inherited transcript: session=%q leaf=%q", child.ParentSession, child.ParentLeaf)
	}
	if child.DraftSource != root || child.Worktree != root || child.Fork {
		t.Fatalf("new tab workspace metadata: %+v", child)
	}
}
