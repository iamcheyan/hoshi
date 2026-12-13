package chat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func fixtureClient(server *httptest.Server) *http.Client {
	client := server.Client()
	client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		target, _ := url.Parse(server.URL + req.URL.Path)
		clone.URL = target
		return http.DefaultTransport.RoundTrip(clone)
	})
	return client
}

func TestCodexDeviceLoginFlowWithFixtures(t *testing.T) {
	polls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/accounts/deviceauth/usercode":
			json.NewEncoder(w).Encode(CodexDeviceCode{DeviceAuthID: "device", UserCode: "ABCD", Interval: 1, ExpiresIn: 10})
		case "/api/accounts/deviceauth/token":
			polls++
			if polls == 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			json.NewEncoder(w).Encode(codexPoll{AuthorizationCode: "auth-code", CodeVerifier: "verifier"})
		case "/oauth/token":
			r.ParseForm()
			if r.Form.Get("code") != "auth-code" || r.Form.Get("code_verifier") != "verifier" {
				t.Error("bad exchange form")
			}
			json.NewEncoder(w).Encode(codexTokenResponse{AccessToken: "access", RefreshToken: "refresh", ExpiresIn: 3600})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var shownURL, shownCode string
	err := codexLoginAt(context.Background(), t.TempDir(), fixtureClient(server), server.URL, func(u, c string) { shownURL, shownCode = u, c })
	if err != nil {
		t.Fatal(err)
	}
	if shownURL != server.URL+"/codex/device" || shownCode != "ABCD" || polls != 2 {
		t.Fatalf("display=%q %q polls=%d", shownURL, shownCode, polls)
	}
}

func TestCodexLogoutCancelsInFlightLogin(t *testing.T) {
	state := t.TempDir()
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/accounts/deviceauth/usercode":
			json.NewEncoder(w).Encode(CodexDeviceCode{DeviceAuthID: "device", UserCode: "CODE", Interval: 1, ExpiresIn: 10})
		case "/api/accounts/deviceauth/token":
			json.NewEncoder(w).Encode(codexPoll{AuthorizationCode: "code", CodeVerifier: "verifier"})
		case "/oauth/token":
			json.NewEncoder(w).Encode(codexTokenResponse{AccessToken: "access", RefreshToken: "refresh", ExpiresIn: 3600})
		}
	}))
	defer server.Close()
	done := make(chan error, 1)
	go func() {
		done <- codexLoginAt(context.Background(), state, fixtureClient(server), server.URL, func(string, string) { close(started) })
	}()
	<-started
	if err := DeleteCodexToken(state); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("login survived logout")
	}
	logged, _, err := CodexTokenStatus(state)
	if err != nil || logged {
		t.Fatalf("logged=%v error=%v", logged, err)
	}
}

func TestCodexTokenRefreshRotatesToken(t *testing.T) {
	state := t.TempDir()
	old := CodexToken{AccessToken: "old", RefreshToken: "refresh", ExpiresAt: time.Now().Add(-time.Hour)}
	if err := writeCodexToken(state, old); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("refresh_token") != "refresh" {
			t.Error("missing refresh token")
		}
		json.NewEncoder(w).Encode(codexTokenResponse{AccessToken: "new", RefreshToken: "rotated", ExpiresIn: 3600})
	}))
	defer server.Close()
	// Refresh is pinned to the official issuer; rewrite only inside this test client.
	client := fixtureClient(server)
	got, err := resolveCodexToken(context.Background(), state, client, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != "new" || got.RefreshToken != "rotated" {
		t.Fatalf("token not refreshed: %+v", got)
	}
}

func TestCodexErrorDoesNotExposeResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, "secret-token-value")
	}))
	defer server.Close()
	client := fixtureClient(server)
	backend := NewCodex(CodexCredentials{AccessToken: "secret"}, client)
	result := backend.sendOnce(context.Background(), Request{Model: DefaultCodexModel, Text: "hi"}, nil)
	if result.Err == nil || strings.Contains(result.Err.Error(), "secret-token-value") {
		t.Fatalf("unsafe error: %v", result.Err)
	}
}
