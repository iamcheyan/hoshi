package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestRegisteredContextWindowReachesFooterAndCompaction(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "hoshi")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	registry := `{"hoshi":{"defaultProvider":"openai","defaultModel":"same"},"providers":{"openai":{"baseUrl":"http://localhost:1234/v1","models":[{"id":"same","contextWindow":262144}]},"other":{"baseUrl":"https://example.com/v1","models":[{"id":"same","contextWindow":200000}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load(store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	a := app{cfg: cfg, session: store.Session{Model: cfg.Model}}
	if got := a.footerView().ContextWindow; got != 262144 {
		t.Errorf("footer window = %d; want 262144", got)
	}
	if got := a.piConversation().Window; got != 262144 {
		t.Errorf("compaction window = %d; want 262144", got)
	}
	if got := strings.Join(a.footerLines(120), " "); !strings.Contains(got, "?/262k") {
		t.Errorf("footer = %q", got)
	}
	a.cfg, err = a.cfg.WithOpenAIEndpoint("https://example.com/v1/chat/completions")
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.PiProvider = "other"
	if got := a.modelContextWindow(); got != 200000 {
		t.Errorf("switched provider window = %d; want 200000", got)
	}
	a.cfg.PiProvider = "openai" // A separate endpoint must not inherit the default server's limit.
	if got := a.modelContextWindow(); got != 0 {
		t.Errorf("mismatched endpoint inherited window %d", got)
	}
}
