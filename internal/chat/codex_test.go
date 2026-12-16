package chat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/pimsg"
)

func TestCodexPayload(t *testing.T) {
	p, err := codexPayload(Request{Model: "gpt-5.6-luna", System: "be useful", Text: "hello", Thinking: ThinkingOff, MaxOutput: 2, Tools: []ToolDefinition{{Name: "read", Description: "read file", Parameters: map[string]any{"type": "object"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Store || !p.Stream || p.Instructions != "" || len(p.Input) < 2 || !strings.Contains(string(p.Input[0]), `"role":"developer"`) || p.MaxOutputTokens != 16 || len(p.Tools) != 1 {
		t.Fatalf("payload: %+v", p)
	}
	var msg codexMessage
	if err = json.Unmarshal(p.Input[1], &msg); err != nil || msg.Role != "user" || msg.Content[0].Text != "hello" {
		t.Fatalf("input %s %v", p.Input[0], err)
	}
}
func TestCodexSSE(t *testing.T) {
	wire := "event: response.output_text.delta\ndata: {\"delta\":\"Hi\"}\n\nevent: response.output_item.done\ndata: {\"item\":{\"type\":\"function_call\",\"call_id\":\"c1\",\"name\":\"read\",\"arguments\":\"{}\"}}\n\nevent: response.completed\ndata: {\"response\":{\"usage\":{\"input_tokens\":4,\"output_tokens\":2}}}\n\n"
	var got strings.Builder
	r := parseCodexSSE(strings.NewReader(wire), func(s string) { got.WriteString(s) })
	if r.Err != nil || r.Text != "Hi" || got.String() != "Hi" || r.Usage == nil || r.Usage.TotalTokens != 6 || r.StopReason != "tool_use" || len(r.ToolCalls) != 1 {
		t.Fatalf("result %+v", r)
	}
}
func TestCodexSendUsesAccountHeader(t *testing.T) {
	var auth, account, origin string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		account = r.Header.Get("ChatGPT-Account-ID")
		origin = r.Header.Get("originator")
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: response.output_text.delta\ndata: {\"delta\":\"ok\"}\n\nevent: response.completed\ndata: {\"response\":{}}\n\n")
	}))
	defer srv.Close()
	client := codexFixtureClient(srv)
	b := NewCodex(CodexCredentials{AccessToken: "secret", AccountID: "account"}, client)
	var streamed strings.Builder
	r := b.sendOnce(context.Background(), Request{Model: DefaultCodexModel, Text: "hello"}, func(s string) { streamed.WriteString(s) })
	if r.Err != nil || r.Text != "ok" || streamed.String() != "ok" || auth != "Bearer secret" || account != "account" || origin != "hoshi" {
		t.Fatalf("%+v headers=%q %q %q", r, auth, account, origin)
	}
}
func TestCodexTokenPermissionsAndDelete(t *testing.T) {
	state := t.TempDir()
	token := CodexToken{AccessToken: "private", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour)}
	if err := writeCodexToken(state, token); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(codexTokenPath(state))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
	got, err := ReadCodexToken(state)
	if err != nil || got.AccessToken != token.AccessToken {
		t.Fatalf("%+v %v", got, err)
	}
	if err = DeleteCodexToken(state); err != nil {
		t.Fatal(err)
	}
}
func TestCodexContextReplayKeepsToolHistory(t *testing.T) {
	call := pimsg.Message{Role: pimsg.RoleAssistant, Provider: CodexProvider, API: "openai-codex-responses", Model: DefaultCodexModel, StopReason: "tool_use"}
	call.SetContentBlocks([]pimsg.Content{{Type: pimsg.BlockToolCall, ID: "call1", Name: "read", Arguments: json.RawMessage(`{"path":"a"}`)}})
	result := pimsg.Message{Role: pimsg.RoleToolResult, ToolCallID: "call1"}
	result.SetContentBlocks([]pimsg.Content{{Type: pimsg.BlockText, Text: "contents"}})
	p, err := codexPayload(Request{Provider: CodexProvider, API: "openai-codex-responses", Model: DefaultCodexModel, Thinking: ThinkingOff, Text: "next", Context: []pimsg.Message{{Role: pimsg.RoleUser, Content: json.RawMessage(`"first"`)}, call, result}})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(func() []string {
		v := []string{}
		for _, x := range p.Input {
			v = append(v, string(x))
		}
		return v
	}(), "\n")
	if !strings.Contains(joined, "function_call") || !strings.Contains(joined, "function_call_output") || !strings.Contains(joined, "contents") {
		t.Fatalf("missing tool history: %s", joined)
	}
}

func TestCodexIncompleteStreamDoesNotExecuteTools(t *testing.T) {
	wire := "event: response.output_item.done\ndata: {\"item\":{\"type\":\"function_call\",\"call_id\":\"a\",\"name\":\"read\",\"arguments\":\"{}\"}}\n\nevent: response.incomplete\ndata: {\"response\":{\"incomplete_details\":{\"reason\":\"max_output_tokens\"}}}\n\n"
	result := parseCodexSSE(strings.NewReader(wire), nil)
	if result.StopReason != "max_tokens" || len(result.ToolCalls) != 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result := parseCodexSSE(strings.NewReader("event: response.output_text.delta\ndata: {\"delta\":\"partial\"}\n\n"), nil); result.Err == nil {
		t.Fatal("truncated stream accepted")
	}
}

func TestCodexCachedUsage(t *testing.T) {
	wire := "event: response.completed\ndata: {\"response\":{\"usage\":{\"input_tokens\":10,\"output_tokens\":2,\"input_tokens_details\":{\"cached_tokens\":7}}}}\n\n"
	r := parseCodexSSE(strings.NewReader(wire), nil)
	if r.Err != nil || r.Usage == nil || r.Usage.CacheReadTokens != 7 || r.Usage.UncachedInput() != 3 {
		t.Fatalf("usage: %+v", r.Usage)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func codexFixtureClient(s *httptest.Server) *http.Client {
	client := s.Client()
	client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		target, _ := url.Parse(s.URL + req.URL.Path)
		clone.URL = target
		return http.DefaultTransport.RoundTrip(clone)
	})
	return client
}
