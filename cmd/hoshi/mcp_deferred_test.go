package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestDeferredMCPDiscovery(t *testing.T) {
	server := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return testMCPServer() }, nil))
	defer server.Close()
	raw, _ := json.Marshal(map[string]any{"url": server.URL, "exposure": "deferred"})
	var problems []error
	m := loadMCPConfig(context.Background(), mcpConfig{Servers: map[string]json.RawMessage{"test": raw}}, t.TempDir(), func(err error) { problems = append(problems, err) })
	defer m.Close()
	if len(problems) != 0 || len(m.definitions) != 3 || m.definitions[2].Name != "tool_search" {
		t.Fatalf("problems=%v definitions=%v", problems, m.definitions)
	}
	if _, err := m.call(context.Background(), chat.ToolCall{Name: "tool_search", Arguments: `{"query":"missing"}`}); err != nil || len(m.activeDefinitions()) != 0 {
		t.Fatal(err)
	}
	if _, err := m.call(context.Background(), chat.ToolCall{Name: "tool_search", Arguments: `{"query":"echo"}`}); err != nil || len(m.activeDefinitions()) != 1 {
		t.Fatal(err)
	}
	out, err := m.call(context.Background(), chat.ToolCall{Name: "mcp__test__echo", Arguments: `{"value":"hello"}`})
	if err != nil || out.Text == "" {
		t.Fatalf("%v %v", out, err)
	}
}
