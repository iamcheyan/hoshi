package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CodexModels fetches the subscription model catalog. Only models explicitly
// advertised for listing are returned; hidden internal models are excluded.
func CodexModels(ctx context.Context, state string, client *http.Client) ([]string, error) {
	token, err := ResolveCodexToken(ctx, state, client)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = http.DefaultClient
	}
	c := *client
	c.Timeout = 10 * time.Second
	c.CheckRedirect = noRedirect
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://chatgpt.com/backend-api/codex/models?client_version=1.0.0", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	if token.AccountID != "" {
		req.Header.Set("ChatGPT-Account-ID", token.AccountID)
	}
	req.Header.Set("originator", "codex_cli_rs")
	req.Header.Set("User-Agent", "codex_cli_rs/1.0.0")
	resp, err := c.Do(req)
	if err != nil {
		return nil, errors.New("Codex model catalog request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Codex model catalog returned HTTP %d", resp.StatusCode)
	}
	var catalog struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&catalog); err != nil {
		return nil, errors.New("invalid Codex model catalog")
	}
	seen := map[string]bool{}
	var models []string
	for _, m := range catalog.Models {
		id := strings.TrimSpace(m.Slug)
		if m.Visibility != "list" || id == "" || len(id) > 200 || strings.ContainsAny(id, "\r\n\x1b") || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, id)
	}
	if len(models) == 0 {
		return nil, errors.New("Codex model catalog contains no visible models")
	}
	return models, nil
}
