package main

import (
	"github.com/iamcheyan/hoshi/internal/pimsg"
	"github.com/iamcheyan/hoshi/internal/store"
	"math"
	"strings"
	"testing"
)

func TestBedrockSessionCostAfterReopen(t *testing.T) {
	chdirProject(t)
	h := store.Store{Enabled: true, PiDir: t.TempDir()}
	const id = "jp.anthropic.claude-haiku-5-5"
	s := h.New("test", id)
	add := func(m pimsg.Message) {
		t.Helper()
		if _, err := s.Pi.AppendMessage(m); err != nil {
			t.Fatal(err)
		}
	}
	user := pimsg.Message{Role: pimsg.RoleUser, Content: []byte(`"hello"`)}
	add(user)
	// Two separate calls are each below the long-context threshold.
	for range 2 {
		add(pimsg.Message{Role: pimsg.RoleAssistant, Provider: "amazon-bedrock", Model: id, Content: []byte(`"ok"`), StopReason: "stop", Usage: &pimsg.Usage{Input: 60000, TotalTokens: 60000}})
	}
	add(user)
	add(pimsg.Message{Role: pimsg.RoleAssistant, Provider: "bedrock", Model: id, Content: []byte(`"ok"`), StopReason: "stop", Usage: &pimsg.Usage{Input: 10, TotalTokens: 10, Cost: pimsg.Cost{Total: 0.002}}})
	reopened, err := store.OpenPiPath(s.Pi.Path())
	if err != nil {
		t.Fatal(err)
	}
	a := app{cfg: store.Settings{Provider: "bedrock"}, session: reopened}
	_, total, _, missing := a.sessionUsage()
	if missing != 0 || math.Abs(total-0.0152) > 1e-10 {
		t.Fatalf("total=%g missing=%d", total, missing)
	}
	if bar := strings.Join(a.footerLines(120), " "); !strings.Contains(bar, "$0.015") {
		t.Fatalf("missing cumulative cost: %s", bar)
	}
}
