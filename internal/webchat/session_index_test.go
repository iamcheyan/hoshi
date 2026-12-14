package webchat

import (
	"encoding/json"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestSessionIndexNonblockingRefreshAndConcurrentReaders(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	s := &Server{History: store.Store{Root: t.TempDir(), Enabled: true}, PiSessionsEnabled: true, ListPiSessions: func() []store.Session {
		n := calls.Add(1)
		if n == 1 {
			close(started)
			<-release
		}
		return []store.Session{{ID: "pi-example", Name: "example", Turns: []store.Turn{{User: "private transcript"}}}}
	}}
	h := s.Handler()
	<-started
	read := func(url string) ([]sessionView, string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/api/sessions"+url, nil))
		if w.Code != 200 {
			t.Errorf("status: %d", w.Code)
		}
		var rows []sessionView
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Error(err)
		}
		return rows, w.Header().Get("X-Hoshi-Index-Status")
	}
	rows, status := read("")
	if len(rows) != 0 || status != "scanning" {
		t.Fatalf("initial response: %+v %q", rows, status)
	}
	read("?refresh=1")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); read("") }()
	}
	wg.Wait()
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		rows, status := read("")
		if len(rows) == 1 && calls.Load() >= 2 && status == "ready" {
			if rows[0].ID != "pi-example" || len(rows[0].Turns) != 0 {
				t.Fatalf("unexpected row: %+v", rows[0])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("index did not refresh")
		}
		time.Sleep(time.Millisecond)
	}
	// Ensure outstanding scans finish before the test returns.
	for {
		s.indexMu.Lock()
		scanning := s.indexScanning
		s.indexMu.Unlock()
		if !scanning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scan did not stop")
		}
		time.Sleep(time.Millisecond)
	}
}
