package chat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/testutil"
)

func TestXAIDeviceLoginAndPermissions(t *testing.T) {
	state := t.TempDir()
	var polls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch r.URL.Path {
		case "/oauth2/device/code":
			if r.Form.Get("client_id") != xaiClientID {
				t.Error("wrong client")
			}
			io.WriteString(w, `{"device_code":"private","user_code":"ABCD","verification_uri":"https://accounts.x.ai/device","expires_in":10,"interval":1}`)
		case "/oauth2/token":
			polls++
			if polls == 1 {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":"authorization_pending"}`)
			} else {
				io.WriteString(w, `{"access_token":"secret","refresh_token":"refresh","expires_in":3600}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var shown string
	if e := XAILogin(context.Background(), state, fixtureClient(srv), func(u, c string) { shown = u + ":" + c }); e != nil {
		t.Fatal(e)
	}
	if shown != "https://accounts.x.ai/device:ABCD" || polls != 2 {
		t.Fatalf("display %s polls %d", shown, polls)
	}
	testutil.RequirePrivate(t, xaiTokenPath(state), false)
	testutil.RequirePrivate(t, filepath.Dir(xaiTokenPath(state)), true)
	if e := DeleteXAIToken(state); e != nil {
		t.Fatal(e)
	}
}
func TestXAIRejectsUntrustedVerification(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"device_code":"private","user_code":"ABCD","verification_uri":"https://evil.example/device","expires_in":10,"interval":1}`)
	}))
	defer srv.Close()
	if err := XAILogin(context.Background(), t.TempDir(), fixtureClient(srv), nil); err == nil {
		t.Fatal("accepted untrusted verification URI")
	}
}
func TestXAIRefreshAnd401(t *testing.T) {
	state := t.TempDir()
	if e := writeOAuthToken(xaiTokenPath(state), CodexToken{AccessToken: "old", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour)}); e != nil {
		t.Fatal(e)
	}
	var calls, refresh atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth2/token" {
			refresh.Add(1)
			r.ParseForm()
			if r.Form.Get("refresh_token") != "refresh" {
				t.Error("bad refresh")
			}
			json.NewEncoder(w).Encode(xaiResponse{AccessToken: "new", RefreshToken: "rotated", ExpiresIn: 3600})
			return
		}
		if r.URL.Path != "/v1/responses" {
			http.NotFound(w, r)
			return
		}
		n := calls.Add(1)
		if n == 1 {
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("Authorization") != "Bearer new" {
			t.Error("wrong token")
		}
		io.WriteString(w, "event: response.output_text.delta\ndata: {\"delta\":\"ok\"}\n\nevent: response.completed\ndata: {\"response\":{}}\n\n")
	}))
	defer srv.Close()
	b := &XAI{state: state, client: fixtureClient(srv)}
	var text strings.Builder
	result := b.Send(context.Background(), Request{Model: DefaultXAIModel, Text: "hi", Thinking: ThinkingOff}, func(s string) { text.WriteString(s) })
	if result.Err != nil || result.Text != "ok" || text.String() != "ok" || calls.Load() != 2 || refresh.Load() != 1 {
		t.Fatalf("result=%+v calls=%d refresh=%d", result, calls.Load(), refresh.Load())
	}
	stored, e := readXAIToken(state)
	if e != nil || stored.RefreshToken != "rotated" {
		t.Fatal("refresh token not rotated")
	}
}
func TestXAIUsesToolLoop(t *testing.T) {
	state := t.TempDir()
	if err := writeOAuthToken(xaiTokenPath(state), CodexToken{AccessToken: "access", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests == 1 {
			io.WriteString(w, "event: response.output_item.done\ndata: {\"item\":{\"type\":\"function_call\",\"call_id\":\"call1\",\"name\":\"read\",\"arguments\":\"{}\"}}\n\nevent: response.completed\ndata: {\"response\":{}}\n\n")
			return
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "function_call_output") {
			t.Error("missing tool output")
		}
		io.WriteString(w, "event: response.output_text.delta\ndata: {\"delta\":\"done\"}\n\nevent: response.completed\ndata: {\"response\":{}}\n\n")
	}))
	defer srv.Close()
	b := &XAI{state: state, client: fixtureClient(srv)}
	res := b.Send(context.Background(), Request{Model: DefaultXAIModel, Text: "hi", Tools: []ToolDefinition{{Name: "read", Parameters: map[string]any{"type": "object"}}}, ToolHandler: func(context.Context, ToolCall) (string, error) { return "file", nil }}, nil)
	if res.Err != nil || res.Text != "done" || requests != 2 {
		t.Fatalf("result %+v requests %d", res, requests)
	}
}
func TestXAIErrorRedactsProviderBody(t *testing.T) {
	state := t.TempDir()
	_ = writeOAuthToken(xaiTokenPath(state), CodexToken{AccessToken: "private", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour)})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403); io.WriteString(w, "private") }))
	defer srv.Close()
	b := &XAI{state: state, client: fixtureClient(srv)}
	r := b.Send(context.Background(), Request{Text: "hi", Model: DefaultXAIModel}, nil)
	if r.Err == nil || strings.Contains(r.Err.Error(), "private") {
		t.Fatal("unsafe or missing error")
	}
}
