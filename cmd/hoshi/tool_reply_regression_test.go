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

type textBeforeToolBackend struct{}

func (textBeforeToolBackend) SupportsTools() bool { return true }

func (textBeforeToolBackend) Send(_ context.Context, req chat.Request, delta func(string)) chat.Result {
	delta("First explanation before tool.")
	call := chat.ToolCall{ID: "one", Name: "read", Arguments: `{"path":"README.md"}`}
	req.OnToolCall(call)
	req.OnToolResult(call, 0, chat.ToolOutput{Text: "file"}, nil)
	delta("Second explanation before tool.")
	call.ID = "two"
	req.OnToolCall(call)
	req.OnToolResult(call, 0, chat.ToolOutput{Text: "file"}, nil)
	delta("Final answer.")
	return chat.Result{Text: "Final answer.", StopReason: "end_turn"}
}
func TestToolCallsKeepStreamedExplanations(t *testing.T) {
	fs := &terminal.FullScreen{Out: io.Discard}
	if err := fs.Enter(); err != nil {
		t.Fatal(err)
	}
	defer fs.Leave()
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 80, 1, 24 })
	h := store.Store{}
	a := app{cfg: store.Settings{Provider: "openai", Tools: true, Harness: store.HarnessReadOnly, MaxInput: 1024, MaxOutput: 64}, history: h, session: h.New("test", "test.model"), backend: textBeforeToolBackend{}, out: v, chatWindow: v, fullScreen: fs, markdown: newReplyRenderer(80), replySize: func() (int, int) { return 80, 24 }, lang: "en"}
	a.dispatch([]terminal.Part{{Text: "hello"}})
	got := v.Transcript(80)
	for _, s := range []string{"First explanation before tool.", "Second explanation before tool.", "Final answer."} {
		if strings.Count(got, s) != 1 {
			t.Fatalf("missing or duplicate %q: %s", s, got)
		}
	}
	if !(strings.Index(got, "First explanation") < strings.Index(got, "Second explanation") && strings.Index(got, "Second explanation") < strings.Index(got, "Final answer")) {
		t.Fatal(got)
	}
}
