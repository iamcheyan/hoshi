package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/theme"
)

func TestTabThemeCommandReportsToHostWithoutHistory(t *testing.T) {
	previous := theme.Current()
	defer theme.SetTheme(previous)
	theme.Set("default")
	var event tabEvent
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	t.Setenv("HOSHI_TAB_ENDPOINT", strings.TrimPrefix(server.URL, "http://"))
	t.Setenv("HOSHI_TAB_TOKEN", "test")
	t.Setenv("HOSHI_TAB_ID", "tab")
	var out strings.Builder
	a := app{cfg: store.Settings{Theme: "default"}, prefs: store.Store{Root: t.TempDir(), Enabled: false}, out: &out, lang: "en"}
	a.command("/theme blue")
	if event.Action != "theme" || event.Status != "blue" {
		t.Fatalf("theme event = %+v", event)
	}
	// The host is a different process with its own palette.
	theme.Set("default")
	c := &tabController{}
	c.event(event)
	if got := theme.Current().Name; got != "blue" {
		t.Fatalf("host theme = %q", got)
	}
}
