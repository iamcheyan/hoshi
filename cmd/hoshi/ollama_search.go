package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const ollamaSearchPluginID = "ollama-model-search"
const maxOllamaSearchBytes = 2 << 20

var ollamaModelIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
var ollamaResultPattern = regexp.MustCompile(`(?s)<a\b[^>]*href="/library/([a-zA-Z0-9][a-zA-Z0-9._-]{0,127})"[^>]*>(.*?)</a>`)
var ollamaResultBodyPattern = regexp.MustCompile(`(?s)<h2[^>]*>.*?<span[^>]*>([^<]+)</span>.*?</h2>.*?<p[^>]*>(.*?)</p>`)
var ollamaTagPattern = regexp.MustCompile(`(?s)<a\b[^>]*href="/library/([a-zA-Z0-9][a-zA-Z0-9._-]{0,127}:[a-zA-Z0-9][a-zA-Z0-9._-]{0,127})"[^>]*>(.*?)</a>`)
var ollamaTagSizePattern = regexp.MustCompile(`•\s*([0-9]+(?:\.[0-9]+)?\s*(?:KB|MB|GB|TB))\s*•`)
var htmlTagPattern = regexp.MustCompile(`<[^>]*>`)

type ollamaSearchPluginConfig struct {
	SchemaVersion int    `json:"schema_version"`
	SearchURL     string `json:"search_url"`
	ModelURL      string `json:"model_url"`
	MaxResults    int    `json:"max_results"`
}

type ollamaSearchResult struct {
	Model   string
	Summary string
}

func ollamaSearchPluginEnabled() bool {
	_, err := pluginManager().PackagePath(ollamaSearchPluginID)
	return err == nil
}

func searchOllamaModels(ctx context.Context, query string) ([]ollamaSearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 200 {
		return nil, errors.New("Ollama search query must contain 1 to 200 characters")
	}
	manager := pluginManager()
	root, err := manager.PackagePath(ollamaSearchPluginID)
	if err != nil {
		return nil, errors.New("Ollama model search plugin is not enabled")
	}
	configPath := filepath.Join(root, "search.json")
	configData, err := os.ReadFile(configPath)
	if err != nil {
		return nil, errors.New("Ollama model search plugin configuration is missing")
	}
	var config ollamaSearchPluginConfig
	if err := json.Unmarshal(configData, &config); err != nil || config.SchemaVersion != 1 || config.SearchURL != "https://ollama.com/search?q={query}" || config.ModelURL != "https://ollama.com/library/{model}" || config.MaxResults < 1 || config.MaxResults > 20 {
		return nil, errors.New("invalid Ollama model search plugin configuration")
	}
	requestURL := strings.Replace(config.SearchURL, "{query}", url.QueryEscape(query), 1) + "&c=local"
	body, err := fetchOllamaLibrary(ctx, requestURL)
	if err != nil {
		return nil, err
	}
	return parseOllamaSearchResults(body, config.MaxResults), nil
}

func fetchOllamaLibrary(ctx context.Context, requestURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Hoshi-Ollama-Model-Search/1.0")
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || req.URL.Scheme != "https" || req.URL.Hostname() != "ollama.com" {
			return errors.New("unsafe Ollama search redirect")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("search Ollama Library: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search Ollama Library: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOllamaSearchBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxOllamaSearchBytes {
		return nil, errors.New("Ollama search response exceeds size limit")
	}
	return body, nil
}

func parseOllamaSearchResults(body []byte, limit int) []ollamaSearchResult {
	matches := ollamaResultPattern.FindAllSubmatch(body, -1)
	results := make([]ollamaSearchResult, 0, len(matches))
	seen := make(map[string]bool)
	for _, match := range matches {
		model := string(match[1])
		if !ollamaModelIDPattern.MatchString(model) || seen[model] {
			continue
		}
		fields := ollamaResultBodyPattern.FindSubmatch(match[2])
		if fields == nil {
			continue
		}
		name := strings.TrimSpace(html.UnescapeString(string(fields[1])))
		if name != model {
			continue
		}
		summary := strings.Join(strings.Fields(htmlTagPattern.ReplaceAllString(string(fields[2]), " ")), " ")
		summary = strings.TrimSpace(html.UnescapeString(summary))
		if runes := []rune(summary); len(runes) > 110 {
			summary = string(runes[:109]) + "…"
		}
		results = append(results, ollamaSearchResult{Model: model, Summary: summary})
		seen[model] = true
		if len(results) >= limit {
			break
		}
	}
	return results
}

type ollamaTag struct{ ID, Size string }

func ollamaLibraryTags(ctx context.Context, model string) ([]ollamaTag, error) {
	if !ollamaModelIDPattern.MatchString(model) {
		return nil, errors.New("invalid Ollama model name")
	}
	body, err := fetchOllamaLibrary(ctx, "https://ollama.com/library/"+model+"/tags")
	if err != nil {
		return nil, err
	}
	return parseOllamaTags(body, model), nil
}

func parseOllamaTags(body []byte, model string) []ollamaTag {
	var tags []ollamaTag
	seen := make(map[string]bool)
	for _, match := range ollamaTagPattern.FindAllSubmatch(body, -1) {
		id := string(match[1])
		if seen[id] || !strings.HasPrefix(id, model+":") {
			continue
		}
		plain := html.UnescapeString(htmlTagPattern.ReplaceAllString(string(match[2]), " "))
		size := ollamaTagSizePattern.FindStringSubmatch(plain)
		if size == nil {
			continue
		}
		tags = append(tags, ollamaTag{ID: id, Size: size[1]})
		seen[id] = true
	}
	return tags
}
