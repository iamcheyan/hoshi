package main

import (
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

func TestContextDetailsShowsCompactionState(t *testing.T) {
	a := &app{}
	_, rows := a.contextDetails(100)
	text := strings.Join(rows, "\n")
	if !strings.Contains(text, "/compact") || !strings.Contains(text, strings.Repeat("░", 20)) {
		t.Fatalf("missing progress or manual command: %q", text)
	}
	a.history.PiDir = "enabled"
	disabled := false
	a.cfg.PiRun.Compaction.Enabled = &disabled
	_, rows = a.contextDetails(100)
	if !strings.Contains(strings.Join(rows, "\n"), "关闭") {
		t.Fatalf("disabled auto compact not shown: %v", rows)
	}
}

func TestContextProgressBar(t *testing.T) {
	for _, tc := range []struct {
		percent float64
		filled  int
	}{{-5, 0}, {0, 0}, {25, 5}, {50, 10}, {100, 20}, {120, 20}} {
		got := contextProgressBar(&tc.percent, 20)
		want := strings.Repeat("█", tc.filled) + strings.Repeat("░", 20-tc.filled)
		if got != want {
			t.Errorf("%.0f%%: %q, want %q", tc.percent, got, want)
		}
	}
}

func TestDetailsSeparateLastTurnAndSession(t *testing.T) {
	price := 0.012
	a := &app{}
	a.session.Turns = []store.Turn{
		{Usage: &chat.Usage{InputTokens: 100, OutputTokens: 20, TotalTokens: 120}},
		{Usage: &chat.Usage{InputTokens: 50, OutputTokens: 10, TotalTokens: 60}, Elapsed: 2 * time.Second, EstimatedCost: &price},
	}
	_, rows := a.contextDetails(120)
	text := strings.Join(rows, "\n")
	for _, want := range []string{"50 / 10", "150 / 30", "180 / 0", "5.0 tok/s", "$0.0120", "部分"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	_, rows = a.modelDetails(120)
	if !strings.Contains(strings.Join(rows, "\n"), "readonly") {
		t.Fatalf("missing harness: %v", rows)
	}
}

func TestFooterViewSessionUsageAndLatestLatency(t *testing.T) {
	a := &app{}
	a.session.Turns = []store.Turn{
		{Usage: &chat.Usage{InputTokens: 100, OutputTokens: 20, CacheReadTokens: 80, PromptIncludesCache: true, TotalTokens: 120}, Elapsed: time.Second},
		{Usage: &chat.Usage{InputTokens: 50, OutputTokens: 10, CacheReadTokens: 40}, Elapsed: 2300 * time.Millisecond},
	}
	view := a.footerView()
	if view.Harness != store.HarnessReadOnly {
		t.Fatalf("default harness = %q", view.Harness)
	}
	a.cfg.Harness = store.HarnessFull
	if got := a.footerView().Harness; got != store.HarnessFull {
		t.Fatalf("configured harness = %q", got)
	}
	if view.LastOutput != 10 || view.Elapsed != 2300*time.Millisecond || view.Cost != nil {
		t.Fatalf("incorrect session metrics: %+v", view)
	}
	price := 0.012
	a.session.Turns[1].EstimatedCost = &price
	if got := a.footerView().Cost; got == nil || *got != price {
		t.Fatalf("last turn cost = %v", got)
	}
	a.session.Turns = append(a.session.Turns, store.Turn{})
	if got := a.footerView().Cost; got != nil {
		t.Fatalf("missing latest usage must not reuse previous cost: %v", *got)
	}
	if got := a.footerView().Elapsed; got != 0 {
		t.Fatalf("missing latest latency must not reuse the previous one: %v", got)
	}
}

func TestReadingProgressLabel(t *testing.T) {
	for _, tc := range []struct {
		percent int
		want    string
	}{{0, "0%"}, {99, "99%"}, {100, ""}, {101, ""}} {
		if got := readingProgressLabel(tc.percent); got != tc.want {
			t.Errorf("readingProgressLabel(%d) = %q, want %q", tc.percent, got, tc.want)
		}
	}
}
