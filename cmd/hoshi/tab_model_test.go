package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestTabAppReusesResolvedBasePiBackend(t *testing.T) {
	baseBackend := &testBackend{}
	base := &app{
		cfg:     store.Settings{Provider: "openai", PiProvider: "tuzi", Endpoint: "http://127.0.0.1:8765/v1/chat/completions"},
		backend: baseBackend,
		session: store.Session{Model: "tuzi-model"},
	}
	child, err := tabApp(base, tabstate.Tab{Settings: tabstate.Settings{Provider: "tuzi", Model: "tuzi-model"}}, store.Session{})
	if err != nil {
		t.Fatal(err)
	}
	if child.backend != baseBackend {
		t.Fatalf("backend = %T, want resolved base backend", child.backend)
	}
	if child.cfg.Endpoint != base.cfg.Endpoint || child.cfg.PiProvider != "tuzi" {
		t.Fatalf("resolved settings not preserved: endpoint=%q piProvider=%q", child.cfg.Endpoint, child.cfg.PiProvider)
	}
}

func TestTabAppResolvesNamedPiProviderFromRegistry(t *testing.T) {
	configHome := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("TAB_TUZI_DUMMY_KEY", "dummy-local-key")
	t.Chdir(t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+os.Getenv("TAB_TUZI_DUMMY_KEY") {
			t.Error("incorrect registry endpoint or dummy credential")
		}
		var request struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "tuzi-model" {
			t.Error("incorrect request model")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()
	hoshiDir := filepath.Join(configHome, "hoshi")
	if err := os.MkdirAll(hoshiDir, 0700); err != nil {
		t.Fatal(err)
	}
	registry := fmt.Sprintf(`{"providers":{"tuzi":{"api":"openai-completions","baseUrl":%q,"apiKey":"$TAB_TUZI_DUMMY_KEY","models":[{"id":"tuzi-model"}]} }}`, server.URL+"/v1")
	if err := os.WriteFile(filepath.Join(hoshiDir, "models.json"), []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name            string
		provider, model string
		nilBackend      bool
	}{
		{name: "different-provider", provider: "openai", model: "tuzi-model"},
		{name: "different-model", provider: "tuzi", model: "base-model"},
		{name: "nil-backend", provider: "tuzi", model: "tuzi-model", nilBackend: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := &app{
				cfg:     store.Settings{Provider: "openai", PiProvider: tc.provider, Endpoint: "http://127.0.0.1:8765/v1/chat/completions"},
				backend: &testBackend{},
				session: store.Session{Model: tc.model},
			}
			if tc.nilBackend {
				base.backend = nil
			}
			child, err := tabApp(base, tabstate.Tab{Settings: tabstate.Settings{Provider: "tuzi", Model: "tuzi-model"}}, store.Session{})
			if err != nil {
				t.Fatal(err)
			}
			if child.cfg.Endpoint != server.URL+"/v1/chat/completions" || child.cfg.PiProvider != "tuzi" || child.cfg.Model != "tuzi-model" {
				t.Fatalf("registry settings not resolved: endpoint=%q piProvider=%q", child.cfg.Endpoint, child.cfg.PiProvider)
			}
			if _, ok := child.backend.(*chat.OpenAI); !ok {
				t.Fatalf("backend = %T, want Pi OpenAI backend", child.backend)
			}
			result := child.backend.Send(context.Background(), chat.Request{Model: child.session.Model, Text: "fixture"}, nil)
			if result.Err != nil || result.Text != "ok" {
				t.Fatalf("local fixture request failed: %v", result.Err)
			}
		})
	}
}
func TestTabAppUsesRecordedOpenAISettingsWithoutSourceHistory(t *testing.T) {
	base := &app{
		cfg:     store.Settings{Provider: "openai", Endpoint: "http://127.0.0.1:8765/v1/chat/completions", Stream: true},
		backend: &testBackend{},
		session: store.Session{Model: "base-model"},
	}
	source := store.Session{Model: "source-model", Turns: []store.Turn{{User: "private history"}}}
	child, err := tabApp(base, tabstate.Tab{Settings: tabstate.Settings{Provider: "openai", Model: "tab-model"}}, source)
	if err != nil {
		t.Fatal(err)
	}
	if child.cfg.Endpoint != base.cfg.Endpoint || child.session.Model != "tab-model" {
		t.Fatalf("tab settings not applied: endpoint=%q model=%q", child.cfg.Endpoint, child.session.Model)
	}
	if len(child.session.Turns) != 0 || child.session.Pi != nil || len(base.session.Turns) != 0 {
		t.Fatal("source history was carried into tab app")
	}
	if _, ok := child.backend.(*chat.OpenAI); !ok {
		t.Fatalf("backend = %T, want OpenAI", child.backend)
	}
}

func TestTabAppFallsBackToSourceModelAndBaseProvider(t *testing.T) {
	base := &app{
		cfg:     store.Settings{Provider: "openai", Endpoint: "http://127.0.0.1:8765/v1/chat/completions"},
		backend: &testBackend{},
		session: store.Session{Model: "base-model"},
	}
	child, err := tabApp(base, tabstate.Tab{}, store.Session{Model: "source-model"})
	if err != nil {
		t.Fatal(err)
	}
	if child.session.Model != "source-model" {
		t.Fatalf("model = %q, want source fallback", child.session.Model)
	}
	if child.session.Turns != nil {
		t.Fatalf("source turns leaked: %+v", child.session.Turns)
	}
}
