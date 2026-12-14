package main

import (
	"sync"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
)

func TestMCPDeferredConcurrentSearchAndSnapshot(t *testing.T) {
	m := &mcpManager{
		deferred: map[string]chat.ToolDefinition{
			"mcp__server__echo": {Name: "mcp__server__echo", Description: "echo"},
		},
		active: map[string]bool{},
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if _, err := m.search(chat.ToolCall{Arguments: `{"query":"echo"}`}); err != nil {
					t.Error(err)
				}
				_ = m.activeDefinitions()
				m.restoreTools(nil)
			}
		}()
	}
	wg.Wait()
	if got := m.activeDefinitions(); len(got) != 1 || got[0].Name != "mcp__server__echo" {
		t.Fatalf("unexpected active definitions: %+v", got)
	}
}
