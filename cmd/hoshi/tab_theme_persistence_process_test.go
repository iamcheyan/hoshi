package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/theme"
)

// Two real children save in one order, while host receives their events in the
// reverse order. The host's committed order must also be the durable order.
func TestTabThemeConcurrentPersistenceProcesses(t *testing.T) {
	if name := os.Getenv("HOSHI_THEME_TEST_CHOICE"); name != "" {
		a := app{cfg: store.Settings{Theme: "default"}, prefs: store.Store{Root: os.Getenv("HOSHI_THEME_TEST_ROOT"), Enabled: true}, out: io.Discard, lang: "en"}
		a.command("/theme " + name)
		return
	}
	old := theme.Current()
	defer theme.SetTheme(old)
	theme.Set("default")
	prefs := store.Store{Root: t.TempDir(), Enabled: true}
	c := &tabController{sourceApp: &app{prefs: prefs}}
	first := make(chan struct{})
	release := make(chan struct{})
	second := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ev tabEvent
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test-token" || json.NewDecoder(r.Body).Decode(&ev) != nil {
			w.WriteHeader(400)
			return
		}
		if ev.Status == "blue" {
			close(first)
			<-release
		} else {
			defer close(second)
		}
		c.event(ev)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	child := func(name string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTabThemeConcurrentPersistenceProcesses$")
		cmd.Env = append(os.Environ(), "HOSHI_THEME_TEST_CHOICE="+name, "HOSHI_THEME_TEST_ROOT="+prefs.Root, "HOSHI_TAB_ENDPOINT="+strings.TrimPrefix(server.URL, "http://"), "HOSHI_TAB_TOKEN=test-token", "HOSHI_TAB_ID="+name)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	wait := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for child")
		}
	}
	blue := child("blue")
	wait(first)
	other := child("default")
	wait(second)
	close(release)
	if err := other.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := blue.Wait(); err != nil {
		t.Fatal(err)
	}
	saved, err := prefs.RuntimePreferences()
	if err != nil {
		t.Fatal(err)
	}
	if got := theme.Current().Name; got != "blue" || saved.Theme != got {
		t.Fatalf("host theme %q, durable theme %q", got, saved.Theme)
	}
}
