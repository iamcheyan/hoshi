package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTabFreshNamedPiPromptAuth(t *testing.T) {
	config := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("TAB_FRESH_TEST_KEY", "dummy-local-key")
	t.Chdir(t.TempDir())

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "fresh-model" || len(body.Messages) == 0 {
			t.Error("expected a completion for fresh-model")
		} else if last := body.Messages[len(body.Messages)-1]; last.Role != "user" || last.Content != "new prompt" {
			t.Error("missing new user prompt")
		}
		if r.Header.Get("Authorization") != "Bearer "+os.Getenv("TAB_FRESH_TEST_KEY") {
			t.Error("fresh prompt did not use the named Pi provider credential")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"fresh reply"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	dir := filepath.Join(config, "hoshi")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	registry := fmt.Sprintf(`{
		"providers":{"tab-fresh":{"api":"openai-completions","baseUrl":%q,"apiKey":"$TAB_FRESH_TEST_KEY","models":[{"id":"fresh-model"}]}},
		"hoshi":{"defaultProvider":"tab-fresh","defaultModel":"fresh-model"}
	}`, server.URL+"/v1")
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	args := []string{"--session-dir", t.TempDir(), "--stream=false", "--no-tools", "--print", "new prompt"}
	if code := run(args, nil, &out, &stderr); code != 0 || !strings.Contains(out.String(), "fresh reply") {
		t.Fatalf("fresh prompt failed: exit %d, stderr=%q", code, stderr.String())
	}
}
