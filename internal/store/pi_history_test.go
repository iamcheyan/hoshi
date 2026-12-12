package store

import (
	"testing"
	"time"

	pisession "github.com/iamcheyan/hoshi/internal/session"
)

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
