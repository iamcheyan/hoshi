package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestTabAppPiProviderRouting(t *testing.T) {
	root := t.TempDir()
	configHome := filepath.Join(root, "config")
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(root, "pi"))
	t.Setenv("ANTHROPIC_BASE_URL", "https://builtin.example/v1")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Chdir(root)

	const registry = `{"providers":{
		"anthropic":{"api":"openai-completions","baseUrl":"https://registry.example/v1","models":[{"id":"custom-model"}]},
		"openai":{"api":"openai-completions","baseUrl":"https://registry.example/v1","models":[{"id":"custom-model"}]}
	}}`
	hoshiDir := filepath.Join(configHome, "hoshi")
	if err := os.MkdirAll(hoshiDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hoshiDir, "models.json"), []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}

	const explicitEndpoint = "https://explicit.example/v1/chat/completions"
	base := &app{
		cfg:     store.Settings{Provider: "openai", Endpoint: explicitEndpoint},
		backend: chat.NewOpenAIWithReadTimeout(explicitEndpoint, false, 0),
		session: store.Session{Model: "base-model"},
	}
	for _, tc := range []struct {
		name, provider, model string
		wantProvider, wantPi  string
		wantEndpoint          string
		reuseBase             bool
	}{
		{"builtin fallback without model match", "anthropic", "claude-sonnet-4-6", "openai", "anthropic", "https://builtin.example/v1/chat/completions", false},
		{"registry match before builtin", "anthropic", "custom-model", "openai", "anthropic", "https://registry.example/v1/chat/completions", false},
		{"explicit endpoint before registry", "openai", "custom-model", "openai", "", explicitEndpoint, false},
		{"resolved backend reuse", "openai", "base-model", "openai", "", explicitEndpoint, true},
		{"canonical Bedrock backend", "amazon-bedrock", "amazon.nova-lite-v1:0", "bedrock", "bedrock", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			child, err := tabApp(base, tabstate.Tab{Settings: tabstate.Settings{Provider: tc.provider, Model: tc.model}}, store.Session{})
			if err != nil {
				t.Fatal(err)
			}
			if child.cfg.Provider != tc.wantProvider || child.cfg.PiProvider != tc.wantPi || child.session.Model != tc.model {
				t.Fatalf("got provider/Pi provider/model %q/%q/%q, want %q/%q/%q", child.cfg.Provider, child.cfg.PiProvider, child.session.Model, tc.wantProvider, tc.wantPi, tc.model)
			}
			if tc.wantEndpoint != "" && child.cfg.Endpoint != tc.wantEndpoint {
				t.Fatalf("endpoint = %q, want %q", child.cfg.Endpoint, tc.wantEndpoint)
			}
			if reused := child.backend == base.backend; reused != tc.reuseBase {
				t.Fatalf("reused base backend = %t, want %t", reused, tc.reuseBase)
			}
			if tc.wantProvider == "bedrock" {
				if _, ok := child.backend.(*chat.Bedrock); !ok {
					t.Fatalf("backend = %T, want Bedrock", child.backend)
				}
			} else if _, ok := child.backend.(*chat.OpenAI); !ok {
				t.Fatalf("backend = %T, want OpenAI", child.backend)
			}
		})
	}
}
