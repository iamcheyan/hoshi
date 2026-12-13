package chat

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPiModelLoadAndAuthenticatedRequest(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("incorrect request routing or authentication")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer s.Close()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("PI_FIXTURE_KEY", "fixture-key")
	data := fmt.Sprintf(`{"providers":{"fixture":{"baseUrl":%q,"api":"openai-completions","apiKey":"$PI_FIXTURE_KEY","models":[{"id":"fixture-model"}]}}}`, s.URL+"/v1")
	if err := os.MkdirAll(filepath.Join(dir, "hoshi"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hoshi", "models.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	models, err := LoadPiModels()
	if err != nil || len(models) != 1 {
		t.Fatalf("load failed: %v", err)
	}
	b, err := NewPiModelBackend(models[0], false, 0)
	if err != nil {
		t.Fatal(err)
	}
	result := b.Send(context.Background(), Request{Model: "fixture-model", Text: "hello"}, nil)
	if result.Err != nil || result.Text != "ok" {
		t.Fatalf("request failed: %v", result.Err)
	}
}

func TestHoshiModelDefaultsLoadFromHoshiRegistry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	hoshiDir := filepath.Join(dir, "hoshi")
	if err := os.MkdirAll(hoshiDir, 0700); err != nil {
		t.Fatal(err)
	}
	registry := `{"providers":{"fixture":{"api":"openai-completions","baseUrl":"http://127.0.0.1:9000/v1","models":[{"id":"fixture-model"}]}},"hoshi":{"defaultProvider":"fixture","defaultModel":"fixture-model"}}`
	if err := os.WriteFile(filepath.Join(hoshiDir, "models.json"), []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	defaults, err := LoadHoshiModelDefaults()
	if err != nil || defaults.Provider != "fixture" || defaults.Model != "fixture-model" {
		t.Fatalf("Hoshi defaults = %+v, %v", defaults, err)
	}
	endpoint, ok := PiProviderEndpointFromRegistry("fixture")
	if !ok || endpoint != "http://127.0.0.1:9000/v1/chat/completions" {
		t.Fatalf("registry endpoint = %q, %v", endpoint, ok)
	}
}

func TestPiUnsupportedProtocolDoesNotSend(t *testing.T) {
	_, err := NewPiModelBackend(PiModel{API: "openai-responses", Endpoint: "http://127.0.0.1:1234/v1/chat/completions"}, false, 0)
	if err == nil {
		t.Fatal("unsupported protocol accepted")
	}
}
