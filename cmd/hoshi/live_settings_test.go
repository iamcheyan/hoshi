package main

import (
	"bytes"
	"context"
	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"testing"
)

func TestLiveSettingsMenu(t *testing.T) {
	var out bytes.Buffer
	h := store.Store{}
	a := app{cfg: store.Settings{Provider: "openai", MaxInput: 1024, Style: "normal"}, history: h, session: h.New("fixture", "test.model"), editor: &terminal.Editor{}, out: &out, lang: "en"}
	a.backend = replyBackend(func(ctx context.Context, req chat.Request, _ func(string)) chat.Result {
		start := out.Len()
		next := func() terminal.BusyMenuResult {
			t.Helper()
			select {
			case m := <-a.editor.BusyMenu():
				return m
			default:
				t.Fatal("no immediate popup")
				return terminal.BusyMenuResult{}
			}
		}
		a.editor.BusyCommand("/settings")
		m := next()
		if len(m.Choices) < 6 || m.Choices[5].Search != "/style" {
			t.Fatal("settings missing")
		}
		m.Select(5)
		next().Select(0)
		if a.cfg.Style != "normal" || ctx.Err() != nil {
			t.Fatal("active request changed")
		}
		if next().Choices[5].Right == m.Choices[5].Right {
			t.Fatal("new style not visible")
		}
		for _, cmd := range []string{"/session", "/config", "/help", "/tokens", "/queue", "/theme", "/thinking", "/lang", "/harness", "/eco"} {
			a.editor.BusyCommand(cmd)
			if len(next().Choices) == 0 {
				t.Fatal(cmd)
			}
		}
		if out.Len() != start {
			t.Errorf("menu leaked into transcript: %q", out.String()[start:])
		}
		return chat.Result{Text: "done"}
	})
	if !a.dispatch([]terminal.Part{{Text: "test"}}) || a.cfg.Style != "brief" {
		t.Fatal("style not applied")
	}
}
