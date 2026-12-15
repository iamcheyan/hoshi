package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func TestExternalPiTranscriptCleanMode(t *testing.T) {
	window := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 100, 1, 20 })
	a := &app{lang: "en", chatWindow: window, editor: &terminal.Editor{ReadOnlyToolsExpanded: true}, session: store.Session{ExternalPi: true, Turns: []store.Turn{{ToolRounds: []store.ToolRound{{Calls: []store.ToolCallTrace{{ID: "1", Name: "read", Arguments: `{"path":"fixture.txt"}`, Result: "distinct tool output"}}}}}}}}
	for _, clean := range []bool{true, false, true} {
		window.ToggleFocusedTools()
		text := a.browseTranscript(100)
		if strings.Contains(text, "Tool activity") != clean || strings.Contains(text, "distinct tool output") == clean {
			t.Fatalf("clean=%v: %q", clean, text)
		}
	}
}

func TestExternalPiPendingToolReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pi.jsonl")
	source := `{"type":"session","version":3,"id":"external"}
{"type":"message","id":"u","message":{"role":"user","content":"question"}}
{"type":"message","id":"a","parentId":"u","message":{"role":"assistant","content":[{"type":"toolCall","id":"call","name":"read","arguments":{"path":"fixture.txt"}}],"stopReason":"toolUse"}}
`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	session, err := store.OpenPiPath(path)
	if err != nil {
		t.Fatal(err)
	}
	window := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 100, 1, 20 })
	window.ToggleFocusedTools()
	a := &app{lang: "en", chatWindow: window}
	a.replayActivities(session.Turns[0])
	text := window.Transcript(100)
	if !strings.Contains(text, "running 1") || strings.Contains(text, "✓") {
		t.Fatalf("pending call rendered as completed: %q", text)
	}
	for _, name := range []string{"read", "bash"} {
		window := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 100, 1, 20 })
		a.chatWindow = window
		turn := session.Turns[0]
		turn.ToolRounds[0].Calls[0].Name = name
		a.replayActivities(turn)
		if text := window.Transcript(100); strings.Contains(text, "✓") {
			t.Errorf("pending %s displayed success in normal mode: %q", name, text)
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"message","id":"r","parentId":"a","message":{"role":"toolResult","toolCallId":"call","content":""}}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	a.session = session
	a.refreshExternalPi()
	window = terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 100, 1, 20 })
	window.ToggleFocusedTools()
	a.chatWindow = window
	a.replayActivities(a.session.Turns[0])
	text = window.Transcript(100)
	if strings.Contains(text, "running") || !strings.Contains(text, "✓ Tool activity") {
		t.Fatalf("empty returned result not completed: %q", text)
	}
}

func TestExternalPiTranscriptToolExpansion(t *testing.T) {
	e := &terminal.Editor{}
	a := &app{lang: "en", editor: e, session: store.Session{ExternalPi: true, Turns: []store.Turn{{User: "question", Assistant: "answer", ToolRounds: []store.ToolRound{{Calls: []store.ToolCallTrace{{ID: "1", Name: "read", Arguments: `{"path":"fixture.txt"}`, Result: "distinct tool output"}}}}}}}}
	collapsed := a.browseTranscript(100)
	if !strings.Contains(collapsed, "Read / browse") || strings.Contains(collapsed, "distinct tool output") {
		t.Fatalf("collapsed: %q", collapsed)
	}
	e.ReadOnlyToolsExpanded = true
	expanded := a.browseTranscript(100)
	if !strings.Contains(expanded, "fixture.txt") || !strings.Contains(expanded, "distinct tool output") {
		t.Fatalf("expanded: %q", expanded)
	}
}
