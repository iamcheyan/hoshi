package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/theme"
)

func TestTabThemeControlRetriesAndNeverRebroadcasts(t *testing.T) {
	old := theme.Current()
	defer theme.SetTheme(old)
	theme.Set("default")
	var calls atomic.Int32
	var version atomic.Uint64
	version.Store(2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/theme" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected control request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		name := "blue"
		if version.Load() == 3 {
			name = "default"
		}
		_ = json.NewEncoder(w).Encode(tabThemeSnapshot{version.Load(), name})
	}))
	defer server.Close()
	t.Setenv("HOSHI_TAB_ENDPOINT", strings.TrimPrefix(server.URL, "http://"))
	t.Setenv("HOSHI_TAB_TOKEN", "test-token")
	t.Setenv("HOSHI_TAB_ID", "test-tab")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startTabThemeReceiver(ctx)
	a := &app{}
	apply := func(want string) {
		t.Helper()
		until := time.Now().Add(3 * time.Second)
		for time.Now().Before(until) {
			r.apply(a)
			if theme.Current().Name == want && a.cfg.Theme == want {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("theme not updated to %s", want)
	}
	apply("blue")
	version.Store(3)
	apply("default")
	if calls.Load() < 3 {
		t.Fatalf("polls = %d", calls.Load())
	}
}
