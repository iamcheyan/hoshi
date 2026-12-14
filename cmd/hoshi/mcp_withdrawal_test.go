package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPWithdrawnToolCannotBeCalled(t *testing.T) {
	s := testMCPServer()
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	defer httpServer.Close()
	raw, _ := json.Marshal(map[string]any{"url": httpServer.URL})
	var problems []error
	manager := loadMCPConfig(context.Background(), mcpConfig{Servers: map[string]json.RawMessage{"test": raw}}, t.TempDir(), func(err error) { problems = append(problems, err) })
	defer manager.Close()
	if len(problems) != 0 || len(manager.definitions) != 1 {
		t.Fatalf("problems=%v definitions=%v", problems, manager.definitions)
	}
	call := chat.ToolCall{Name: "mcp__test__echo", Arguments: `{"value":"before"}`}
	if _, err := manager.call(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	s.RemoveTools("echo")
	if _, err := manager.call(context.Background(), call); err == nil || !strings.Contains(err.Error(), "no longer available") {
		t.Fatalf("withdrawn tool: %v", err)
	}
}
