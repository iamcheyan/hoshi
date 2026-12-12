package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

func TestTurnSummaryIsFlushLeftAndIncludesPerTurnMetrics(t *testing.T) {
	turn := store.Turn{
		Status: "complete", Elapsed: 60400 * time.Millisecond,
		Usage:      &chat.Usage{InputTokens: 78000, OutputTokens: 1836, CacheReadTokens: 634000},
		ToolRounds: []store.ToolRound{{Calls: make([]store.ToolCallTrace, 8)}},
	}
	got := liveTurnSummary(turn)
	if !strings.HasPrefix(got, "▸ ") || strings.Contains(got, "  ▸") {
		t.Fatalf("turn summary should begin at the leftmost column: %q", got)
	}
	for _, part := range []string{"complete", "60.4s", "↑78k", "CH89%", "8 tools", "30.4 tok/s"} {
		if !strings.Contains(got, part) {
			t.Errorf("turn summary missing %q: %q", part, got)
		}
	}
}

func TestHistoryTurnSummaryStartsAtLeftmostColumn(t *testing.T) {
	got := historyTurnSummary(3, store.Turn{Timestamp: "2026-12-13T10:00:00Z", Model: "local-model", Status: "complete"})
	if !strings.HasPrefix(got, "▸ #3 · ") {
		t.Fatalf("history summary should align the triangle to the screen edge: %q", got)
	}
}

func TestApplicationErrorsUseSharedLeftAlignedMarker(t *testing.T) {
	var out bytes.Buffer
	a := app{out: &out, lang: "zh"}
	a.problem(errors.New("context canceled"))
	if got, want := strings.TrimSpace(out.String()), "▸ 错误：context canceled"; got != want {
		t.Fatalf("error notice = %q, want %q", got, want)
	}
}

func TestHistoryPromptCollapsesAttachedFileContent(t *testing.T) {
	prompt := "please read this\n<file path=\"docs/long name.md\">\nprivate file contents\nwith multiple lines\n</file>\nthanks"
	want := "please read this\n[@long name.md]\nthanks"
	if got := historyPrompt(prompt); got != want {
		t.Fatalf("historyPrompt() = %q, want %q", got, want)
	}
}

func TestShowTurnsUsesCompactFileLabelAndKeepsStoredPrompt(t *testing.T) {
	user := "question\n<file path=\"README.md\">\nvery long file body\n</file>"
	var out bytes.Buffer
	a := app{session: store.Session{Turns: []store.Turn{{User: user, Assistant: "answer", Status: "complete"}}}, out: &out, lang: "en"}
	a.showTurns(0)
	if got := out.String(); !strings.Contains(got, "[@README.md]") || !strings.Contains(got, "✦ answer") || strings.Contains(got, "very long file body") {
		t.Fatalf("unexpected transcript output: %q", got)
	}
	if a.session.Turns[0].User != user {
		t.Fatal("displaying transcript changed the stored prompt")
	}
}

func TestBrowseTranscriptMarksAssistantReply(t *testing.T) {
	a := app{session: store.Session{Turns: []store.Turn{{User: "question", Assistant: "answer", Status: "complete"}}}, lang: "en"}
	if got := a.browseTranscript(80); !strings.Contains(got, "✦ answer") {
		t.Fatalf("reader transcript did not mark assistant reply: %q", got)
	}
}
