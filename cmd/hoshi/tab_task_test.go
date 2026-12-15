package main

import (
	"io"
	"os"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func TestTabTaskFork(t *testing.T) {
	events := tabUIEvents(t)
	a := app{out: io.Discard, session: store.Session{ListPath: "/fixture/session.jsonl"}}
	const task = `/quit --help @missing don't  change "this" C:\tmp`
	a.command("/tabfork " + task)
	a.enqueueMessage([]terminal.Part{{Text: "/tabfork --help @missing"}}, false)
	a.command("/tabfork  ")
	a.command("/tabnew invalid")
	got := events()
	if len(got) != 3 {
		t.Fatalf("expected idle, busy and bare forks, got %d", len(got))
	}
	for i, want := range []string{task, "--help @missing", ""} {
		if got[i].Action != "fork" || got[i].Task != want {
			t.Errorf("fork %d = %+v", i, got[i])
		}
	}
	if got[0].Path != a.session.ListPath || got[1].Path != "" || got[1].Leaf != "" {
		t.Fatalf("unexpected fork sources: %+v", got)
	}
}

func TestTabTaskConsumedOnce(t *testing.T) {
	t.Setenv("HOSHI_TAB_CHILD", "1")
	const task = "/quit --help @missing\n/skill:test"
	t.Setenv("HOSHI_TAB_TASK", task)
	parts := takeTabTask()
	if len(parts) != 1 || parts[0].Text != task || parts[0].FromReader {
		t.Fatalf("expected one literal text part, got %+v", parts)
	}
	if _, exists := os.LookupEnv("HOSHI_TAB_TASK"); exists || len(takeTabTask()) != 0 {
		t.Fatal("task available to tools or replayed")
	}
	t.Setenv("HOSHI_TAB_CHILD", "")
	t.Setenv("HOSHI_TAB_TASK", task)
	if len(takeTabTask()) != 0 {
		t.Fatal("task accepted outside tab child")
	}
}
