package chat

import (
	"context"
	"testing"
)

func TestDynamicToolsAvailableOnNextModelCall(t *testing.T) {
	active := false
	rounds := 0
	req := Request{Tools: []ToolDefinition{{Name: "tool_search", Sequential: true}}, AdditionalTools: func() []ToolDefinition {
		if active {
			return []ToolDefinition{{Name: "deferred"}}
		}
		return nil
	}, ToolHandler: func(_ context.Context, c ToolCall) (string, error) {
		if c.Name == "tool_search" {
			active = true
		}
		return "ok", nil
	}}
	result := runToolLoop(context.Background(), req, nil, func(_ context.Context, r Request, _ func(string)) Result {
		rounds++
		switch rounds {
		case 1:
			if len(r.Tools) != 1 {
				t.Fatalf("initial tools: %v", r.Tools)
			}
			return Result{StopReason: "tool_use", ToolCalls: []ToolCall{{ID: "1", Name: "tool_search", Arguments: `{}`}}}
		case 2:
			if len(r.Tools) != 2 || r.Tools[1].Name != "deferred" {
				t.Fatalf("updated tools: %v", r.Tools)
			}
			return Result{StopReason: "tool_use", ToolCalls: []ToolCall{{ID: "2", Name: "deferred", Arguments: `{}`}}}
		default:
			return Result{Text: "done", StopReason: "stop"}
		}
	})
	if result.Err != nil || rounds != 3 || result.Text != "done" {
		t.Fatalf("result=%+v rounds=%d", result, rounds)
	}
}
