package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func tabUIEvents(t *testing.T) func() []tabEvent {
	t.Helper()
	var mu sync.Mutex
	var events []tabEvent
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event tabEvent
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	t.Setenv("HOSHI_TAB_ENDPOINT", strings.TrimPrefix(server.URL, "http://"))
	t.Setenv("HOSHI_TAB_TOKEN", "fixture")
	t.Setenv("HOSHI_TAB_ID", "fixture-tab")
	return func() []tabEvent {
		mu.Lock()
		defer mu.Unlock()
		return append([]tabEvent(nil), events...)
	}
}

func TestTabUICommandsAndBusyQueue(t *testing.T) {
	events := tabUIEvents(t)
	a := app{out: io.Discard, session: store.Session{ID: "current", ListPath: "/fixture/session.jsonl"}}
	for command, action := range map[string]string{
		"/tabfork": "fork", "/tabnew": "new", "/tabs": "list", "/tabclose": "close", "/tabdiff": "diff",
	} {
		t.Run(command, func(t *testing.T) {
			before := len(events())
			if !a.command(command) {
				t.Fatal("tab command exited the child")
			}
			got := events()
			if len(got) != before+1 {
				t.Fatalf("idle command events: %+v", got)
			}
			if event := got[len(got)-1]; event.Action != action || event.Path != a.session.ListPath {
				t.Fatalf("idle action = %+v", event)
			}
			a.enqueueMessage([]terminal.Part{{Text: command}}, false)
			got = events()
			if len(got) != before+2 {
				t.Fatalf("busy command events: %+v", got)
			}
			if event := got[len(got)-1]; event.Action != action || event.Path != "" || event.Leaf != "" {
				t.Fatalf("busy action must use host snapshot = %+v", event)
			}
			if len(a.queuedMessages()) != 0 {
				t.Fatal("tab action entered prompt queue")
			}
			before = len(got)
			a.command(command + " unexpected")
			if action == "fork" {
				if got := events(); len(got) != before+1 || got[before].Task != "unexpected" {
					t.Fatal("explicit fork task not delivered")
				}
			} else if len(events()) != before {
				t.Fatal("invalid arguments reached host")
			}
		})
	}
	paste := "/tabfork"
	a.enqueueMessage([]terminal.Part{{Paste: &paste}}, true)
	if queue := a.queuedMessages(); len(queue) != 1 || queue[0].Text != paste || !queue[0].FollowUp {
		t.Fatalf("pasted text must remain queued data: %+v", queue)
	}
}

func TestTabUICommandRegistry(t *testing.T) {
	tabUIEvents(t)
	a := app{out: io.Discard}
	for _, enabled := range []bool{true, false} {
		if !enabled {
			t.Setenv("HOSHI_TAB_ID", "")
		}
		found := map[string]bool{}
		for _, command := range a.slashCommands() {
			found[command.name] = true
		}
		for _, command := range []string{"/tabfork", "/tabnew", "/tabs", "/tabclose", "/tabdiff"} {
			if found[command] != enabled {
				t.Errorf("enabled=%t command=%s registered=%t", enabled, command, found[command])
			}
		}
	}
}

func TestTabUIDispatchStatus(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(map[bool]string{false: "complete", true: "failed"}[failed], func(t *testing.T) {
			events := tabUIEvents(t)
			history := store.Store{}
			a := app{cfg: store.Settings{Provider: "openai", MaxInput: 1024, MaxOutput: 64}, history: history,
				session: history.New("fixture", "test.model"), backend: &testBackend{}, out: io.Discard, lang: "en"}
			if failed {
				a.backend = failingBackend{}
			}
			a.dispatch([]terminal.Part{{Text: "hello"}})
			got := events()
			want := "idle"
			if failed {
				want = "failed"
			}
			if len(got) != 2 || got[0].Status != "running" || got[1].Status != want {
				t.Fatalf("status transitions = %+v", got)
			}
		})
	}
}

func TestTabUIResumeKeepsWorkingDirectory(t *testing.T) {
	tabUIEvents(t)
	cwd := chdirProject(t)
	a := app{out: io.Discard, session: store.Session{ID: "current"}}
	a.resumeSession(store.Session{ID: "elsewhere", Cwd: t.TempDir()})
	if a.session.ID != "current" || a.cwd() != cwd {
		t.Fatal("cross-directory session was restored")
	}
	a.resumeSession(store.Session{ID: "same", Cwd: cwd})
	if a.session.ID != "same" || a.cwd() != cwd {
		t.Fatal("same-directory session was not restored")
	}
}
