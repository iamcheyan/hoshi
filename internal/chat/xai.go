package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// XAI uses OAuth credentials with the xAI Responses endpoint; API-key OpenAI remains separate.
type XAI struct {
	state  string
	client *http.Client
}

func NewStoredXAI(state string, timeout time.Duration) *XAI {
	return &XAI{state: state, client: NewStoredCodex(state, timeout).Client}
}
func (b *XAI) SupportsTools() bool { return true }
func (b *XAI) Send(ctx context.Context, req Request, onText func(string)) Result {
	req.Provider, req.API = XAIProvider, "openai-responses"
	if req.Model == "" {
		req.Model = DefaultXAIModel
	}
	return runToolLoop(ctx, req, onText, b.sendOnce)
}
func (b *XAI) sendOnce(ctx context.Context, req Request, onText func(string)) Result {
	p, e := codexPayload(req)
	if e != nil {
		return Result{StopReason: "error", Err: e}
	}
	// xAI models do not universally support reasoning effort "none".
	if req.Thinking == ThinkingOff {
		p.Reasoning = nil
	}
	body, e := json.Marshal(p)
	if e != nil {
		return Result{StopReason: "error", Err: e}
	}
	t, e := resolveXAIToken(ctx, b.state, b.client, "")
	if e != nil {
		return Result{StopReason: "error", Err: e}
	}
	return b.post(ctx, req, body, t.AccessToken, onText, true)
}
func (b *XAI) post(ctx context.Context, req Request, body []byte, token string, onText func(string), retry bool) Result {
	r, e := http.NewRequestWithContext(ctx, http.MethodPost, XAIEndpoint, bytes.NewReader(body))
	if e != nil {
		return Result{StopReason: "error", Err: e}
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/event-stream")
	client := *b.client
	client.CheckRedirect = noRedirect
	resp, e := client.Do(r)
	if e != nil {
		return Result{StopReason: "error", Err: errors.New("xAI request failed or timed out")}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized && retry {
		resp.Body.Close()
		t, e := resolveXAIToken(ctx, b.state, b.client, token)
		if e != nil {
			return Result{StopReason: "error", Err: e}
		}
		return b.post(ctx, req, body, t.AccessToken, onText, false)
	}
	if resp.StatusCode == http.StatusForbidden {
		return Result{StopReason: "error", Err: errors.New("xAI access denied; check subscription, account and model access")}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{StopReason: "error", Err: fmt.Errorf("xAI request failed (HTTP %d)", resp.StatusCode)}
	}
	var thinking func(string)
	if req.Thinking != ThinkingOff {
		thinking = req.OnThinking
	}
	result := parseCodexSSE(resp.Body, onText, thinking)
	if ctx.Err() != nil {
		result.StopReason, result.Err = "interrupted", ctx.Err()
	}
	return result
}
