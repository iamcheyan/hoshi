package main

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/pimsg"
)

var mcpSearchDefinition = chat.ToolDefinition{Name: "tool_search", Description: "Search deferred MCP tools by name or description and load matches for subsequent calls.", Sequential: true, Parameters: map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string", "description": "Search terms or exact tool name"}}, "required": []string{"query"}}}

func (m *mcpManager) search(call chat.ToolCall) (chat.ToolOutput, error) {
	var args struct {
		Query string `json:"query"`
	}
	if json.Unmarshal([]byte(call.Arguments), &args) != nil || strings.TrimSpace(args.Query) == "" {
		return chat.ToolOutput{}, errors.New("query is required")
	}
	m.deferredMu.Lock()
	defer m.deferredMu.Unlock()
	terms := strings.Fields(strings.ToLower(args.Query))
	names := make([]string, 0, len(m.deferred))
	for name, def := range m.deferred {
		haystack := strings.ToLower(name + " " + def.Description)
		for _, term := range terms {
			if strings.Contains(haystack, term) {
				names = append(names, name)
				break
			}
		}
	}
	sort.Strings(names)
	if len(names) > 10 {
		names = names[:10]
	}
	results := make([]chat.ToolDefinition, 0, len(names))
	for _, name := range names {
		m.active[name] = true
		results = append(results, m.deferred[name])
	}
	b, err := json.Marshal(results)
	return chat.ToolOutput{Text: string(b)}, err
}

func (m *mcpManager) restoreTools(messages []pimsg.Message) {
	m.deferredMu.Lock()
	defer m.deferredMu.Unlock()
	if system := pimsg.CurrentSystemMessage(messages); system != nil {
		for _, tool := range system.ToolsAdded {
			if _, ok := m.deferred[tool.Name]; ok {
				m.active[tool.Name] = true
			}
		}
	}
}

func (m *mcpManager) resetActive() {
	m.deferredMu.Lock()
	defer m.deferredMu.Unlock()
	clear(m.active)
}

func (m *mcpManager) activeDefinitions() []chat.ToolDefinition {
	m.deferredMu.Lock()
	defer m.deferredMu.Unlock()
	names := make([]string, 0, len(m.active))
	for name := range m.active {
		names = append(names, name)
	}
	sort.Strings(names)
	defs := make([]chat.ToolDefinition, 0, len(names))
	for _, name := range names {
		defs = append(defs, m.deferred[name])
	}
	return defs
}
