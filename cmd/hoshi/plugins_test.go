package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestPluginsListDoesNotInstallOrCreateState(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	var out, stderr bytes.Buffer
	if code := run([]string{"plugins", "list"}, nil, &out, &stderr); code != 0 {
		t.Fatalf("code %d: %s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "xerj") {
		t.Error("missing xerj")
	}
	if strings.Contains(out.String(), "ollama-model-search") {
		t.Error("removed plugin is still listed")
	}
	if _, err := os.Stat(filepath.Join(root, "hoshi", "plugins")); !os.IsNotExist(err) {
		t.Fatalf("listing created state: %v", err)
	}
}

func TestMissingPluginsOverrideLegacyFeaturePreferences(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cfg := store.Settings{WebEnabled: true, VimMode: true}
	cfg.Index.Enabled = true
	applyPluginAvailability(&cfg)
	// Web chat ships with the binary, so it is not gated by plugin presence.
	// VimMode is now built-in and not gated by any plugin.
	if !cfg.WebEnabled || !cfg.VimMode || cfg.Index.Enabled {
		t.Fatalf("plugin gating is wrong: %+v", cfg)
	}
	cfg.Index.Enabled = true
	cfg.Index.Endpoint = "https://example.com/embeddings"
	applyPluginAvailability(&cfg)
	if !cfg.Index.Enabled {
		t.Fatal("external embeddings should not require the local engine")
	}
}
