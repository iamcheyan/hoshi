package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPConcurrentConnections(t *testing.T) {
	var arrived atomic.Int32
	both := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if arrived.Add(1) == 2 {
			close(both)
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "mcp.json")
	data, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"a": map[string]any{"url": server.URL}, "b": map[string]any{"url": server.URL}}})
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan *mcpManager, 1)
	go func() { done <- loadMCP(ctx, path, t.TempDir(), func(error) {}) }()
	select {
	case <-both:
	case <-time.After(2 * time.Second):
		cancel()
		close(release)
		(<-done).Close()
		t.Fatal("connections did not run concurrently")
	}
	cancel()
	close(release)
	(<-done).Close()
}

func TestMCPLocalNameCollision(t *testing.T) {
	s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	for _, name := range []string{"hello-world", "hello_world"} {
		mcp.AddTool(s, &mcp.Tool{Name: name}, func(_ context.Context, _ *mcp.CallToolRequest, _ echoArgs) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: name}}}, nil, nil
		})
	}
	server := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "mcp.json")
	data, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"test": map[string]any{"url": server.URL}}})
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	m := loadMCP(context.Background(), path, t.TempDir(), func(err error) { t.Error(err) })
	defer m.Close()
	if len(m.tools) != 2 {
		t.Fatalf("tools: %v", m.tools)
	}
	for name, tool := range m.tools {
		out, err := m.call(context.Background(), chat.ToolCall{Name: name, Arguments: `{"value":"x"}`})
		if err != nil || !strings.Contains(out.Text, tool.name) {
			t.Fatalf("%s: %s %v", name, out.Text, err)
		}
	}
}
