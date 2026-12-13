package main

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

type thinkingDisplayBackend struct{}

func (thinkingDisplayBackend) SupportsTools() bool { return true }
func (thinkingDisplayBackend) Send(_ context.Context, req chat.Request, text func(string)) chat.Result {
	req.OnThinking("First thought.")
	call := chat.ToolCall{ID: "one", Name: "read", Arguments: `{"path":"README.md"}`}
	req.OnToolCall(call)
	req.OnToolResult(call, 0, chat.ToolOutput{Text: "file"}, nil)
	req.OnThinking("Second thought.")
	text("Answer.")
	return chat.Result{Text: "Answer.", StopReason: "end_turn"}
}

func TestThinkingDisplaySurvivesToolsAndFinalRender(t *testing.T) {
	fs := &terminal.FullScreen{Out: io.Discard}
	if err := fs.Enter(); err != nil {
		t.Fatal(err)
	}
	defer fs.Leave()
	window := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 80, 1, 24 })
	history := store.Store{}
	a := app{cfg: store.Settings{Provider: "openai", Thinking: chat.ThinkingOn, Tools: true, Harness: store.HarnessReadOnly, MaxInput: 1024, MaxOutput: 64}, history: history, session: history.New("test", "test.model"), backend: thinkingDisplayBackend{}, out: window, chatWindow: window, fullScreen: fs, markdown: newReplyRenderer(80), replySize: func() (int, int) { return 80, 24 }, lang: "en"}
	a.dispatch([]terminal.Part{{Text: "hello"}})
	got := window.Transcript(80)
	for _, text := range []string{"First thought.", "Second thought.", "Answer."} {
		if strings.Count(got, text) != 1 {
			t.Fatalf("missing or duplicated %q in %q", text, got)
		}
	}
	if !(strings.Index(got, "First thought.") < strings.Index(got, "Second thought.") && strings.Index(got, "Second thought.") < strings.Index(got, "Answer.")) {
		t.Fatal(got)
	}
	if strings.Contains(a.session.Turns[0].Assistant, "thought") {
		t.Fatal("thinking leaked into answer history")
	}
}
