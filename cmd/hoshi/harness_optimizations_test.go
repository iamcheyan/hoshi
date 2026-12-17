package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

func TestFullModeSystemPromptIncludesWorkspaceContext(t *testing.T) {
	dir := chdirTempWorkspace(t)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	prompt := workspaceSystemPromptWithMode("", []string{"ls", "read", "write", "edit", "shell", "web_search"}, false, true, true, true, 0, 32)
	for _, want := range []string{
		"You are a local coding assistant working from",
		"Top-level entries: README.md",
		"Tools: ls, read, write, edit, shell, web_search.",
		"call web_search",
		"other local directories read-only",
		"batch disjoint line edits",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("full prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestFullModeAllowsParallelReadOnlyDispatch(t *testing.T) {
	dir := chdirTempWorkspace(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("alpha\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Hold a read lock and verify a full-mode read tool can acquire RLock concurrently.
	fullToolDispatchMu.RLock()
	defer fullToolDispatchMu.RUnlock()

	a := &app{cfg: store.Settings{Harness: store.HarnessFull}}
	done := make(chan error, 1)
	go func() {
		out, err := a.workspaceRichToolHandler(context.Background(), chat.ToolCall{
			Name:      "read",
			Arguments: `{"path":"a.txt"}`,
		})
		if err == nil && !strings.Contains(out.Text, "alpha") {
			err = os.ErrInvalid
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("read under shared RLock failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("read tool deadlocked behind fullToolDispatchMu RLock")
	}
}

func TestMainToolLoopSoftWrapUpAtMaxRounds(t *testing.T) {
	var requests atomic.Int32
	var sawNoTools atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		var body struct {
			Tools []any `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if len(body.Tools) == 0 {
			sawNoTools.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"finish_reason": "stop",
					"message":       map[string]any{"role": "assistant", "content": "final wrap-up answer"},
				}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"finish_reason": "tool_calls",
				"message": map[string]any{
					"role": "assistant",
					"tool_calls": []any{map[string]any{
						"id":       "call_" + string(rune('0'+n)),
						"type":     "function",
						"function": map[string]string{"name": "ls", "arguments": `{}`},
					}},
				},
			}},
		})
	}))
	defer srv.Close()

	req := chat.Request{
		Model:         "m1",
		Text:          "check workspace",
		MaxToolRounds: 2,
		Tools:         workspaceTools[:1],
		ToolHandler: func(context.Context, chat.ToolCall) (string, error) {
			return "ok.txt", nil
		},
	}
	res := chat.NewOpenAI(srv.URL+"/v1/chat/completions", false).Send(context.Background(), req, nil)
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if !sawNoTools.Load() || res.Text != "final wrap-up answer" || requests.Load() != 3 {
		t.Fatalf("wrap-up failed: sawNoTools=%v text=%q requests=%d", sawNoTools.Load(), res.Text, requests.Load())
	}
}

func TestSubagentSoftLandingReturnsSummary(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		var body struct {
			Tools []any `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if len(body.Tools) == 0 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"finish_reason": "stop",
					"message":       map[string]any{"role": "assistant", "content": "converged summary"},
				}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"finish_reason": "tool_calls",
				"message": map[string]any{
					"role": "assistant",
					"tool_calls": []any{map[string]any{
						"id":       "c" + string(rune('0'+n)),
						"type":     "function",
						"function": map[string]string{"name": "ls", "arguments": `{}`},
					}},
				},
			}},
		})
	}))
	defer srv.Close()

	req := chat.Request{
		Model:     "m1",
		Tools:     workspaceTools[:1],
		MaxOutput: subagentMaxTokens,
		ToolHandler: func(context.Context, chat.ToolCall) (string, error) {
			return "a.go", nil
		},
	}
	out, _, err := runSubagent(context.Background(), chat.NewOpenAI(srv.URL+"/v1/chat/completions", false), req, `{"task":"inspect"}`, time.Minute)
	if err != nil || out.Text != "converged summary" || int(requests.Load()) != subagentMaxRounds {
		t.Fatalf("out=%q err=%v requests=%d", out.Text, err, requests.Load())
	}
}

func TestWriteToolReturnsRevisionAndRejectsNul(t *testing.T) {
	dir := chdirTempWorkspace(t)
	path := filepath.Join(dir, "doc.txt")
	content := "line1\nline2\n"
	out, err := fullToolHandler(context.Background(), chat.ToolCall{
		Name:      "write",
		Arguments: marshalTestJSON(t, map[string]any{"path": path, "content": content}),
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRev := fileRevision(content)
	if !strings.Contains(out.Text, wantRev) {
		t.Fatalf("write output missing revision %s: %q", wantRev, out.Text)
	}
	// Writing NUL bytes must be rejected.
	if _, err := fullToolHandler(context.Background(), chat.ToolCall{
		Name:      "write",
		Arguments: marshalTestJSON(t, map[string]any{"path": path, "content": "bad\x00data"}),
	}); err == nil {
		t.Fatal("expected NUL content to be rejected")
	}
}

func TestWriteTargetUnchangedDetectsConcurrentModification(t *testing.T) {
	path := filepath.Join(t.TempDir(), "target.txt")
	before := []byte("before")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !writeTargetUnchanged(path, true, info, before, false) {
		t.Fatal("unchanged target rejected")
	}
	if err := os.WriteFile(path, []byte("external change"), 0600); err != nil {
		t.Fatal(err)
	}
	if writeTargetUnchanged(path, true, info, before, false) {
		t.Fatal("concurrent modification was not detected")
	}
}

func TestShellFailedOutputSharesBudgetAcrossStreams(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell command")
	}
	chdirTempWorkspace(t)
	// Output 600 bytes on stdout and 0 on stderr with a 1000-byte total budget.
	// Previously stdout was capped at outputBytes/2 (500 bytes) and truncated unnecessarily.
	text, err := runShellToolWithOutputLimits(context.Background(), `{"command":"head -c 600 /dev/zero | tr '\\0' 'a'; exit 1"}`, nil, 1000, 100)
	if err == nil {
		t.Fatal("expected failure")
	}
	if strings.Contains(text, "[tail]") || strings.Contains(text, "output truncated") {
		t.Fatalf("stdout under total budget should not be truncated: %q", text)
	}
	if !strings.Contains(text, strings.Repeat("a", 600)) {
		t.Fatalf("missing full 600-byte stdout: len=%d", len(text))
	}
}

func TestShellFailedOutputSharesLineBudgetAcrossStreams(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell command")
	}
	chdirTempWorkspace(t)
	text, err := runShellToolWithOutputLimits(context.Background(), `{"command":"yes x | head -n 1200; yes y | head -n 1200 >&2; exit 1"}`, nil, 1<<20, 200)
	if err == nil {
		t.Fatal("expected failure")
	}
	if got := countCapturedLines(text); got > 200 {
		t.Fatalf("combined output has %d lines, limit is 200", got)
	}
	if !strings.Contains(text, "[tail]") && !strings.Contains(text, "output truncated") {
		t.Fatalf("missing truncation indication: %q", text[len(text)-min(len(text), 200):])
	}
}

func TestReadBoundedLineCapsMemory(t *testing.T) {
	huge := strings.Repeat("x", 4096) + "\nsecond\n"
	r := bufio.NewReaderSize(strings.NewReader(huge), 64)
	first, err := readBoundedLine(r, 128)
	if err != nil || len(first) != 128 {
		t.Fatalf("first len=%d err=%v", len(first), err)
	}
	second, err := readBoundedLine(r, 128)
	if err != nil || second != "second\n" {
		t.Fatalf("second=%q err=%v", second, err)
	}
}

func TestMCPFingerprintTracksEnvironmentBackedHeaders(t *testing.T) {
	t.Setenv("HOSHI_TEST_MCP_TOKEN", "first")
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"remote":{"headers":{"Authorization":"Bearer ${HOSHI_TEST_MCP_TOKEN}"}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	before := mcpConfigFingerprint(path, dir)
	t.Setenv("HOSHI_TEST_MCP_TOKEN", "second")
	after := mcpConfigFingerprint(path, dir)
	if before == after {
		t.Fatal("environment-backed MCP credentials did not invalidate cached manager")
	}
}

func TestEnsureMCPReusesAndInvalidatesOnConfigChange(t *testing.T) {
	dir := t.TempDir()
	userCfg := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(userCfg, []byte(`{"mcpServers":{}}`), 0644); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	defer a.closeMCP()

	m1 := a.ensureMCP(context.Background(), userCfg, dir)
	m2 := a.ensureMCP(context.Background(), userCfg, dir)
	if m1 != m2 {
		t.Fatal("expected ensureMCP to reuse manager when config is unchanged")
	}
	if err := os.WriteFile(userCfg, []byte(`{"mcpServers": { }}`), 0644); err != nil {
		t.Fatal(err)
	}
	m3 := a.ensureMCP(context.Background(), userCfg, dir)
	if m3 == m1 {
		t.Fatal("expected ensureMCP to reload manager when config changes")
	}
	// Verify concurrent callers don't race.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = a.ensureMCP(context.Background(), userCfg, dir)
		}()
	}
	wg.Wait()
}

func marshalTestJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
