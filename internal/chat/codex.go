package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	CodexProvider     = "openai-codex"
	CodexEndpoint     = "https://chatgpt.com/backend-api/codex/responses"
	DefaultCodexModel = "gpt-5.6-luna"
)

type CodexCredentials struct {
	AccessToken string `json:"access_token"`
	AccountID   string `json:"account_id"`
}

type Codex struct {
	Credentials CodexCredentials
	Client      *http.Client
	state       string
}

func NewCodex(credentials CodexCredentials, client *http.Client) *Codex {
	if client == nil {
		client = http.DefaultClient
	}
	return &Codex{Credentials: credentials, Client: client}
}

func NewStoredCodex(state string, timeout time.Duration) *Codex {
	if timeout <= 0 {
		timeout = DefaultOpenAIReadTimeout
	}
	transport := &http.Transport{DialContext: dialWithReadTimeout(&net.Dialer{Timeout: connectTimeout}, timeout), TLSHandshakeTimeout: connectTimeout, ForceAttemptHTTP2: true, IdleConnTimeout: 90 * time.Second}
	return &Codex{state: state, Client: &http.Client{Transport: transport, CheckRedirect: noRedirect}}
}

func (b *Codex) SupportsTools() bool { return true }

func (b *Codex) Send(ctx context.Context, req Request, onText func(string)) Result {
	req.Provider, req.API = CodexProvider, "openai-codex-responses"
	if req.Model == "" {
		req.Model = DefaultCodexModel
	}
	return runToolLoop(ctx, req, onText, b.sendOnce)
}

type codexContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	Detail   string `json:"detail,omitempty"`
}
type codexDeveloperMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type codexAssistantMessage struct {
	Type    string         `json:"type"`
	Role    string         `json:"role"`
	Content []codexContent `json:"content"`
	Status  string         `json:"status"`
}
type codexRequest struct {
	Model           string            `json:"model"`
	Instructions    string            `json:"instructions,omitempty"`
	Input           []json.RawMessage `json:"input"`
	Tools           []map[string]any  `json:"tools,omitempty"`
	ToolChoice      string            `json:"tool_choice,omitempty"`
	MaxOutputTokens int               `json:"max_output_tokens,omitempty"`
	Store           bool              `json:"store"`
	Stream          bool              `json:"stream"`
	Reasoning       *codexReasoning   `json:"reasoning,omitempty"`
}
type codexReasoning struct {
	Effort  string `json:"effort"`
	Summary string `json:"summary,omitempty"`
}
type codexFunctionCall struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type codexFunctionOutput struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output string `json:"output"`
}
type codexMessage struct {
	Role    string         `json:"role"`
	Content []codexContent `json:"content"`
}
type codexToolResultItem struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output string `json:"output"`
}

func codexPayload(req Request) (codexRequest, error) {
	if req.Thinking != "" && !req.Thinking.Valid() {
		return codexRequest{}, errThinkingMode
	}
	if len(req.Model) > 2048 || !modelID.MatchString(req.Model) {
		return codexRequest{}, errModel
	}
	if req.MaxOutput < 0 {
		return codexRequest{}, errLimits
	}
	for _, img := range req.Images {
		if img.Width < 1 || img.Height < 1 {
			return codexRequest{}, errImageSize
		}
		if len(img.Data) == 0 {
			return codexRequest{}, errImage
		}
		switch img.Format {
		case "png", "jpeg", "gif", "webp":
		default:
			return codexRequest{}, errImage
		}
	}
	var err error
	req, err = withPiContext(req)
	if err != nil {
		return codexRequest{}, err
	}
	if req.BlockImages || req.ImageUnsupported {
		req = withoutRequestImages(req)
	}
	if len(req.Context) == 0 {
		if err := validateSend(req); err != nil {
			return codexRequest{}, err
		}
	}
	p := codexRequest{Model: req.Model, Stream: true, Store: false}
	if hasText(req.System) {
		raw, _ := json.Marshal(codexDeveloperMessage{Role: "developer", Content: req.System})
		p.Input = append(p.Input, raw)
	}
	if req.MaxOutput > 0 {
		p.MaxOutputTokens = max(16, req.MaxOutput)
	}
	if len(req.Tools) > 0 {
		p.ToolChoice = req.ToolChoice
	} else {
		p.ToolChoice = "auto"
	}
	if req.Thinking != ThinkingOff {
		effort := "medium"
		if req.Thinking == ThinkingOn {
			effort = "high"
		}
		p.Reasoning = &codexReasoning{Effort: effort, Summary: "auto"}
	} else {
		p.Reasoning = &codexReasoning{Effort: "none"}
	}
	appendText := func(role, text string) {
		kind := "input_text"
		if role == "assistant" {
			kind = "output_text"
		}
		raw, _ := json.Marshal(codexMessage{Role: role, Content: []codexContent{{Type: kind, Text: text}}})
		p.Input = append(p.Input, raw)
	}
	for _, t := range req.History {
		appendText("user", t.User)
		raw, _ := json.Marshal(codexAssistantMessage{Type: "message", Role: "assistant", Content: []codexContent{{Type: "output_text", Text: t.Assistant}}, Status: "completed"})
		p.Input = append(p.Input, raw)
	}
	appendPrompt := func(prompt Prompt) {
		content := make([]codexContent, 0, len(prompt.Images)+1)
		for _, img := range prompt.Images {
			content = append(content, codexContent{Type: "input_image", ImageURL: "data:image/" + img.Format + ";base64," + base64Encode(img.Data)})
		}
		if prompt.Text != "" {
			content = append(content, codexContent{Type: "input_text", Text: prompt.Text})
		}
		raw, _ := json.Marshal(codexMessage{Role: "user", Content: content})
		p.Input = append(p.Input, raw)
	}
	appendPrompt(Prompt{Text: req.Text, Images: req.Images})
	for _, x := range req.InitialSteering {
		appendPrompt(x)
	}
	for _, turn := range req.ToolTurns {
		if turn.Text != "" {
			raw, _ := json.Marshal(codexAssistantMessage{Type: "message", Role: "assistant", Content: []codexContent{{Type: "output_text", Text: turn.Text}}, Status: "completed"})
			p.Input = append(p.Input, raw)
		}
		for _, call := range turn.Calls {
			b, _ := json.Marshal(codexFunctionCall{Type: "function_call", CallID: call.ID, Name: call.Name, Arguments: call.Arguments})
			p.Input = append(p.Input, b)
		}
		for _, call := range turn.Calls {
			out, _ := json.Marshal(codexToolResultItem{Type: "function_call_output", CallID: call.ID, Output: turn.Results[call.ID]})
			p.Input = append(p.Input, out)
		}
		for _, call := range turn.Calls {
			if images := turn.ResultImages[call.ID]; len(images) > 0 {
				appendPrompt(Prompt{Text: "Images returned by the tool.", Images: images})
			}
		}
		for _, x := range turn.Following {
			appendPrompt(x)
		}
	}
	for _, tool := range req.Tools {
		p.Tools = append(p.Tools, map[string]any{"type": "function", "name": tool.Name, "description": tool.Description, "parameters": tool.Parameters, "strict": false})
	}
	return p, nil
}

func base64Encode(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

func (b *Codex) sendOnce(ctx context.Context, req Request, onText func(string)) Result {
	p, err := codexPayload(req)
	if err != nil {
		return Result{StopReason: "error", Err: err}
	}
	body, err := json.Marshal(p)
	if err != nil {
		return Result{StopReason: "error", Err: err}
	}
	credentials := b.Credentials
	if b.state != "" {
		token, err := ResolveCodexToken(ctx, b.state, b.Client)
		if err != nil {
			return (&reply{}).result(ctx, "error", err)
		}
		credentials = CodexCredentials{token.AccessToken, token.AccountID}
	}
	return b.post(ctx, req, body, credentials, onText, b.state != "")
}

func (b *Codex) post(ctx context.Context, req Request, body []byte, credentials CodexCredentials, onText func(string), retry bool) Result {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, CodexEndpoint, bytes.NewReader(body))
	if err != nil {
		return Result{StopReason: "error", Err: err}
	}
	request.Header.Set("Authorization", "Bearer "+credentials.AccessToken)
	request.Header.Set("ChatGPT-Account-ID", credentials.AccountID)
	request.Header.Set("originator", "hoshi")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream")
	client := *b.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(request)
	if err != nil {
		return (&reply{}).result(ctx, "error", errors.New("Codex request failed or timed out"))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized && retry {
		resp.Body.Close()
		token, err := resolveCodexToken(ctx, b.state, b.Client, credentials.AccessToken)
		if err != nil {
			return (&reply{}).result(ctx, "error", err)
		}
		return b.post(ctx, req, body, CodexCredentials{token.AccessToken, token.AccountID}, onText, false)
	}
	if resp.StatusCode == http.StatusForbidden {
		return Result{StopReason: "error", Err: errors.New("Codex access denied; check account or model access")}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{StopReason: "error", Err: fmt.Errorf("Codex request failed (HTTP %d)", resp.StatusCode)}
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

func parseCodexSSE(r io.Reader, onText func(string), thinking ...func(string)) Result {
	var out reply
	if len(thinking) > 0 {
		out.onThinking = thinking[0]
	}
	ctx := context.Background()
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 4096), maxResponse)
	var event string
	var data strings.Builder
	remaining := maxResponse
	stop := "end_turn"
	calls := map[string]bool{}
	for scan.Scan() {
		line := scan.Text()
		remaining -= len(line) + 1
		if remaining < 0 {
			return out.result(ctx, "error", errOALimit)
		}
		if line != "" {
			if field, value, ok := strings.Cut(line, ":"); ok {
				switch field {
				case "event":
					event = strings.TrimSpace(value)
				case "data":
					data.WriteString(strings.TrimPrefix(value, " "))
					data.WriteByte('\n')
				}
			}
			continue
		}
		if data.Len() == 0 {
			event = ""
			continue
		}
		if strings.TrimSpace(data.String()) == "[DONE]" {
			break
		}
		var frame struct {
			Type, Delta string
			Item        struct {
				Type, Name, Arguments string
				CallID                string `json:"call_id"`
			}
			Response struct {
				Status string `json:"status"`
				Usage  *struct {
					InputTokens  int `json:"input_tokens"`
					OutputTokens int `json:"output_tokens"`
					InputDetails struct {
						CachedTokens int `json:"cached_tokens"`
					} `json:"input_tokens_details"`
				} `json:"usage"`
				Incomplete struct{ Reason string } `json:"incomplete_details"`
			}
		}
		if json.Unmarshal([]byte(data.String()), &frame) != nil {
			return out.result(ctx, "error", errors.New("Invalid Codex stream event"))
		}
		data.Reset()
		kind := frame.Type
		if kind == "" {
			kind = event
		}
		event = ""
		switch kind {
		case "response.output_text.delta", "response.refusal.delta":
			out.append(frame.Delta, onText)
		case "response.reasoning_summary_text.delta":
			out.appendThinking(frame.Delta)
		case "response.output_item.done":
			item := frame.Item
			if item.Type == "function_call" {
				if item.CallID == "" || item.Name == "" || !json.Valid([]byte(item.Arguments)) || calls[item.CallID] {
					return out.result(ctx, "error", errors.New("Invalid Codex tool call"))
				}
				calls[item.CallID] = true
				out.appendToolCall(len(calls), item.CallID, item.Name, item.Arguments)
			}
		case "response.completed", "response.done", "response.incomplete":
			if u := frame.Response.Usage; u != nil {
				total := u.InputTokens + u.OutputTokens
				out.usage = &Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, TotalTokens: total, CacheReadTokens: u.InputDetails.CachedTokens, PromptIncludesCache: u.InputDetails.CachedTokens > 0}
			}
			if frame.Response.Status == "failed" || frame.Response.Status == "cancelled" {
				out.toolOrder = nil
				return out.result(ctx, "error", errors.New("Codex response failed"))
			}
			if kind == "response.incomplete" || frame.Response.Status == "incomplete" || frame.Response.Incomplete.Reason != "" {
				// Never execute tool calls from an incomplete response.
				out.toolOrder = nil
				if frame.Response.Incomplete.Reason == "max_output_tokens" {
					return out.result(ctx, "max_tokens", nil)
				}
				return out.result(ctx, "error", errors.New("Incomplete Codex response"))
			}
			if len(calls) > 0 {
				stop = "tool_use"
			}
			return out.result(ctx, stop, nil)
		case "response.failed", "error":
			return out.result(ctx, "error", errors.New("Codex response failed"))
		}
	}
	if err := scan.Err(); err != nil {
		return out.result(ctx, "error", err)
	}
	return out.result(ctx, "error", errors.New("Codex stream ended before completion"))
}
