package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/pimsg"
	pisession "github.com/iamcheyan/hoshi/internal/session"
	"github.com/iamcheyan/hoshi/internal/store"
)

type handoffBackend struct {
	requests []chat.Request
	results  []chat.Result
	fn       func(context.Context, chat.Request) chat.Result
}

func (b *handoffBackend) Send(ctx context.Context, req chat.Request, _ func(string)) chat.Result {
	b.requests = append(b.requests, req)
	if b.fn != nil {
		return b.fn(ctx, req)
	}
	result := b.results[0]
	b.results = b.results[1:]
	return result
}

func TestCreateTabHandoffUsesBoundedNoToolRequestsAndPreservesParent(t *testing.T) {
	parent := store.Session{ID: "parent", Name: "parent", Model: "test-model", Cwd: "/parent", Turns: []store.Turn{{User: "Original goal", Assistant: "working", ToolRounds: []store.ToolRound{{Calls: []store.ToolCallTrace{{Name: "read", Result: "/x.go"}}}}}, {User: "Keep this explicit instruction", Assistant: strings.Repeat("progress ", 2000)}}}
	before := parent.Turns[1].Assistant
	backend := &handoffBackend{fn: func(_ context.Context, req chat.Request) chat.Result {
		if len(req.Text) > tabHandoffMaxBytes {
			t.Errorf("input exceeds limit: %d", len(req.Text))
		}
		return chat.Result{Text: "Goal: Original goal\nProgress: working", StopReason: "stop"}
	}}
	a := &app{backend: backend, cfg: store.Settings{Provider: "openai"}, session: store.Session{Model: "test-model", Turns: []store.Turn{{User: "different current"}}}}
	got, err := a.createTabHandoff(context.Background(), parent, "/child", "snap-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Original goal") {
		t.Fatalf("handoff = %q", got)
	}
	if len(backend.requests) != 1 {
		t.Fatalf("expected one bounded call, got %d calls", len(backend.requests))
	}
	for _, req := range backend.requests {
		if len(req.Tools) != 0 || req.MaxOutput != tabHandoffMaxOutput || req.Model != "test-model" {
			t.Fatalf("unsafe or misconfigured request: %+v", req)
		}
	}
	if parent.Turns[1].Assistant != before || a.session.Turns[0].User != "different current" {
		t.Fatal("parent/current session was mutated")
	}
}

func TestCreateTabHandoffRejectsToolOutputAndFailedRequests(t *testing.T) {
	parent := store.Session{Turns: []store.Turn{{User: "goal", Assistant: "progress", ToolRounds: []store.ToolRound{{Calls: []store.ToolCallTrace{{Name: "shell", Result: "partial... truncated"}}}}}}}
	backendOK := &handoffBackend{results: []chat.Result{{Text: "checkpoint", StopReason: "stop"}}}
	if _, err := (&app{backend: backendOK}).createTabHandoff(context.Background(), parent, "/", "id"); err != nil {
		t.Fatalf("tool output prevented handoff: %v", err)
	}
	backend := &handoffBackend{results: []chat.Result{{Err: errors.New("backend down")}}}
	_, err := (&app{backend: backend, session: store.Session{Model: "model"}}).createTabHandoff(context.Background(), store.Session{Turns: []store.Turn{{User: "goal", Assistant: "progress"}}}, "/", "id")
	if err == nil || err.Error() != "backend down" {
		t.Fatalf("error = %v", err)
	}
}

func TestTabHandoffProjectedChild(t *testing.T) {
	parent, err := pisession.Create(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const goal = "  Fix `a.go`\n\tkeep API  "
	const latest = "  Only tests!\nNo commits.  "
	if _, err := parent.AppendMessage(pimsg.UserMessage(goal, nil, 1)); err != nil {
		t.Fatal(err)
	}
	id, err := parent.AppendMessage(pimsg.UserMessage("superseded", nil, 2))
	if err != nil {
		t.Fatal(err)
	}
	edit, _ := json.Marshal(map[string]string{"content": latest})
	leaf, err := parent.AppendContextEdit(id, edit)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parent.AppendMessage(pimsg.UserMessage("other branch", nil, 3)); err != nil {
		t.Fatal(err)
	}
	if err := parent.Branch(leaf); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(parent.Path())
	if err != nil {
		t.Fatal(err)
	}
	backend := &handoffBackend{results: []chat.Result{{Text: "checkpoint" + strings.Repeat("界", 3990), StopReason: "stop"}}}
	a := &app{backend: backend}
	source := store.Session{Pi: parent, Model: "snapshot-model", Turns: []store.Turn{{User: "stale turn"}}}
	path, err := a.prepareTabSession(t.Context(), source, t.TempDir(), "snap", t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(parent.Path())
	if err != nil || !reflect.DeepEqual(before, after) || parent.LeafID() != leaf {
		t.Fatal("parent changed", err)
	}
	if len(backend.requests) != 1 {
		t.Fatalf("requests: %d", len(backend.requests))
	}
	req := backend.requests[0]
	if req.Model != source.Model || req.OnMessage != nil || req.ToolHandler != nil || len(req.Context)+len(req.History)+len(req.Tools) != 0 {
		t.Fatal("unexpected request state")
	}
	child, err := pisession.OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	messages := child.Project().Messages
	if len(messages) != 1 || messages[0].Role != pimsg.RoleCustom || messages[0].CustomType != "hoshi:tab-handoff" || messages[0].Display == nil || !*messages[0].Display {
		t.Fatal("expected one visible custom handoff")
	}
	var details map[string]string
	if json.Unmarshal(messages[0].Details, &details) != nil || details["parentLeaf"] != leaf || details["parentSession"] != parent.Path() || details["snapshot"] != "snap" {
		t.Fatal("wrong handoff provenance")
	}
	for name, text := range map[string]string{"request": req.Text, "child": messages[0].Text()} {
		if len(text) > tabHandoffMaxBytes || !utf8.ValidString(text) || !strings.Contains(text, goal) || !strings.Contains(text, latest) {
			t.Errorf("%s lost verbatim instructions or exceeded budget (%d bytes)", name, len(text))
		}
		for _, excluded := range []string{"stale turn", "superseded", "other branch"} {
			if strings.Contains(text, excluded) {
				t.Errorf("%s includes %s", name, excluded)
			}
		}
	}
	for _, want := range []string{"checkpoint", "wait for a new user prompt", "verify the code"} {
		if !strings.Contains(strings.ToLower(messages[0].Text()), want) {
			t.Errorf("child missing %q", want)
		}
	}
}

func TestTabHandoffFailureDoesNotPublish(t *testing.T) {
	for name, result := range map[string]chat.Result{
		"length":    {Text: "partial", StopReason: "length"},
		"tool stop": {Text: "partial", StopReason: "tool_use"},
		"tool call": {Text: "partial", ToolCalls: []chat.ToolCall{{Name: "read"}}},
		"invalid":   {Text: "\xff"},
		"oversize":  {Text: strings.Repeat("x", tabHandoffMaxBytes+1)},
		"cancelled": {Text: "complete"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			backend := &handoffBackend{fn: func(context.Context, chat.Request) chat.Result {
				if name == "cancelled" {
					cancel()
				}
				return result
			}}
			a := &app{backend: backend}
			dir := filepath.Join(t.TempDir(), "sessions")
			source := store.Session{Turns: []store.Turn{{User: "goal"}}}
			path, err := a.prepareTabSession(ctx, source, t.TempDir(), "snap", dir, true)
			if err == nil || path != "" || len(backend.requests) != 1 {
				t.Fatalf("path=%q error=%v requests=%d", path, err, len(backend.requests))
			}
			if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected session directory: %v", err)
			}
		})
	}
}

func TestTabHandoffBoundsVerbatimFields(t *testing.T) {
	goal := "goal start\n" + strings.Repeat("界", 2000) + "\ngoal end"
	latest := "latest start\n" + strings.Repeat("語", 2000) + "\nlatest end"
	backend := &handoffBackend{results: []chat.Result{{Text: strings.Repeat("summary", 1700), StopReason: "stop"}}}
	a := &app{backend: backend}
	got, err := a.createTabHandoff(t.Context(), store.Session{Turns: []store.Turn{{User: goal}, {User: latest}}}, strings.Repeat("界", 1000), strings.Repeat("語", 1000))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{got, backend.requests[0].Text} {
		if len(text) > tabHandoffMaxBytes || !utf8.ValidString(text) {
			t.Fatalf("invalid budget or encoding: %d", len(text))
		}
		for _, field := range []string{goal, latest} {
			bounded := trimTabHandoff(field, tabHandoffFieldBytes)
			if len(bounded) > tabHandoffFieldBytes || !strings.Contains(text, bounded) {
				t.Fatal("lost bounded verbatim field")
			}
		}
	}
}

func TestTabHandoffEmptyTabsDoNotCallBackend(t *testing.T) {
	for _, fork := range []bool{false, true} {
		t.Run(fmt.Sprint(fork), func(t *testing.T) {
			backend := &handoffBackend{fn: func(context.Context, chat.Request) chat.Result {
				t.Fatal("unexpected backend call")
				return chat.Result{}
			}}
			a := &app{backend: backend}
			path, err := a.prepareTabSession(t.Context(), store.Session{}, t.TempDir(), "", t.TempDir(), fork)
			if err != nil {
				t.Fatal(err)
			}
			child, err := pisession.OpenReadOnly(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(child.Project().Messages) != 0 || !store.IsHoshiPiSession(child) {
				t.Fatal("empty child has conversation or lacks ownership")
			}
		})
	}
}

func TestCreateTabHandoffCancellationAndIncompleteOutput(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (&app{}).createTabHandoff(ctx, store.Session{}, "/", "id"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error = %v", err)
	}
	backend := &handoffBackend{results: []chat.Result{{Text: "partial", StopReason: "max_tokens"}}}
	_, err := (&app{backend: backend, session: store.Session{Model: "model"}}).createTabHandoff(context.Background(), store.Session{Turns: []store.Turn{{User: "goal", Assistant: "progress"}}}, "/", "id")
	if err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("incomplete output error = %v", err)
	}
}

func TestPrepareTabSessionBlankDoesNotInheritParentOrEmptyModel(t *testing.T) {
	dir := t.TempDir()
	sessionDir := filepath.Join(dir, "sessions")
	parentMgr, err := pisession.Create(dir, sessionDir, pisession.NewSessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parentMgr.AppendCustom("hoshi:session", nil); err != nil {
		t.Fatal(err)
	}
	if err := parentMgr.SaveEmpty(); err != nil {
		t.Fatal(err)
	}
	source := store.Session{
		ListPath: parentMgr.Path(),
		Pi:       parentMgr,
		Turns:    []store.Turn{{User: "goal", Assistant: "progress"}},
	}
	a := &app{cfg: store.Settings{Provider: "openai"}}
	blankPath, err := a.prepareTabSession(context.Background(), source, dir, "snap-blank", sessionDir, false)
	if err != nil {
		t.Fatal(err)
	}
	blankMgr, err := pisession.Open(blankPath)
	if err != nil {
		t.Fatal(err)
	}
	if blankMgr.Header().ParentSession != "" {
		t.Fatalf("blank tab inherited ParentSession: %q", blankMgr.Header().ParentSession)
	}
	if blankMgr.ContextState().Model != nil {
		t.Fatalf("blank tab without model wrote model_change: %+v", blankMgr.ContextState().Model)
	}
	for _, entry := range blankMgr.ActiveBranch() {
		if entry.Type == pisession.TypeCustom && entry.CustomType == "hoshi:tab" {
			var parsed struct {
				Data map[string]string `json:"data"`
			}
			if err := json.Unmarshal(entry.Raw, &parsed); err != nil {
				t.Fatal(err)
			}
			if parsed.Data["parentSession"] != "" || parsed.Data["parentLeaf"] != "" {
				t.Fatalf("blank tab inherited parent metadata: %+v", parsed.Data)
			}
		}
	}
}
