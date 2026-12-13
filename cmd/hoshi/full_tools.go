package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/iamcheyan/hoshi/internal/chat"
)

const (
	shellMaxBytes   = 50 * 1024
	shellMaxLines   = 2000
	shellMaxTimeout = 2147483.647
)

type editReplacement struct {
	start, end int
	text       string
	index      int
}

// fullTools are opt-in: callers must only advertise and dispatch these in full mode.
var fullTools = []chat.ToolDefinition{
	{Name: "write", Sequential: true, Description: "Create or overwrite a UTF-8 file, creating parent directories. Paths may be relative, absolute, or start with ~/.", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}, "content": map[string]any{"type": "string"}}, "required": []string{"path", "content"},
	}},
	{Name: "edit", Sequential: true, Description: "Edit a UTF-8 file atomically. Prefer numbered line edits with the latest revision from read or edit. Batch disjoint edits against that snapshot. Legacy oldText/newText must match uniquely.", Parameters: revisionEditSchema()},
	{Name: "shell", Sequential: true, Description: "Execute a shell command in the current directory. Returns stdout/stderr and reports the exit status on failure. Output is limited to the last 2000 lines or 50 KiB. Full truncated output is saved to a temporary file. Optional timeout in seconds; no default timeout.", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{"command": map[string]any{"type": "string"}, "timeout": map[string]any{"type": "number", "exclusiveMinimum": 0, "maximum": shellMaxTimeout}}, "required": []string{"command"},
	}},
}

func fullToolHandler(ctx context.Context, call chat.ToolCall) (chat.ToolOutput, error) {
	return fullToolHandlerWithApproval(ctx, call, nil)
}

func fullToolHandlerWithApproval(ctx context.Context, call chat.ToolCall, approve func(context.Context, chat.ToolCall) error) (chat.ToolOutput, error) {
	return fullToolHandlerWithProgress(ctx, call, approve, nil)
}

func fullToolHandlerWithProgress(ctx context.Context, call chat.ToolCall, approve func(context.Context, chat.ToolCall) error, update func(chat.ToolOutput)) (chat.ToolOutput, error) {
	return fullToolHandlerWithLimits(ctx, call, approve, update, shellMaxBytes, shellMaxLines)
}

func fullToolHandlerWithLimits(ctx context.Context, call chat.ToolCall, approve func(context.Context, chat.ToolCall) error, update func(chat.ToolOutput), outputBytes, outputLines int) (chat.ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return chat.ToolOutput{}, err
	}
	if call.Name == "edit" {
		obj, err := fullToolObject(call.Arguments)
		if err != nil {
			return editResult{Status: "invalid_arguments", Message: err.Error()}.output()
		}
		path, err := fullToolPath(obj)
		if err != nil {
			return editResult{Status: "invalid_arguments", Message: err.Error()}.output()
		}
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return editResult{Path: path}.failIO("read_failed", err)
		}
		// Authorize and edit the same resolved destination.
		ctx = context.WithValue(ctx, editTargetKey{}, target)
		approvedCall := call
		obj["path"], _ = json.Marshal(target)
		raw, _ := json.Marshal(obj)
		approvedCall.Arguments = string(raw)
		if approve != nil {
			if err := approve(ctx, approvedCall); err != nil {
				return editResult{Path: path, Status: "permission_denied", Message: err.Error()}.output()
			}
		}
		return runEditTool(ctx, call.Arguments)
	}
	if approve != nil {
		if err := approve(ctx, call); err != nil {
			return chat.ToolOutput{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return chat.ToolOutput{}, err
	}
	switch call.Name {
	case "write":
		return runWriteTool(ctx, call.Arguments)
	case "shell":
		text, err := runShellToolWithOutputLimits(ctx, call.Arguments, func(text string) {
			if update != nil {
				update(chat.ToolOutput{Text: text})
			}
		}, outputBytes, outputLines)
		return chat.ToolOutput{Text: text}, err
	default:
		return chat.ToolOutput{}, fmt.Errorf("unsupported full tool: %s", call.Name)
	}
}

// Decode required values explicitly: a missing/null string is different from "".
func fullToolObject(raw string) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := decodeToolArgs(raw, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, errors.New("tool arguments must be a JSON object")
	}
	return obj, nil
}

func fullToolString(obj map[string]json.RawMessage, key string) (string, error) {
	raw, ok := obj[key]
	var value string
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &value) != nil {
		return "", fmt.Errorf("%s must be a string", key)
	}
	if !utf8.ValidString(value) {
		return "", fmt.Errorf("%s must be UTF-8", key)
	}
	return value, nil
}

func fullToolPath(obj map[string]json.RawMessage) (string, error) {
	path, err := fullToolString(obj, "path")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(path) == "" || strings.ContainsRune(path, 0) {
		return "", errors.New("path must be non-empty and contain no NUL bytes")
	}
	return filepath.Abs(expandPath(path))
}

// Serialize mutations, including calls through different symlink aliases. Keep
// the lock until synchronous filesystem operations have finished after an abort.
var fullMutationMu sync.Mutex

func runWriteTool(ctx context.Context, raw string) (chat.ToolOutput, error) {
	obj, err := fullToolObject(raw)
	if err != nil {
		return chat.ToolOutput{}, err
	}
	path, err := fullToolPath(obj)
	if err != nil {
		return chat.ToolOutput{}, err
	}
	content, err := fullToolString(obj, "content")
	if err != nil {
		return chat.ToolOutput{}, err
	}
	fullMutationMu.Lock()
	defer fullMutationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return chat.ToolOutput{}, err
	}
	var before []byte
	existed, oversized := false, false
	if st, err := os.Stat(path); err == nil {
		if !st.Mode().IsRegular() {
			return chat.ToolOutput{}, errors.New("write requires a regular file")
		}
		existed = true
		oversized = st.Size() > 2<<20
		if !oversized {
			before, err = os.ReadFile(path)
			if err != nil {
				return chat.ToolOutput{}, err
			}
			oversized = len(before) > 2<<20
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return chat.ToolOutput{}, err
	}
	displayPath, _ := fullToolString(obj, "path")
	if existed && !oversized && string(before) == content {
		return chat.ToolOutput{Text: "No content changes in " + displayPath}, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return chat.ToolOutput{}, err
	}
	if err := ctx.Err(); err != nil {
		return chat.ToolOutput{}, err
	}
	if err := os.WriteFile(path, []byte(content), 0666); err != nil {
		return chat.ToolOutput{}, err
	}
	if err := ctx.Err(); err != nil {
		return chat.ToolOutput{}, err
	}
	preview := "(diff omitted: previous file exceeds 2 MiB)"
	if !oversized {
		preview = fileChangeDiff(string(before), content, existed)
	}
	return chat.ToolOutput{Text: "Successfully wrote to " + displayPath, Preview: preview, Delta: &chat.FileDelta{Before: string(before), After: content, Created: !existed, Omitted: oversized}}, nil
}

func applyEditReplacements(content string, replacements []editReplacement) string {
	var out strings.Builder
	position := 0
	for _, r := range replacements {
		if r.start < position {
			return content
		}
		out.WriteString(content[position:r.start])
		out.WriteString(r.text)
		position = r.end
	}
	out.WriteString(content[position:])
	return out.String()
}

func parsePiEditArguments(obj map[string]json.RawMessage) ([]map[string]json.RawMessage, error) {
	var edits []map[string]json.RawMessage
	raw := obj["edits"]
	if len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		if err := json.Unmarshal(raw, &edits); err == nil && len(edits) > 0 {
			return edits, nil
		}
		var single map[string]json.RawMessage
		if err := json.Unmarshal(raw, &single); err == nil && single != nil {
			edits = []map[string]json.RawMessage{single}
		} else {
			var encoded string
			if json.Unmarshal(raw, &encoded) != nil || json.Unmarshal([]byte(encoded), &edits) != nil {
				if json.Unmarshal([]byte(encoded), &single) != nil || single == nil {
					return nil, errors.New("invalid edits argument")
				}
				edits = []map[string]json.RawMessage{single}
			}
		}
	}
	if legacyOld, ok := obj["oldText"]; ok {
		if _, hasNew := obj["newText"]; hasNew {
			edits = append(edits, map[string]json.RawMessage{"oldText": legacyOld, "newText": obj["newText"]})
		}
	}
	if len(edits) == 0 {
		return nil, errors.New("no edits supplied")
	}
	return edits, nil
}

// shellCapture retains bounded memory while spooling complete output to disk.
// exec serializes writes because stdout and stderr share this writer.
type shellCapture struct {
	mu        sync.Mutex
	file      *os.File
	tail      []byte
	truncated bool
	maxBytes  int
	maxLines  int
}

func (c *shellCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.file != nil {
		if _, err := c.file.Write(p); err != nil {
			return 0, err
		}
	}
	c.tail = append(c.tail, p...)
	maxBytes := c.maxBytes
	if maxBytes <= 0 {
		maxBytes = shellMaxBytes
	}
	if len(c.tail) > maxBytes {
		c.tail = append([]byte(nil), c.tail[len(c.tail)-maxBytes:]...)
		for len(c.tail) > 0 && !utf8.RuneStart(c.tail[0]) {
			c.tail = c.tail[1:]
		}
		c.truncated = true
	}
	// A final newline terminates a line, it does not create another output line.
	end := len(c.tail)
	if end > 0 && c.tail[end-1] == '\n' {
		end--
	}
	lines := 1
	for i := end - 1; i >= 0; i-- {
		if c.tail[i] == '\n' {
			lines++
			maxLines := c.maxLines
			if maxLines <= 0 {
				maxLines = shellMaxLines
			}
			if lines > maxLines {
				c.tail = c.tail[i+1:]
				c.truncated = true
				break
			}
		}
	}
	return len(p), nil
}

func (c *shellCapture) snapshot() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.ToValidUTF8(string(c.tail), "�")
}

func runShellTool(ctx context.Context, raw string) (string, error) {
	return runShellToolWithUpdates(ctx, raw, nil)
}

func runShellToolWithUpdates(ctx context.Context, raw string, update func(string)) (string, error) {
	return runShellToolWithOutputLimits(ctx, raw, update, shellMaxBytes, shellMaxLines)
}

func runShellToolWithOutputLimits(ctx context.Context, raw string, update func(string), outputBytes, outputLines int) (string, error) {
	obj, err := fullToolObject(raw)
	if err != nil {
		return "", err
	}
	command, err := fullToolString(obj, "command")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(command) == "" || strings.ContainsRune(command, 0) {
		return "", errors.New("command must be non-empty and contain no NUL bytes")
	}
	if rawTimeout, ok := obj["timeout"]; ok {
		var seconds float64
		if bytes.Equal(bytes.TrimSpace(rawTimeout), []byte("null")) || json.Unmarshal(rawTimeout, &seconds) != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 || seconds > shellMaxTimeout {
			return "", errors.New("timeout must be a positive number of seconds, at most 2147483.647")
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, max(time.Nanosecond, time.Duration(seconds*float64(time.Second))))
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	shell, argv := "bash", []string{"-c", command}
	if runtime.GOOS == "windows" {
		shell, argv = "cmd", []string{"/C", command}
	}
	cmd := exec.CommandContext(ctx, shell, argv...)
	// Setpgid is Unix-only. Reflection keeps this file buildable on Windows.
	if runtime.GOOS != "windows" {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
		if field := reflect.ValueOf(cmd.SysProcAttr).Elem().FieldByName("Setpgid"); field.IsValid() {
			field.SetBool(true)
		}
		cmd.Cancel = func() error {
			group, err := os.FindProcess(-cmd.Process.Pid)
			if err != nil {
				return err
			}
			return group.Kill()
		}
	}
	cmd.WaitDelay = time.Second
	file, err := os.CreateTemp("", "hoshi-shell-*.log")
	if err != nil {
		return "", err
	}
	capture := &shellCapture{file: file, maxBytes: outputBytes, maxLines: outputLines}
	defer func() {
		file.Close()
		if !capture.truncated {
			os.Remove(file.Name())
		}
	}()
	stdout := &shellCapture{maxBytes: max(1, outputBytes/2), maxLines: max(1, outputLines/2)}
	stderr := &shellCapture{maxBytes: max(1, outputBytes/2), maxLines: max(1, outputLines/2)}
	cmd.Stdout = io.MultiWriter(capture, stdout)
	cmd.Stderr = io.MultiWriter(capture, stderr)
	stopUpdates := make(chan struct{})
	updatesDone := make(chan struct{})
	if update != nil {
		go func() {
			defer close(updatesDone)
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopUpdates:
					return
				case <-ticker.C:
					if snapshot := capture.snapshot(); snapshot != "" {
						update(snapshot)
					}
				}
			}
		}()
	}
	runErr := cmd.Run()
	if update != nil {
		close(stopUpdates)
		<-updatesDone
	}
	closeErr := file.Close()
	text := capture.snapshot()
	if runErr != nil {
		streamText := func(stream *shellCapture) string {
			result := stream.snapshot()
			if result == "" {
				return "(no output)"
			}
			if stream.truncated {
				return "[tail]\n" + result
			}
			return result
		}
		if stdout.truncated || stderr.truncated {
			capture.truncated = true
		}
		text = "stdout:\n" + streamText(stdout) + "\nstderr:\n" + streamText(stderr)
	} else if text == "" {
		text = "(no output)"
	}
	if capture.truncated {
		text += "\n[output truncated; Full output: " + file.Name() + "]"
	}
	if closeErr != nil {
		return text, fmt.Errorf("saving shell output: %w", closeErr)
	}
	if err := ctx.Err(); err != nil {
		return text, fmt.Errorf("command canceled or timed out: %w", err)
	}
	if runErr != nil {
		return text, fmt.Errorf("command failed: %w", runErr)
	}
	return text, nil
}

// Keep the writer contract explicit for exec's shared stdout/stderr copy loop.
var _ io.Writer = (*shellCapture)(nil)
