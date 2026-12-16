package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/iamcheyan/hoshi/internal/tabs"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

const maxTabTranscript = 192 << 10

type privatePrompt struct {
	ID   uint64
	Text string
	done chan error
}

type privateExchange struct {
	Result     uint64
	Failed     bool
	Transcript string
}

type privateTab struct {
	queue      []privatePrompt
	transcript string
}

func (c *tabController) SubmitPrompt(_ string, _ *tabs.Session, _ string) (<-chan error, error) {
	return nil, errors.New("Read-only observer: input is only accepted from the owner window")
}

// privateBox is called with c.mu held.
func (c *tabController) privateBox(id string) *privateTab {
	if c.privateTabs == nil {
		c.privateTabs = make(map[string]*privateTab)
	}
	if c.privateTabs[id] == nil {
		c.privateTabs[id] = &privateTab{}
	}
	return c.privateTabs[id]
}

func (c *tabController) Transcript(id string, _ *tabs.Session) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b := c.privateTabs[id]; b != nil {
		return b.transcript
	}
	return ""
}

func (c *tabController) failPrivate(id string) {
	if box := c.privateTabs[id]; box != nil {
		for _, job := range box.queue {
			job.done <- errors.New("Tab stopped; delivery uncertain. Check history before retrying")
		}
		box.queue = nil
	}
}

func (c *tabController) exchangePrivate(w http.ResponseWriter, r *http.Request) {
	id, generation := r.Header.Get("X-Hoshi-Tab"), r.Header.Get("X-Hoshi-Generation")
	var exchange privateExchange
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 6*maxTabTranscript+1024)).Decode(&exchange) != nil || len(exchange.Transcript) > maxTabTranscript {
		http.Error(w, "invalid", http.StatusBadRequest)
		return
	}
	c.mu.Lock()
	if generation == "" || c.privateGenerations[id] != generation || c.sessions[id] == nil {
		c.mu.Unlock()
		http.Error(w, "invalid child", http.StatusForbidden)
		return
	}
	b := c.privateBox(id)
	b.transcript = exchange.Transcript
	if len(b.queue) > 0 && b.queue[0].ID == exchange.Result {
		var err error
		if exchange.Failed {
			err = errors.New("Task failed; draft kept. Check history before retrying")
		}
		b.queue[0].done <- err
		b.queue[0] = privatePrompt{}
		b.queue = b.queue[1:]
	}
	var next privatePrompt
	if len(b.queue) > 0 {
		next = b.queue[0]
	}
	c.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(next)
}

type privateResult struct {
	id     uint64
	failed bool
}

func (a *app) startPrivatePrompts(context.Context) (<-chan privatePrompt, chan<- privateResult) {
	return nil, nil
}

func (a *app) dispatchPrivate(prompt privatePrompt) (keepRunning bool) {
	oldLiteral := a.literalInput
	a.literalInput, a.privateDispatch = true, true
	defer func() { a.literalInput, a.privateDispatch = oldLiteral, false }()
	// The submission has its own failure/retry state in the frontend. Only
	// input composed using the native busy editor should survive here.
	a.draft, a.draftInline = nil, nil
	if !a.tabDraft {
		a.echoSupplement(prompt.Text)
	}
	parts := []terminal.Part{{Text: prompt.Text}}
	defer func() {
		// Early failures can leave dispatch's original slice in the native
		// draft. Never expose that text to the native editor for resubmission.
		if len(a.draft) != 0 && &a.draft[0] == &parts[0] {
			a.draft, a.draftInline = nil, nil
		}
	}()
	return a.dispatch(parts)
}
