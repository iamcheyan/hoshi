package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestPublicWebFlagsAreRemoved(t *testing.T) {
	var out, errOut bytes.Buffer
	if got := run([]string{"--web"}, nil, &out, &errOut); got != 2 {
		t.Fatalf("run(--web) = %d, want 2", got)
	}
	if bytes.Contains(errOut.Bytes(), []byte("start the local browser chat service")) {
		t.Fatal("public web flag is still registered")
	}
}

func TestWebServiceStatusRequiresOwnedProcess(t *testing.T) {
	stateDir := t.TempDir()
	cfg := store.Settings{StateDir: stateDir, WebAddr: "127.0.0.1:8765"}
	if err := os.WriteFile(filepath.Join(stateDir, "web-service.json"), []byte(`{"pid":1,"address":"127.0.0.1:8765"}
`), 0600); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: cfg}
	if got := a.webServiceStatus(); got != "Web service: stopped · http://127.0.0.1:8765/" {
		t.Fatalf("stale service status = %q", got)
	}
}

func TestPiQualifiedModelAndWebServiceBackendResolution(t *testing.T) {
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	hoshiDir := filepath.Join(configHome, "hoshi")
	if err := os.MkdirAll(hoshiDir, 0700); err != nil {
		t.Fatal(err)
	}
	registry := `{"providers":{"splash-local":{"api":"openai-completions","baseUrl":"http://127.0.0.1:8002/v1","apiKey":"local","models":[{"id":"mlx-community/Qwen4-35B-A3B-6bit"}]}}}`
	if err := os.WriteFile(filepath.Join(hoshiDir, "models.json"), []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"--model", "splash-local/mlx-community/Qwen4-35B-A3B-6bit", "--current-model"}, nil, &out, &errOut); code != 0 || out.String() != "mlx-community/Qwen4-35B-A3B-6bit\n" {
		t.Fatalf("qualified --model = code %d out=%q err=%q", code, out.String(), errOut.String())
	}
	cfg := store.Settings{Provider: "openai", PiProvider: "splash-local", Endpoint: "http://127.0.0.1:8004/v1/chat/completions"}
	resolved, backend, err := webServiceBackendForModel(cfg, "mlx-community/Qwen4-35B-A3B-6bit")
	if err != nil || backend == nil || resolved.Endpoint != "http://127.0.0.1:8002/v1/chat/completions" {
		t.Fatalf("webServiceBackendForModel = endpoint=%q backend=%v err=%v", resolved.Endpoint, backend, err)
	}
}
