package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func turnMetrics(turn store.Turn) string {
	var parts []string
	if turn.Elapsed > 0 {
		elapsed := fmt.Sprintf("%.1fs", turn.Elapsed.Seconds())
		if turn.Elapsed < 100*time.Millisecond {
			elapsed = "<0.1s"
		}
		parts = append(parts, elapsed)
	}
	if usage := turn.Usage; usage != nil {
		parts = append(parts, fmt.Sprintf("↑%s ↓%s", terminal.FormatTokens(usage.InputTokens), terminal.FormatTokens(usage.OutputTokens)))
		if usage.CacheReadTokens > 0 || usage.CacheWriteTokens > 0 {
			denom := usage.UncachedInput() + max(0, usage.CacheReadTokens) + max(0, usage.CacheWriteTokens)
			if denom > 0 {
				hit := float64(max(0, usage.CacheReadTokens)) / float64(denom) * 100
				parts = append(parts, fmt.Sprintf("CH%.0f%%", hit))
			}
		}
	}
	tools := 0
	for _, round := range turn.ToolRounds {
		tools += len(round.Calls)
	}
	if tools == 1 {
		parts = append(parts, "1 tool")
	} else if tools > 1 {
		parts = append(parts, fmt.Sprintf("%d tools", tools))
	}
	if usage := turn.Usage; usage != nil && usage.OutputTokens > 0 && turn.Elapsed >= 100*time.Millisecond {
		parts = append(parts, fmt.Sprintf("%.1f tok/s", float64(usage.OutputTokens)/turn.Elapsed.Seconds()))
	}
	if turn.EstimatedCost != nil {
		parts = append(parts, fmt.Sprintf("≈$%.4f", *turn.EstimatedCost))
	}
	return strings.Join(parts, " · ")
}

func liveTurnSummary(turn store.Turn) string {
	line := "▸ " + turn.Status
	if metrics := turnMetrics(turn); metrics != "" {
		line += " · " + metrics
	}
	return line
}

func historyTurnSummary(index int, turn store.Turn) string {
	parts := []string{fmt.Sprintf("▸ #%d", index), turn.Timestamp, turn.Model, turn.Status}
	if metrics := turnMetrics(turn); metrics != "" {
		parts = append(parts, metrics)
	}
	return strings.Join(parts, " · ")
}
