package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"github.com/iamcheyan/hoshi/internal/theme"
)

func TestBusyModelRejectsChangedProvider(t *testing.T) {
	source := store.Settings{Provider: "openai", Endpoint: "https://first.example", PiProvider: ""}
	for _, changed := range []store.Settings{
		{Provider: "bedrock", Endpoint: source.Endpoint},
		{Provider: "openai", Endpoint: "https://second.example"},
		{Provider: "openai", Endpoint: source.Endpoint, PiProvider: "other"},
	} {
		a := app{cfg: changed}
		if err := a.applyBusyModel(modelChoice{id: "old-model"}, source); err == nil || !strings.Contains(err.Error(), "provider changed") {
			t.Fatalf("expected safe rejection for %+v, got %v", changed, err)
		}
	}
}

func TestBusyReadOnlyCommands(t *testing.T) {
	var out bytes.Buffer
	a := app{out: &out, lang: "en", session: store.Session{Name: "fixture"}}
	for _, words := range [][]string{{"/help"}, {"/"}, {"/think"}, {"/thinking"}, {"/style"}, {"/harness"}, {"/lang"}, {"/name"}, {"/eco"}, {"/eco", "status"}, {"/web"}} {
		out.Reset()
		if !a.busyReadOnlyCommand(words) || out.Len() == 0 {
			t.Errorf("%v was not displayed immediately", words)
		}
	}
	for _, words := range [][]string{{"/help", "extra"}, {"/think", "on"}, {"/style", "brief"}, {"/harness", "full"}, {"/lang", "ja"}, {"/name", "new"}, {"/eco", "on"}, {"/web", "off"}, {"/new"}, {"/quit"}} {
		if a.busyReadOnlyCommand(words) {
			t.Errorf("%v unexpectedly handled as read-only", words)
		}
	}
}

func TestBusyThemeAppliesAndRequestSettingsWait(t *testing.T) {
	previous := theme.Current()
	defer theme.SetTheme(previous)
	theme.SetTheme(theme.Theme{Name: "busy-test"})
	var out bytes.Buffer
	h := store.Store{}
	a := app{cfg: store.Settings{Provider: "openai", MaxInput: 1024, Thinking: chat.ThinkingOff, Harness: store.HarnessReadOnly, Style: "normal"}, history: h, session: h.New("fixture", "test.model"), out: &out, lang: "en", editor: &terminal.Editor{}}
	a.backend = replyBackend(func(ctx context.Context, req chat.Request, _ func(string)) chat.Result {
		a.editor.BusyCommand("/theme default")
		if a.cfg.Theme != "default" || theme.Current().Name != "default" {
			t.Error("theme did not apply during generation")
		}
		a.editor.BusyCommand("/think")
		a.editor.BusyCommand("/harness")
		a.editor.BusyCommand("/style")
		if strings.Contains(out.String(), "Queued command: /think") || strings.Contains(out.String(), "Queued command: /harness") || strings.Contains(out.String(), "Queued command: /style") {
			t.Error("read-only status commands were deferred")
		}
		a.editor.BusyCommand("/thinking on")
		a.editor.BusyCommand("/harness full")
		a.editor.BusyCommand("/style brief")
		if a.cfg.Thinking != chat.ThinkingOff || a.cfg.Harness != store.HarnessReadOnly || a.cfg.Style != "normal" || ctx.Err() != nil {
			t.Error("active request settings changed or request was canceled")
		}
		return chat.Result{Text: "done"}
	})
	if !a.dispatch([]terminal.Part{{Text: "test"}}) {
		t.Fatal("dispatch unexpectedly exited")
	}
	if a.cfg.Thinking != chat.ThinkingOn || a.cfg.Harness != store.HarnessFull || a.cfg.Style != "brief" {
		t.Fatalf("deferred settings not applied: thinking=%s harness=%s style=%s", a.cfg.Thinking, a.cfg.Harness, a.cfg.Style)
	}
}

func TestBusyModelAppliesOnlyAfterActiveRequest(t *testing.T) {
	var out bytes.Buffer
	h := store.Store{}
	a := app{
		cfg:     store.Settings{Provider: "openai", Endpoint: "https://models.example", Model: "first-model", MaxInput: 1024},
		history: h,
		session: h.New("fixture", "first-model"),
		out:     &out,
		lang:    "en",
		editor:  &terminal.Editor{},
	}
	var models []string
	a.backend = replyBackend(func(ctx context.Context, req chat.Request, _ func(string)) chat.Result {
		models = append(models, req.Model)
		if req.Text == "first" {
			a.editor.BusyCommand("/model second-model")
			if a.session.Model != "first-model" {
				t.Fatalf("active request model changed early: %q", a.session.Model)
			}
		}
		return chat.Result{Text: "done"}
	})
	if !a.dispatch([]terminal.Part{{Text: "first"}}) {
		t.Fatal("first dispatch unexpectedly exited")
	}
	if a.session.Model != "second-model" {
		t.Fatalf("deferred model not applied: %q", a.session.Model)
	}
	if !a.dispatch([]terminal.Part{{Text: "next"}}) {
		t.Fatal("second dispatch unexpectedly exited")
	}
	if len(models) != 2 || models[0] != "first-model" || models[1] != "second-model" {
		t.Fatalf("request models = %v, want [first-model second-model]", models)
	}
}

func TestBusyQuitCancelsAndSkipsDeferredCommands(t *testing.T) {
	for _, quit := range []string{"/quit", "/exit", "/q"} {
		t.Run(quit, func(t *testing.T) {
			var out bytes.Buffer
			h := store.Store{}
			a := app{cfg: store.Settings{Provider: "openai", MaxInput: 1024}, history: h, session: h.New("fixture", "test.model"), out: &out, lang: "en", editor: &terminal.Editor{}}
			a.backend = replyBackend(func(ctx context.Context, _ chat.Request, _ func(string)) chat.Result {
				a.editor.BusyCommand("/name changed")
				a.editor.BusyCommand("/help")
				a.editor.BusyCommand(quit + " extra")
				if ctx.Err() != nil {
					t.Error("invalid quit canceled request")
				}
				a.editor.BusyCommand(quit)
				if ctx.Err() == nil {
					t.Error("quit did not cancel request")
				}
				return chat.Result{StopReason: "interrupted", Err: ctx.Err()}
			})
			if a.dispatch([]terminal.Part{{Text: "test"}}) {
				t.Fatal("quit did not exit")
			}
			if a.session.Name != "fixture" {
				t.Fatal("deferred mutation ran on quit")
			}
			if !strings.Contains(out.String(), "Commands") || !strings.Contains(out.String(), "Queued command: /name") {
				t.Fatalf("missing immediate help or deferred notice: %q", out.String())
			}
			if len(a.session.Turns) != 1 || a.session.Turns[0].Status != "interrupted" {
				t.Fatalf("turn not saved as interrupted: %+v", a.session.Turns)
			}
		})
	}
}
