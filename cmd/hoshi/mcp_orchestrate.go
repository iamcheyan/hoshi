package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/iamcheyan/hoshi/internal/chat"
)

var mcpDiscoverDefinition = chat.ToolDefinition{Name: "mcp_discover", Description: "Discover available MCP tools and activate returned deferred tools. Filter by name or description.", Sequential: true, Parameters: map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}, "additionalProperties": false}}
var mcpOrchestrateDefinition = chat.ToolDefinition{Name: "mcp_orchestrate", Description: "Run batches of MCP tool calls; steps within a batch run concurrently. Reference earlier batch results using {\"$ref\":\"step-id#/JSON/pointer\"}. Stops after a failed batch.", Sequential: true, Parameters: map[string]any{"type": "object", "properties": map[string]any{"batches": map[string]any{"type": "array", "items": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}, "tool": map[string]any{"type": "string"}, "arguments": map[string]any{"type": "object"}, "select": map[string]any{"type": "string"}}, "required": []string{"id", "tool", "arguments"}, "additionalProperties": false}}}}, "required": []string{"batches"}, "additionalProperties": false}}

func (m *mcpManager) discover(call chat.ToolCall) (chat.ToolOutput, error) {
	var arg struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &arg); err != nil {
		return chat.ToolOutput{}, errors.New("invalid discovery arguments")
	}
	m.deferredMu.Lock()
	defer m.deferredMu.Unlock()
	defs := map[string]chat.ToolDefinition{}
	for _, d := range m.definitions {
		if _, ok := m.tools[d.Name]; ok {
			defs[d.Name] = d
		}
	}
	for name, d := range m.deferred {
		defs[name] = d
	}
	names := make([]string, 0, len(defs))
	for name, d := range defs {
		if strings.Contains(strings.ToLower(name+" "+d.Description), strings.ToLower(arg.Query)) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) > 50 {
		names = names[:50]
	}
	result := make([]chat.ToolDefinition, 0, len(names))
	for _, name := range names {
		result = append(result, defs[name])
		if _, ok := m.deferred[name]; ok {
			m.active[name] = true
		}
	}
	b, err := json.Marshal(result)
	return chat.ToolOutput{Text: string(b)}, err
}

type mcpPlanStep struct {
	ID        string         `json:"id"`
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
	Select    string         `json:"select,omitempty"`
}
type mcpPlanResult struct {
	ID    string `json:"id"`
	Value any    `json:"-"`
	Error string `json:"error,omitempty"`
}

func (r mcpPlanResult) MarshalJSON() ([]byte, error) {
	if r.Error != "" {
		return json.Marshal(map[string]any{"id": r.ID, "executed": true, "error": r.Error})
	}
	return json.Marshal(map[string]any{"id": r.ID, "executed": true, "value": r.Value})
}

func mcpBoundedError(s string) string {
	if len(s) > 4096 {
		return strings.ToValidUTF8(s[:4096], "�") + " (truncated)"
	}
	return s
}

func (m *mcpManager) orchestrate(ctx context.Context, call chat.ToolCall) (chat.ToolOutput, error) {
	if len(call.Arguments) > 256<<10 {
		return chat.ToolOutput{}, errors.New("plan exceeds 256 KiB")
	}
	var plan struct {
		Batches [][]mcpPlanStep `json:"batches"`
	}
	dec := json.NewDecoder(strings.NewReader(call.Arguments))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&plan); err != nil {
		return chat.ToolOutput{}, fmt.Errorf("invalid plan: %w", err)
	}
	if len(plan.Batches) == 0 || len(plan.Batches) > 16 {
		return chat.ToolOutput{}, errors.New("plan requires 1 to 16 batches")
	}
	ids := map[string]bool{}
	count := 0
	for _, batch := range plan.Batches {
		if len(batch) == 0 || len(batch) > 8 {
			return chat.ToolOutput{}, errors.New("batch requires 1 to 8 steps")
		}
		for _, step := range batch {
			count++
			if step.ID == "" || strings.Contains(step.ID, "#") || ids[step.ID] || step.Arguments == nil {
				return chat.ToolOutput{}, errors.New("steps require unique nonempty ids, tool and object arguments")
			}
			ids[step.ID] = true
			if _, ok := m.tools[step.Tool]; !ok {
				return chat.ToolOutput{}, fmt.Errorf("unknown MCP tool: %s", step.Tool)
			}
			m.deferredMu.Lock()
			_, deferred := m.deferred[step.Tool]
			active := m.active[step.Tool]
			m.deferredMu.Unlock()
			if deferred && !active {
				return chat.ToolOutput{}, fmt.Errorf("deferred tool %s must be discovered first", step.Tool)
			}
		}
	}
	if count > 32 {
		return chat.ToolOutput{}, errors.New("plan exceeds 32 steps")
	}
	values := map[string]any{}
	results := make([]mcpPlanResult, 0, count)
	resultBytes := 0
	stopReason := ""
	for _, batch := range plan.Batches {
		if err := ctx.Err(); err != nil {
			if len(results) == 0 {
				return chat.ToolOutput{}, err
			}
			stopReason = err.Error()
			break
		}
		// Resolve the entire batch before starting any calls.
		resolved := make([]string, len(batch))
		for i, step := range batch {
			v, err := mcpResolve(step.Arguments, values, 0)
			if err != nil {
				stopReason = mcpBoundedError(fmt.Sprintf("step %s: %v", step.ID, err))
				break
			}
			if _, ok := v.(map[string]any); !ok {
				stopReason = mcpBoundedError(fmt.Sprintf("step %s: arguments must resolve to an object", step.ID))
				break
			}
			b, err := json.Marshal(v)
			if err != nil || len(b) > 256<<10 {
				stopReason = mcpBoundedError(fmt.Sprintf("step %s: resolved arguments exceed 256 KiB or cannot be encoded", step.ID))
				break
			}
			resolved[i] = string(b)
		}
		if stopReason != "" {
			if len(results) == 0 {
				return chat.ToolOutput{}, errors.New(stopReason)
			}
			break
		}
		batchResults := make([]mcpPlanResult, len(batch))
		var wg sync.WaitGroup
		for i, step := range batch {
			wg.Add(1)
			go func(i int, step mcpPlanStep) {
				defer wg.Done()
				r := mcpPlanResult{ID: step.ID}
				out, err := m.call(ctx, chat.ToolCall{Name: step.Tool, Arguments: resolved[i]})
				if err == nil {
					var result any
					if len(out.Text) > 1<<20 {
						err = errors.New("result exceeds 1 MiB")
					} else {
						decoder := json.NewDecoder(strings.NewReader(out.Text))
						decoder.UseNumber()
						err = decoder.Decode(&result)
						if err == nil && step.Select != "" {
							result, err = mcpPointer(result, step.Select)
						}
						r.Value = result
					}
				}
				if err != nil {
					if out.StructuredError {
						r.Error = mcpBoundedError("MCP tool returned an error: " + out.Text)
					} else {
						r.Error = mcpBoundedError(err.Error())
					}
				}
				batchResults[i] = r
			}(i, step)
		}
		wg.Wait()
		failed := false
		for _, r := range batchResults {
			encoded, err := json.Marshal(r)
			if err != nil || resultBytes+len(encoded) > 1536<<10 {
				r.Value = nil
				r.Error = "result omitted: plan output limit exceeded"
				stopReason = "plan output limit exceeded"
			} else {
				resultBytes += len(encoded)
			}
			results = append(results, r)
			if r.Error != "" {
				failed = true
			} else {
				values[r.ID] = r.Value
			}
		}
		if err := ctx.Err(); err != nil {
			stopReason = err.Error()
		} else if failed && stopReason == "" {
			stopReason = "batch failed"
		}
		if stopReason != "" {
			break
		}
	}
	output := map[string]any{"results": results}
	if stopReason != "" {
		output["stop_reason"] = stopReason
	}
	b, err := json.Marshal(output)
	if err != nil {
		return chat.ToolOutput{}, err
	}
	return chat.ToolOutput{Text: string(b)}, nil
}

func mcpResolve(v any, values map[string]any, depth int) (any, error) {
	if depth > 64 {
		return nil, errors.New("argument nesting exceeds 64")
	}
	switch x := v.(type) {
	case map[string]any:
		if ref, ok := x["$ref"]; ok {
			if len(x) != 1 {
				return nil, errors.New("reference object must contain only $ref")
			}
			s, ok := ref.(string)
			if !ok {
				return nil, errors.New("reference must be a string")
			}
			id, p, has := strings.Cut(s, "#")
			value, ok := values[id]
			if !ok || !has {
				return nil, fmt.Errorf("invalid or unavailable reference %q", s)
			}
			return mcpPointer(value, p)
		}
		out := make(map[string]any, len(x))
		for k, v := range x {
			r, e := mcpResolve(v, values, depth+1)
			if e != nil {
				return nil, e
			}
			out[k] = r
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			r, e := mcpResolve(v, values, depth+1)
			if e != nil {
				return nil, e
			}
			out[i] = r
		}
		return out, nil
	default:
		return v, nil
	}
}
func mcpPointer(v any, p string) (any, error) {
	if p == "" {
		return v, nil
	}
	if !strings.HasPrefix(p, "/") {
		return nil, errors.New("invalid JSON pointer")
	}
	for _, part := range strings.Split(p[1:], "/") {
		for i := 0; i < len(part); i++ {
			if part[i] == '~' {
				if i+1 >= len(part) || (part[i+1] != '0' && part[i+1] != '1') {
					return nil, errors.New("invalid JSON pointer escape")
				}
				i++
			}
		}
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		switch x := v.(type) {
		case map[string]any:
			var ok bool
			v, ok = x[part]
			if !ok {
				return nil, errors.New("JSON pointer key missing")
			}
		case []any:
			n, e := strconv.Atoi(part)
			if e != nil || n < 0 || n >= len(x) || strconv.Itoa(n) != part {
				return nil, errors.New("invalid JSON pointer index")
			}
			v = x[n]
		default:
			return nil, errors.New("JSON pointer traverses scalar")
		}
	}
	return v, nil
}
