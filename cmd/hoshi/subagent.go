package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/pimsg"
)

const (
	subagentTimeout       = time.Minute
	subagentMaxRounds     = 6
	subagentMaxCalls      = 12
	subagentMaxTokens     = 1024
	subagentMaxTaskBytes  = 8 << 10
	subagentMaxToolBytes  = 8 << 10
	subagentMaxReplyBytes = 8 << 10
	subagentContextBytes  = 48 << 10
)

var subagentTool = chat.ToolDefinition{
	Name:        "subagent",
	Description: "Delegate one self-contained read-only investigation and receive a summary. Include any context the child needs in the task.",
	Sequential:  false,
	Parameters: map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"task": map[string]any{"type": "string"}},
		"required":             []string{"task"},
		"additionalProperties": false,
	},
}

func subagentReadTools(parent []chat.ToolDefinition) []chat.ToolDefinition {
	var child []chat.ToolDefinition
	for _, tool := range parent {
		switch tool.Name {
		case "ls", "find", "grep":
			child = append(child, tool)
		case "read":
			tool.Description = "Read UTF-8 text with line numbers and its full-file revision. Use offset and limit for a focused text range."
			child = append(child, tool)
		}
	}
	return child
}

func (a *app) subagentHandler(parent chat.Request, tools []chat.ToolDefinition) chat.ToolRichHandler {
	backend := a.backend
	manager := a.session.Pi
	if a.session.ExternalPi {
		manager = nil
	}
	provider := parent.Provider
	if provider == "" {
		provider = piProviderForSettings(a.cfg)
	}
	price, priced := a.modelPrice(parent.Model)
	limits := normalToolLimits
	if a.ecoActive() {
		limits = ecoToolLimits(a.modelContextWindow())
	}
	limits.allowOutside = a.cfg.ReadOutside
	limits.readChars = min(limits.readChars, subagentMaxToolBytes)
	limits.lsChars = min(limits.lsChars, subagentMaxToolBytes)
	limits.findChars = min(limits.findChars, subagentMaxToolBytes)
	limits.grepChars = min(limits.grepChars, subagentMaxToolBytes)
	maxOutput := subagentMaxTokens
	if parent.MaxOutput > 0 {
		maxOutput = min(maxOutput, parent.MaxOutput)
	}
	// Copy only model routing and limits. Backend.Send builds its own in-memory
	// tool turns. No parent context, session hooks, or tool callbacks are copied.
	child := chat.Request{
		Model: parent.Model, Provider: parent.Provider, API: parent.API,
		MaxOutput: maxOutput, MaxToolRounds: subagentMaxRounds - 1, Thinking: chat.ThinkingOff, SerialTools: false,
		System: "Investigate the delegated task and return a concise summary with relevant file and line references. When multiple read-only lookups are needed, issue tool calls in parallel.",
	}
	// Keep execution permissions independent of the advertised schemas.
	allowed := make(map[string]bool, len(tools))
	for _, tool := range tools {
		allowed[tool.Name] = true
	}
	child.ToolHandler = func(ctx context.Context, call chat.ToolCall) (string, error) {
		if !allowed[call.Name] {
			return "", errors.New("tool is unavailable to the subagent")
		}
		// This text-only dispatcher never acquires fullToolDispatchMu.
		return workspaceToolHandlerWithLimits(ctx, call, limits)
	}
	var usageMu sync.Mutex
	return func(ctx context.Context, call chat.ToolCall) (chat.ToolOutput, error) {
		req := child
		req.Tools = slices.Clone(tools)
		out, usage, err := runSubagent(ctx, backend, req, call.Arguments, subagentTimeout)
		if manager != nil && usage.total != nil {
			record := usage.piUsage()
			var note string
			if err != nil {
				note = "failed"
			}
			if cost, known := usage.estimateCost(price); priced && known {
				record.Cost.Total = cost
			} else if note != "" {
				note += ", price unavailable"
			} else {
				note = "price unavailable"
			}
			usageMu.Lock()
			_, appendErr := manager.AppendUsage(subagentTool.Name, provider, req.Model, record, note)
			usageMu.Unlock()
			if appendErr != nil {
				err = errors.Join(err, fmt.Errorf("record subagent usage: %w", appendErr))
			}
		}
		return out, err
	}
}

// Use the backend aggregate for the single billing entry. Per-response usage
// is retained only for pricing models with context-length tiers.
type subagentUsage struct {
	total  *chat.Usage
	rounds []pimsg.Usage
}

func (u subagentUsage) piUsage() pimsg.Usage {
	return pimsg.Usage{
		Input: u.total.UncachedInput(), Output: u.total.OutputTokens, TotalTokens: u.total.TotalTokens,
		CacheRead: u.total.CacheReadTokens, CacheWrite: u.total.CacheWriteTokens, CacheWrite1h: u.total.CacheWrite1hTokens,
	}
}

func (u subagentUsage) estimateCost(price chat.ModelPrice) (float64, bool) {
	if len(price.Tiers) == 0 || len(u.rounds) <= 1 {
		usage := *u.total
		usage.InputTokens = usage.UncachedInput()
		usage.PromptIncludesCache = false
		return chat.EstimateCost(price, &usage)
	}
	var total float64
	for _, round := range u.rounds {
		cost, priced := chat.EstimateCost(price, &chat.Usage{
			InputTokens: round.Input, OutputTokens: round.Output, CacheReadTokens: round.CacheRead,
			CacheWriteTokens: round.CacheWrite, CacheWrite1hTokens: round.CacheWrite1h,
		})
		if !priced {
			return 0, false
		}
		total += cost
	}
	return total, true
}

func runSubagent(ctx context.Context, backend chat.Backend, req chat.Request, raw string, timeout time.Duration) (chat.ToolOutput, subagentUsage, error) {
	var usage subagentUsage
	if err := ctx.Err(); err != nil {
		return chat.ToolOutput{}, usage, err
	}
	if len(raw) > 2*subagentMaxTaskBytes {
		return chat.ToolOutput{}, usage, errors.New("subagent arguments exceed the size limit")
	}
	args, err := fullToolObject(raw)
	if err != nil {
		return chat.ToolOutput{}, usage, err
	}
	task, err := fullToolString(args, "task")
	if err != nil || len(args) != 1 || strings.TrimSpace(task) == "" || len(task) > subagentMaxTaskBytes {
		return chat.ToolOutput{}, usage, errors.New("subagent requires a nonempty task of at most 8 KiB as its only argument")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req.Text = task
	if req.MaxToolRounds <= 0 {
		req.MaxToolRounds = subagentMaxRounds - 1
	}
	rounds, calls, remaining := 0, 0, subagentContextBytes
	req.OnMessage = func(msg pimsg.Message) error {
		if msg.Role == pimsg.RoleAssistant && msg.Usage != nil {
			usage.rounds = append(usage.rounds, *msg.Usage)
		}
		remaining -= len(msg.Content) + len(msg.ErrorMessage)
		if remaining < 0 {
			return errors.New("subagent transcript output budget exhausted")
		}
		if msg.Role == pimsg.RoleAssistant {
			rounds++
			for _, block := range msg.ContentBlocks() {
				if block.Type == pimsg.BlockToolCall {
					calls++
				}
			}
			if calls > subagentMaxCalls {
				return errors.New("subagent tool call budget exhausted")
			}
		}
		return nil
	}
	req.PrepareNextTurn = func(ctx context.Context) error {
		if rounds >= subagentMaxRounds {
			return errors.New("subagent model round budget exhausted")
		}
		return ctx.Err()
	}
	result := backend.Send(ctx, req, nil)
	usage.total = result.Usage
	if err := ctx.Err(); err != nil {
		return chat.ToolOutput{}, usage, err
	}
	if result.Err != nil {
		return chat.ToolOutput{}, usage, fmt.Errorf("subagent: %w", result.Err)
	}
	if strings.TrimSpace(result.Text) == "" {
		return chat.ToolOutput{}, usage, errors.New("subagent returned no summary")
	}
	text := result.Text
	if len(text) > subagentMaxReplyBytes {
		const suffix = "\n[Subagent summary truncated]"
		end := subagentMaxReplyBytes - len(suffix)
		for !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end] + suffix
	}
	return chat.ToolOutput{Text: text}, usage, nil
}
