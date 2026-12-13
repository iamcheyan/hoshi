package chat

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type codexCatalogTransport func(*http.Request) (*http.Response, error)

func (f codexCatalogTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCodexModelsCatalog(t *testing.T) {
	state := t.TempDir()
	if err := writeCodexToken(state, CodexToken{AccessToken: "fixture", RefreshToken: "refresh", AccountID: "account", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: codexCatalogTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "chatgpt.com" || r.URL.Path != "/backend-api/codex/models" || r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("ChatGPT-Account-ID") != "account" {
			t.Error("incorrect catalog request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"models":[{"slug":"model-a","visibility":"list"},{"slug":"hidden","visibility":"hide"},{"slug":"model-a","visibility":"list"},{"slug":"model-b","visibility":"list"}]}`)), Header: make(http.Header), Request: r}, nil
	})}
	got, err := CodexModels(context.Background(), state, client)
	if err != nil || strings.Join(got, ",") != "model-a,model-b" {
		t.Fatalf("models %v error %v", got, err)
	}
}
