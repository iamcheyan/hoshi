package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	pisession "github.com/iamcheyan/hoshi/internal/session"
)

func TestPiSessionViewPendingToolResults(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(map[bool]string{false: "empty success", true: "failure"}[failed], func(t *testing.T) {
			manager, err := pisession.InMemory(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range []string{
				`{"type":"message","id":"u","timestamp":"2026-12-13T10:00:00Z","message":{"role":"user","content":"question"}}`,
				`{"type":"message","id":"a","parentId":"u","timestamp":"2026-12-13T10:00:01Z","message":{"role":"assistant","content":[{"type":"toolCall","id":"one","name":"read","arguments":{}},{"type":"toolCall","id":"two","name":"read","arguments":{}}]}}`,
			} {
				if err := manager.AppendPreserving([]byte(entry)); err != nil {
					t.Fatal(err)
				}
			}
			calls := PiSessionView(manager).Turns[0].ToolRounds[0].Calls
			if !calls[0].Pending || !calls[1].Pending {
				t.Fatalf("unreturned calls not pending: %+v", calls)
			}
			result := `{"type":"message","id":"r","parentId":"a","timestamp":"2026-12-13T10:00:02Z","message":{"role":"toolResult","toolCallId":"two","content":"","isError":` + map[bool]string{false: "false", true: "true"}[failed] + `}}`
			if err := manager.AppendPreserving([]byte(result)); err != nil {
				t.Fatal(err)
			}
			calls = PiSessionView(manager).Turns[0].ToolRounds[0].Calls
			if !calls[0].Pending || calls[1].Pending || calls[1].Failed != failed {
				t.Fatalf("result matched wrong state: %+v", calls)
			}
		})
	}
}

func TestToolCallTracePendingCompatibility(t *testing.T) {
	var legacy ToolCallTrace
	if err := json.Unmarshal([]byte(`{"id":"old","name":"read","arguments":"{}","result":""}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Pending {
		t.Fatal("legacy empty result became pending")
	}
	legacy.Pending = true
	encoded, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(encoded)), "pending") {
		t.Fatalf("projection-only state persisted: %s", encoded)
	}
}

func TestPiSessionViewCalculatesElapsedTurnTime(t *testing.T) {
	manager, err := pisession.InMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.AppendPreserving([]byte(`{"type":"message","id":"user01","parentId":null,"timestamp":"2026-12-13T10:00:00Z","message":{"role":"user","content":"question"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := manager.AppendPreserving([]byte(`{"type":"message","id":"assist1","parentId":"user01","timestamp":"2026-12-13T10:00:04Z","message":{"role":"assistant","content":"answer","stopReason":"stop"}}`)); err != nil {
		t.Fatal(err)
	}
	view := PiSessionView(manager)
	if len(view.Turns) != 1 || view.Turns[0].Elapsed != 4*time.Second {
		t.Fatalf("Pi turn elapsed time not projected: %+v", view.Turns)
	}
}
