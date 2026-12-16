package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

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

func (c *tabController) SubmitPrompt(id string, session *tabs.Session, text string) (<-chan error, error) {
	if len(text) > tabs.MaxPrivatePrompt || strings.TrimSpace(text) == "" {
		return nil, errors.New("Invalid private prompt")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if session == nil || c.sessions[id] != session {
		return nil, errors.New("Tab is not ready; draft kept")
	}
	box := c.privateBox(id)
	if len(box.queue) >= 16 {
		return nil, errors.New("Tab queue is full; draft kept")
	}
	c.privateSerial++
	job := privatePrompt{ID: c.privateSerial, Text: text, done: make(chan error, 1)}
	box.queue = append(box.queue, job)
	return job.done, nil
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

func (a *app) startPrivatePrompts(ctx context.Context) (<-chan privatePrompt, chan<- privateResult) {
	generation := os.Getenv("HOSHI_TAB_GENERATION")
	if !tabEnabled() || generation == "" {
		return nil, nil
	}
	inbox := make(chan privatePrompt, 1)
	results := make(chan privateResult, 1)
	window := a.chatWindow
	go func() {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		client := &http.Client{Timeout: time.Second}
		var received uint64
		var result privateResult
		for {
			select {
			case result = <-results:
			default:
			}
			exchange := privateExchange{Result: result.id, Failed: result.failed}
			if window != nil {
				exchange.Transcript = window.SharedTranscript(96, maxTabTranscript)
			}
			body, _ := json.Marshal(exchange)
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+os.Getenv("HOSHI_TAB_ENDPOINT")+"/private", bytes.NewReader(body))
			if err != nil {
				return
			}
			req.Header.Set("Authorization", "Bearer "+os.Getenv("HOSHI_TAB_TOKEN"))
			req.Header.Set("X-Hoshi-Tab", os.Getenv("HOSHI_TAB_ID"))
			req.Header.Set("X-Hoshi-Generation", generation)
			if resp, err := client.Do(req); err == nil {
				var next privatePrompt
				if resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 6*tabs.MaxPrivatePrompt+1024)).Decode(&next) == nil && next.ID > received {
					inbox <- next
					received = next.ID
				}
				resp.Body.Close()
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return inbox, results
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
