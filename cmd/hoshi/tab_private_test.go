package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iamcheyan/hoshi/internal/tabs"
)

func TestPrivatePromptQueueFencesReplacementAndDuplicateResults(t *testing.T) {
	s := &tabs.Session{}
	c := &tabController{sessions: map[string]*tabs.Session{"main": s}, privateGenerations: map[string]string{"main": "current"}}
	first, err := c.SubmitPrompt("main", s, "first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.SubmitPrompt("main", s, "second")
	if err != nil {
		t.Fatal(err)
	}
	exchange := func(generation string, report privateExchange, status int) privatePrompt {
		t.Helper()
		body, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/private", bytes.NewReader(body))
		req.Header.Set("X-Hoshi-Tab", "main")
		req.Header.Set("X-Hoshi-Generation", generation)
		w := httptest.NewRecorder()
		c.exchangePrivate(w, req)
		if w.Code != status {
			t.Fatalf("status %d, want %d", w.Code, status)
		}
		var p privatePrompt
		if status == http.StatusOK && json.Unmarshal(w.Body.Bytes(), &p) != nil {
			t.Fatal("invalid exchange response")
		}
		return p
	}
	a := exchange("current", privateExchange{}, http.StatusOK)
	if a.ID == 0 || a.Text != "first" {
		t.Fatalf("unexpected head: %+v", a)
	}
	exchange("old", privateExchange{Result: a.ID, Transcript: "stale"}, http.StatusForbidden)
	if got := c.Transcript("main", s); got != "" {
		t.Fatalf("stale transcript: %q", got)
	}
	b := exchange("current", privateExchange{Result: a.ID}, http.StatusOK)
	if b.ID <= a.ID || b.Text != "second" {
		t.Fatalf("unexpected next task: %+v", b)
	}
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if repeat := exchange("current", privateExchange{Result: a.ID}, http.StatusOK); repeat.ID != b.ID {
		t.Fatal("duplicate confirmation advanced queue")
	}
	c.failPrivate("main")
	if err := <-second; err == nil {
		t.Fatal("stopped task reported success")
	}
	if p := exchange("current", privateExchange{}, http.StatusOK); p.ID != 0 {
		t.Fatal("stopped task was replayed")
	}
}
