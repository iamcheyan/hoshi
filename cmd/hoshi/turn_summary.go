package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func liveTurnSummary(turn store.Turn) string {
	var parts []string
	if turn.Status != "" && turn.Status != "complete" {
		parts = append(parts, turn.Status)
	}
	if turn.Elapsed > 0 {
		elapsed := fmt.Sprintf("%.1fs", turn.Elapsed.Seconds())
		if turn.Elapsed < 100*time.Millisecond {
			elapsed = "<0.1s"
		}
		parts = append(parts, elapsed)
	}
	if usage := turn.Usage; usage != nil {
		parts = append(parts, fmt.Sprintf("↑%s ↓%s", terminal.FormatTokens(usage.InputTokens), terminal.FormatTokens(usage.OutputTokens)))
	}
	return strings.Join(parts, " · ")
}

func endsWithBlankLine(s string) bool {
	s = ansi.Strip(s)
	if !strings.HasSuffix(s, "\n") {
		return false
	}
	s = strings.TrimSuffix(s, "\n")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[i+1:]) == ""
	}
	return strings.TrimSpace(s) == ""
}

// turnSummaryLine places the icon in the gutter and text at the prompt body.
func turnSummaryLine(summary string) string {
	return "\uf017 " + summary
}

func historyTurnSummary(index int, turn store.Turn) string {
	line := fmt.Sprintf("#%d", index)
	if summary := liveTurnSummary(turn); summary != "" {
		line += " · " + summary
	}
	return line
}
