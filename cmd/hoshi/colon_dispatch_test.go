package main

import (
	"bytes"
	"context"
	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"testing"
)

func TestRelativeNumberCommandCompletesLikeExOption(t *testing.T) {
	a := app{lang: "en"}
	got := a.commandSuggestions("/set rela")
	if len(got) != 2 || got[0].Value != "/set relativenumber" || got[1].Value != "/set relativenumber!" {
		t.Fatalf("completion=%#v", got)
	}
}

func TestRelativeNumberCommandUpdatesEditorSetting(t *testing.T) {
	var out bytes.Buffer
	editor := &terminal.Editor{ModalEditing: true}
	a := app{cfg: store.Settings{}, prefs: store.Store{}, editor: editor, out: &out, lang: "en"}
	if !a.command("/set relativenumber") || !a.cfg.RelativeNumber || !editor.RelativeLineNumbers {
		t.Fatal("relativenumber did not enable reader gutter")
	}
	if !a.command("/set norelativenumber") || a.cfg.RelativeNumber || editor.RelativeLineNumbers {
		t.Fatal("norelativenumber did not disable reader gutter")
	}
}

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
