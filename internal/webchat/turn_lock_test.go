package webchat

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

func TestSessionTurnAcrossServers(t *testing.T) {
	history := store.Store{Root: t.TempDir(), Enabled: true}
	first, second := history.New("one", "model"), history.New("two", "model")
	for _, session := range []*store.Session{&first, &second} {
		if err := history.State(session); err != nil {
			t.Fatal(err)
		}
	}
	send := func(server *Server, id string, want int) {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if err := form.WriteField("message", "hello"); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		server.sendMessage(w, r)
		if w.Code != want {
			t.Fatalf("got %d, want %d: %s", w.Code, want, w.Body.String())
		}
	}
	calls := 0
	peer := &Server{History: history, Backend: backendFunc(func(context.Context, chat.Request, func(string)) chat.Result {
		calls++
		return chat.Result{Text: "ok", StopReason: "end_turn"}
	})}
	owner := &Server{History: history, Backend: backendFunc(func(context.Context, chat.Request, func(string)) chat.Result {
		send(peer, first.ID[:12], http.StatusConflict)
		send(peer, second.ID, http.StatusOK)
		return chat.Result{Text: "ok", StopReason: "end_turn"}
	})}
	send(owner, first.ID, http.StatusOK)
	send(peer, first.ID, http.StatusOK)
	if calls != 2 {
		t.Fatalf("peer backend called %d times, want 2", calls)
	}
}
