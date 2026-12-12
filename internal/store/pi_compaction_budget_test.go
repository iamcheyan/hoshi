package store

import (
	"context"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/pimsg"
	pisession "github.com/iamcheyan/hoshi/internal/session"
)

type budgetSummaryBackend struct{ calls int }

func (b *budgetSummaryBackend) Send(context.Context, chat.Request, func(string)) chat.Result {
	b.calls++
	return chat.Result{Text: "summary", StopReason: "stop"}
}

func TestCompactionBudgetIncludesPendingRequest(t *testing.T) {
	m, err := pisession.InMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := m.AppendMessage(pimsg.UserMessage(strings.Repeat("word ", 60), nil, 1)); err != nil {
			t.Fatal(err)
		}
		reply := pimsg.Message{Role: pimsg.RoleAssistant, Timestamp: 2, StopReason: "stop"}
		reply.SetContentText("answer")
		if _, err := m.AppendMessage(reply); err != nil {
			t.Fatal(err)
		}
	}
	backend := &budgetSummaryBackend{}
	p := PiConversation{Session: m, Backend: backend, Window: 1000, EstimateRequest: true}
	reserve, recent := 100, 60
	p.Settings.Compaction.ReserveTokens = &reserve
	p.Settings.Compaction.KeepRecentTokens = &recent
	req := chat.Request{Text: strings.Repeat("word ", 240), System: strings.Repeat("rule ", 80), Tools: []chat.ToolDefinition{{Name: "read", Description: strings.Repeat("parameter ", 20)}}}
	if changed, err := p.CompactIfNeeded(context.Background(), req); changed || err != nil {
		t.Fatalf("under budget: %t, %v", changed, err)
	}
	req.MaxOutput = 400
	if changed, err := p.CompactIfNeeded(context.Background(), req); !changed || err != nil || backend.calls == 0 {
		t.Fatalf("expected compaction for pending input and output budget: %t, %v", changed, err)
	}
}
