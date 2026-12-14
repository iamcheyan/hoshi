package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPOrchestration(t *testing.T) {
	var calls atomic.Int32
	s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "echo"}, func(ctx context.Context, _ *mcp.CallToolRequest, a echoArgs) (*mcp.CallToolResult, any, error) {
		calls.Add(1)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: a.Value}}}, nil, nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "secret"}, func(context.Context, *mcp.CallToolRequest, echoArgs) (*mcp.CallToolResult, any, error) {
		t.Error("hidden tool called")
		return nil, nil, nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "fail"}, func(context.Context, *mcp.CallToolRequest, echoArgs) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "failure"}}}, nil, nil
	})
	server := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	defer server.Close()
	raw, _ := json.Marshal(map[string]any{"url": server.URL, "exposure": "deferred", "toolExposure": map[string]string{"secret": "hidden"}})
	m := loadMCPConfig(context.Background(), mcpConfig{Servers: map[string]json.RawMessage{"test": raw}}, t.TempDir(), func(e error) { t.Error(e) })
	defer m.Close()
	call := func(args string) (chat.ToolOutput, error) {
		return m.call(context.Background(), chat.ToolCall{Name: "mcp_orchestrate", Arguments: args})
	}
	plan := `{"batches":[[{"id":"one","tool":"mcp__test__echo","arguments":{"value":"hello"},"select":"/content/0/text"}],[{"id":"two","tool":"mcp__test__echo","arguments":{"value":{"$ref":"one#"}}}]]}`
	if _, e := call(plan); e == nil {
		t.Fatal("inactive deferred tool accepted")
	}
	discovered, e := m.call(context.Background(), chat.ToolCall{Name: "mcp_discover", Arguments: `{"query":""}`})
	if e != nil || strings.Contains(discovered.Text, "secret") {
		t.Fatalf("discovery %s %v", discovered.Text, e)
	}
	out, e := call(plan)
	if e != nil || !strings.Contains(out.Text, "hello") || calls.Load() != 2 {
		t.Fatalf("result %s %v calls=%d", out.Text, e, calls.Load())
	}
	for _, p := range []string{`{"batches":[[{"id":"x","tool":"mcp__test__secret","arguments":{}}]]}`, `{"batches":[[{"id":"x","tool":"mcp__test__echo","arguments":{"value":{"$ref":"x#"}}}]]}`, `{"batches":[[{"id":"x","tool":"mcp__test__echo","arguments":{}},{"id":"x","tool":"mcp__test__echo","arguments":{}}]]}`} {
		if _, e := call(p); e == nil {
			t.Fatalf("accepted %s", p)
		}
	}
	before := calls.Load()
	out, e = call(`{"batches":[[{"id":"bad","tool":"mcp__test__fail","arguments":{"value":"x"}}],[{"id":"later","tool":"mcp__test__echo","arguments":{"value":"x"}}]]}`)
	if e != nil || !strings.Contains(out.Text, "error") || calls.Load() != before {
		t.Fatalf("failure handling %s %v", out.Text, e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = m.call(ctx, chat.ToolCall{Name: "mcp_orchestrate", Arguments: plan}); e == nil {
		t.Fatal("cancel ignored")
	}
}

func TestMCPOrchestrationParallel(t *testing.T) {
	var running, peak atomic.Int32
	s := mcp.NewServer(&mcp.Implementation{Name: "parallel", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "wait"}, func(ctx context.Context, _ *mcp.CallToolRequest, a echoArgs) (*mcp.CallToolResult, any, error) {
		n := running.Add(1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		defer running.Add(-1)
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		return &mcp.CallToolResult{}, nil, nil
	})
	server := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	defer server.Close()
	raw, _ := json.Marshal(map[string]any{"url": server.URL})
	m := loadMCPConfig(context.Background(), mcpConfig{Servers: map[string]json.RawMessage{"test": raw}}, t.TempDir(), func(e error) { t.Error(e) })
	defer m.Close()
	_, err := m.orchestrate(context.Background(), chat.ToolCall{Arguments: `{"batches":[[{"id":"a","tool":"mcp__test__wait","arguments":{"value":"a"}},{"id":"b","tool":"mcp__test__wait","arguments":{"value":"b"}}]]}`})
	if err != nil || peak.Load() < 2 {
		t.Fatalf("err=%v peak=%d", err, peak.Load())
	}
}

func TestMCPOrchestrationReportsExecutedResults(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	s.AddTool(&mcp.Tool{Name: "run", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		var a struct {
			Mode string `json:"mode"`
		}
		_ = json.Unmarshal(req.Params.Arguments, &a)
		switch a.Mode {
		case "large":
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 800000)}}}, nil
		case "fail":
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "specific failure " + strings.Repeat("x", 9000)}}}, nil
		case "wait":
			started <- struct{}{}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-release:
				return &mcp.CallToolResult{}, nil
			}
		case "number":
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(req.Params.Arguments)}}}, nil
		default:
			return &mcp.CallToolResult{StructuredContent: map[string]any{"n": nil}}, nil
		}
	})
	server := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	defer server.Close()
	raw, _ := json.Marshal(map[string]any{"url": server.URL})
	m := loadMCPConfig(context.Background(), mcpConfig{Servers: map[string]json.RawMessage{"test": raw}}, t.TempDir(), func(e error) { t.Error(e) })
	defer m.Close()
	run := func(ctx context.Context, plan string) string {
		t.Helper()
		out, err := m.orchestrate(ctx, chat.ToolCall{Arguments: plan})
		if err != nil {
			t.Fatal(err)
		}
		return out.Text
	}
	tool := `"tool":"mcp__test__run"`
	step := func(id, args string) string { return `{"id":"` + id + `",` + tool + `,"arguments":` + args + `}` }
	first := step("first", `{"mode":"ok"}`)
	out := run(context.Background(), `{"batches":[[`+first+`],[`+step("bad", `{"x":{"$ref":"first#/missing"}}`)+`]]}`)
	if !strings.Contains(out, `"id":"first"`) || !strings.Contains(out, "stop_reason") || calls.Load() != 1 {
		t.Fatalf("reference: %s", out)
	}
	out = run(context.Background(), `{"batches":[[`+step("a", `{"mode":"large"}`)+`,`+step("b", `{"mode":"large"}`)+`],[`+first+`]]}`)
	if len(out) > 2<<20 || !strings.Contains(out, "output limit exceeded") || !strings.Contains(out, `"id":"b"`) || calls.Load() != 3 {
		t.Fatalf("limit: len=%d calls=%d", len(out), calls.Load())
	}
	out = run(context.Background(), `{"batches":[[`+step("fail", `{"mode":"fail"}`)+`]]}`)
	if !strings.Contains(out, "specific failure") || len(out) > 10000 {
		t.Fatalf("business error: %s", out)
	}
	out = run(context.Background(), `{"batches":[[{"id":"nil",`+tool+`,"arguments":{},"select":"/structuredContent/n"}]]}`)
	if !strings.Contains(out, `"value":null`) {
		t.Fatalf("null: %s", out)
	}
	out = run(context.Background(), `{"batches":[[`+step("num", `{"mode":"number","n":9007199254740993}`)+`]]}`)
	if !strings.Contains(out, "9007199254740993") {
		t.Fatalf("number: %s", out)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan string, 1)
	go func() {
		out, _ := m.orchestrate(ctx, chat.ToolCall{Arguments: `{"batches":[[` + step("wait", `{"mode":"wait"}`) + `],[` + first + `]]}`})
		done <- out.Text
	}()
	<-started
	cancel()
	close(release)
	select {
	case out = <-done:
		if !strings.Contains(out, `"id":"wait"`) || !strings.Contains(out, "context canceled") {
			t.Fatalf("cancel: %s", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation hung")
	}
}
