package webchat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	pisession "github.com/iamcheyan/hoshi/internal/session"
	"github.com/iamcheyan/hoshi/internal/store"
)

func TestWebAllWorkspaces(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	var history store.Store
	want := map[string]string{}
	for range 2 {
		t.Chdir(t.TempDir())
		cwd, _ := os.Getwd()
		history = store.Store{Root: t.TempDir(), Enabled: true, PiDir: pisession.DefaultDir(cwd, "")}
		s := history.New("Example", "model")
		if err := history.State(&s); err != nil {
			t.Fatal(err)
		}
		if err := s.Pi.SaveEmpty(); err != nil {
			t.Fatal(err)
		}
		want[s.ID] = cwd
	}
	local, err := history.List("")
	if err != nil || len(local) != 1 {
		t.Fatalf("local: %d %v", len(local), err)
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools []any `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Tools) > 0 {
			t.Error("expected chat-only request", err)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"test reply"},"finish_reason":"stop"}]}`)
	}))
	defer provider.Close()
	backend := chat.NewOpenAI(provider.URL+"/v1/chat/completions", false)
	h := (&Server{History: history, Backend: backend, Model: "model", Provider: "openai", API: "openai-completions"}).Handler()
	request := func(method, id string) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "http://localhost/api/sessions"+id, nil))
		if w.Code >= 400 {
			t.Fatalf("%s %s: %d %s", method, id, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	var rows []struct{ ID, Workspace string }
	if err := json.Unmarshal(request("GET", ""), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("global: %d %v", len(rows), err)
	}
	for _, row := range rows {
		var detail struct{ ID, Workspace string }
		if err := json.Unmarshal(request("GET", "/"+row.ID), &detail); err != nil || detail.ID != row.ID || detail.Workspace != want[row.ID] || row.Workspace == "" || row.Workspace != detail.Workspace {
			t.Fatalf("unexpected session %v %v %v", row, detail, err)
		}
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		if err := writer.WriteField("message", "test message"); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "http://localhost/api/sessions/"+row.ID+"/messages", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var saved sessionView
		if err := json.Unmarshal(request("GET", "/"+row.ID), &saved); err != nil || saved.Workspace != row.Workspace || len(saved.Turns) != 1 || saved.Turns[0].Assistant != "test reply" {
			t.Fatalf("reply not saved: %d %s", w.Code, w.Body.String())
		}
		request("DELETE", "/"+row.ID)
	}
}
