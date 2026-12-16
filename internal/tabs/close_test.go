package tabs

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestRunningCloseChoices(t *testing.T) {
	for _, tc := range []struct{ input, action string }{
		{"1", "close"}, {"2", "close-stop"}, {"3", ""}, {"\r", ""}, {"\x1b[A\r", "close-stop"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			h, c := testHost()
			feed(h, "\x1bw")
			if h.closeID != "one" || len(c.actions) != 0 {
				t.Fatalf("prompt: %q %v", h.closeID, c.actions)
			}
			var out bytes.Buffer
			if err := h.draw(&out); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(ansi.Strip(out.String()), "Continue in background") {
				t.Fatal("missing prompt")
			}
			feed(h, tc.input)
			if h.closeID != "" {
				t.Fatal("prompt remains")
			}
			if tc.action == "" {
				if len(c.actions) != 0 {
					t.Fatalf("unexpected actions: %v", c.actions)
				}
			} else if len(c.actions) != 1 || c.actions[0] != [2]string{tc.action, "one"} {
				t.Fatalf("actions: %v", c.actions)
			}
		})
	}
}

func TestCloseIdleAndBusyStates(t *testing.T) {
	for _, status := range []string{"idle", "failed", "running", "waiting", "initializing"} {
		t.Run(status, func(t *testing.T) {
			h, c := testHost()
			c.views[0].Status = status
			feed(h, "\x1bw")
			busy := status == "running" || status == "waiting" || status == "initializing"
			if busy && (h.closeID != "one" || len(c.actions) != 0) {
				t.Fatalf("busy: %q %v", h.closeID, c.actions)
			}
			if !busy && (h.closeID != "" || len(c.actions) != 1 || c.actions[0][0] != "close") {
				t.Fatalf("idle: %q %v", h.closeID, c.actions)
			}
		})
	}
}
