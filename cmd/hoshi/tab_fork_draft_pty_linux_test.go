//go:build linux

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/pimsg"
	pisession "github.com/iamcheyan/hoshi/internal/session"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestForkDraftTabsPTY(t *testing.T) {
	t.Setenv("HOSHI_SHARED_TABS", "1") // inspect the persistent layout
	type request struct {
		Messages []struct {
			Role, Content string
		}
	}
	isHandoff := func(r request) bool {
		return len(r.Messages) > 0 && strings.Contains(r.Messages[0].Content, "Summarize session handoffs")
	}
	requests := make(chan request, 20)
	parentGate := make(chan struct{})
	releaseParent := sync.OnceFunc(func() { close(parentGate) })
	var failHandoff atomic.Bool
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var q request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		requests <- q
		if isHandoff(q) {
			if failHandoff.Swap(false) {
				http.Error(w, "fixture handoff failure", http.StatusBadRequest)
				return
			}
			draftPTYReply(w, "fixture-handoff-context")
			return
		}
		if len(q.Messages) > 0 && q.Messages[len(q.Messages)-1].Content == "parent-checkpoint-one" {
			<-parentGate
		}
		draftPTYReply(w, "fixture-fork-reply")
	}))
	defer backend.Close()
	defer releaseParent()
	p := newDraftTabPTY(t, backend.URL)
	waitTab := func(index int, ready func(tabstate.Tab) bool) tabstate.Tab {
		t.Helper()
		var list []tabstate.Tab
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			var err error
			list, err = p.state.List(true)
			if err != nil {
				t.Fatal(err)
			}
			if len(list) > index && ready(list[index]) {
				return list[index]
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("tab %d not ready: %+v\n%s", index, list, p.mustRun("capture-pane", "-p"))
		return tabstate.Tab{}
	}
	awaitRequest := func() request {
		t.Helper()
		select {
		case q := <-requests:
			return q
		case <-time.After(8 * time.Second):
			t.Fatalf("no model request: %s", p.mustRun("capture-pane", "-p"))
			return request{}
		}
	}
	awaitHandoff := func(included, excluded string) {
		t.Helper()
		q := awaitRequest()
		if !isHandoff(q) {
			t.Fatalf("expected handoff, got %+v", q)
		}
		text := q.Messages[len(q.Messages)-1].Content
		if !strings.Contains(text, included) || (excluded != "" && strings.Contains(text, excluded)) {
			t.Fatalf("handoff used the wrong checkpoint: %s", text)
		}
	}
	awaitPrompt := func(want string, hasHandoff bool) {
		t.Helper()
		q := awaitRequest()
		if isHandoff(q) || len(q.Messages) == 0 || q.Messages[len(q.Messages)-1].Content != want {
			t.Fatalf("expected prompt %q, got %+v", want, q)
		}
		handoffs := 0
		for _, m := range q.Messages {
			if strings.Contains(m.Content, "fixture-handoff-context") {
				handoffs++
			}
		}
		if hasHandoff && handoffs != 1 || !hasHandoff && handoffs != 0 {
			t.Fatalf("prompt %q received %d handoffs", want, handoffs)
		}
	}
	assertGit := func(count int) {
		t.Helper()
		if refs, worktrees := p.refs(), p.worktrees(); strings.Count(refs, "hoshi/fork-") != count || strings.Count(worktrees, "\nworktree ") != count {
			t.Fatalf("want %d fork resources, got refs %q, worktrees %q", count, refs, worktrees)
		}
	}
	assertQuiet := func() {
		t.Helper()
		select {
		case q := <-requests:
			t.Fatalf("unexpected model request: %+v", q)
		default:
		}
	}
	submit := func(text string) {
		t.Helper()
		p.keys("i")
		p.typeText(text)
		p.keys("Enter")
	}
	idle := func(tab tabstate.Tab) bool { return tab.Status == tabstate.StatusIdle }
	settled := func(tab tabstate.Tab) bool { return idle(tab) && tab.Leaf != "" }
	draft := func(tab tabstate.Tab) bool {
		return idle(tab) && tab.Fork && tab.DraftSource == p.work && tab.Worktree == "" && tab.SessionPath == ""
	}

	p.start()
	submit("parent-checkpoint-one")
	awaitPrompt("parent-checkpoint-one", false)
	p.keys("M-f")
	waitTab(1, draft)
	assertGit(0)
	assertQuiet()
	releaseParent()
	parent := waitTab(0, settled)
	alt := waitTab(1, func(tab tabstate.Tab) bool { return draft(tab) && tab.CheckpointTab == "" })
	if alt.ParentSession != parent.SessionPath || alt.ParentLeaf != parent.Leaf {
		t.Fatal("Alt+F failed to pin the completed parent checkpoint")
	}

	p.keys("M-Left")
	submit("later-parent-message")
	awaitPrompt("later-parent-message", false)
	later := waitTab(0, func(tab tabstate.Tab) bool { return settled(tab) && tab.Leaf != parent.Leaf })
	p.keys("M-Right")
	p.restart()
	if restored := waitTab(1, draft); restored.ID != alt.ID || restored.ParentLeaf != parent.Leaf {
		t.Fatal("restored draft lost its checkpoint")
	}
	assertGit(0)
	assertQuiet()

	failHandoff.Store(true)
	submit("alt-fork-first-prompt")
	awaitHandoff("parent-checkpoint-one", "later-parent-message")
	p.waitText("Draft kept for retry")
	failed := waitTab(1, func(tab tabstate.Tab) bool { return tab.Status == tabstate.StatusFailed })
	assertGit(1)
	assertQuiet()
	p.keys("i", "Enter")
	awaitHandoff("parent-checkpoint-one", "later-parent-message")
	awaitPrompt("alt-fork-first-prompt", true)
	activated := waitTab(1, settled)
	if activated.ID != failed.ID || activated.Snapshot != failed.Snapshot || activated.ParentLeaf != parent.Leaf {
		t.Fatal("retry changed the fork identity, snapshot or checkpoint")
	}
	assertGit(1)

	p.keys("M-Left")
	submit("/tabfork")
	slash := waitTab(2, draft)
	if slash.ParentLeaf != later.Leaf {
		t.Fatal("/tabfork did not use the current parent checkpoint")
	}
	assertGit(1)
	assertQuiet()
	p.waitScreen("second fork editor", func(s string) bool {
		return strings.Count(strings.SplitN(s, "\n", 2)[0], "Fork") == 2 && strings.Contains(s, "Ask a question") && !strings.Contains(s, "fixture-fork-reply")
	})
	submit("slash-fork-first-prompt")
	awaitHandoff("later-parent-message", "alt-fork-first-prompt")
	awaitPrompt("slash-fork-first-prompt", true)
	waitTab(2, settled)
	assertGit(2)

	// Pick a historical session in the real reader, then append to that source
	// before submitting. The selected leaf, including external Pi, stays fixed.
	external, err := pisession.Create(p.work, p.sessions)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = external.AppendSessionInfo("historical-fork-choice"); err != nil {
		t.Fatal(err)
	}
	if _, err = external.AppendModelChange("openai", "draft-fixture"); err != nil {
		t.Fatal(err)
	}
	leaf, err := external.AppendMessage(pimsg.UserMessage("historical-goal", nil, time.Now().UnixMilli()))
	if err != nil {
		t.Fatal(err)
	}
	submit("/resume --all")
	p.waitText("historical-fork-choice")
	p.typeText("historical-fork-choice")
	p.keys("C-t")
	historical := waitTab(3, func(tab tabstate.Tab) bool { return idle(tab) && tab.Fork && tab.Worktree == "" })
	if historical.ParentLeaf != leaf || historical.ParentSession != external.Path() {
		t.Fatalf("expected historical checkpoint %q in %q, got %+v", leaf, external.Path(), historical)
	}
	if _, err = external.AppendMessage(pimsg.UserMessage("after-historical-selection", nil, time.Now().UnixMilli())); err != nil {
		t.Fatal(err)
	}
	assertGit(2)
	assertQuiet()
	p.waitScreen("historical fork editor", func(s string) bool {
		return strings.Count(strings.SplitN(s, "\n", 2)[0], "Fork") == 3 && strings.Contains(s, "Ask a question") && !strings.Contains(s, "fixture-fork-reply")
	})
	submit("historical-fork-first-prompt")
	awaitHandoff("historical-goal", "after-historical-selection")
	awaitPrompt("historical-fork-first-prompt", true)
	waitTab(3, settled)
	assertGit(3)

	const task = `--help @missing "keep these quotes"`
	command := filepath.Join(p.dir, "task-command")
	p.write(command, "/tabfork "+task)
	failHandoff.Store(true)
	p.keys("i")
	p.mustRun("load-buffer", command)
	p.mustRun("paste-buffer", "-p", "-r", "-d")
	p.keys("Enter")
	awaitHandoff("historical-fork-first-prompt", "after-historical-selection")
	taskFailed := waitTab(4, func(tab tabstate.Tab) bool { return tab.Status == tabstate.StatusFailed })
	assertGit(4)
	assertQuiet()
	p.keys("M-r")
	awaitHandoff("historical-fork-first-prompt", "after-historical-selection")
	awaitPrompt(task, true)
	taskTab := waitTab(4, settled)
	if taskTab.Snapshot != taskFailed.Snapshot {
		t.Fatal("eager fork retry created another snapshot")
	}
	assertGit(4)
	assertQuiet()

	p.restart()
	p.waitText(task)
	submit("resumed-task-tab-prompt")
	awaitPrompt("resumed-task-tab-prompt", true)
	if resumed := waitTab(4, func(tab tabstate.Tab) bool { return settled(tab) && tab.Leaf != taskTab.Leaf }); resumed.SessionPath != taskTab.SessionPath {
		t.Fatal("restored fork started another session")
	}
	assertGit(4)
	assertQuiet()
}
