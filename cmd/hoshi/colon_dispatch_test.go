package main

import (
	"bytes"
	"context"
	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"testing"
)

func TestColonDispatchBySource(t *testing.T) {
	var out bytes.Buffer
	h := store.Store{}
	a := app{cfg: store.Settings{Provider: "openai", MaxInput: 1024}, history: h, session: h.New("fixture", "model"), editor: &terminal.Editor{ModalEditing: true}, out: &out, lang: "en"}
	var got string
	a.backend = replyBackend(func(_ context.Context, r chat.Request, _ func(string)) chat.Result {
		got = r.Text
		return chat.Result{Text: "ok"}
	})
	for _, s := range []string{"/q", ":q", "//example", "/tmp", "/settings"} {
		got = ""
		if !a.dispatch([]terminal.Part{{Text: s}}) || got != s {
			t.Errorf("INSERT %q delivered %q", s, got)
		}
	}
	if a.dispatch([]terminal.Part{{Text: "/q", FromReader: true}}) {
		t.Error("reader quit not dispatched")
	}
}
