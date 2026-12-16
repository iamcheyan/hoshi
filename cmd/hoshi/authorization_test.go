package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

func TestReadonlyAuthorizationDoesNotGateOutsideReadAccess(t *testing.T) {
	a := app{cfg: store.Settings{Harness: store.HarnessReadOnly}}
	if err := a.authorizeFullTool(context.Background(), chat.ToolCall{Name: "read", Arguments: `{"path":"/etc/hosts"}`}); err != nil {
		t.Fatal(err)
	}
}

func TestFullAuthorizationOnlyPromptsForWritesOutsideWorkspace(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	a := app{cfg: store.Settings{Harness: store.HarnessFull}}
	cases := []chat.ToolCall{{Name: "write", Arguments: `{"path":"inside.txt","content":"ok"}`}, {Name: "shell", Arguments: `{"command":"ls -la"}`}, {Name: "shell", Arguments: `{"command":"rm -rf build"}`}, {Name: "shell", Arguments: `{"command":"echo $(id) > output.txt"}`}}
	if err := a.authorizeFullTool(context.Background(), cases[0]); err != nil {
		t.Fatalf("inside write should not prompt: %v", err)
	}
	if err := a.authorizeFullTool(context.Background(), cases[1]); err != nil {
		t.Fatalf("read-only shell should not prompt: %v", err)
	}
	for _, call := range cases[2:] {
		if err := a.authorizeFullTool(context.Background(), call); err != nil {
			t.Fatalf("Pi-style shell execution should not prompt for %s: %v", call.Arguments, err)
		}
	}
	args, err := json.Marshal(map[string]string{"path": filepath.Join(outside, "outside.txt"), "content": "no"})
	if err != nil {
		t.Fatal(err)
	}
	outsideCall := chat.ToolCall{Name: "write", Arguments: string(args)}
	if err := a.authorizeFullTool(context.Background(), outsideCall); err == nil || !strings.Contains(err.Error(), "no interactive approval") {
		t.Fatalf("expected fail-closed authorization for outside write: %v", err)
	}
}

func TestFullAuthorizationUsesSymlinkDestination(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, "outside-link"); err != nil {
		t.Skip(err)
	}
	path := filepath.Join(root, "outside-link", "target.txt")
	resolved, err := resolveAuthorizationPath(path)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		t.Fatal(err)
	}
	if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("symlink target classified as inside: %s", resolved)
	}
}

func TestDanglingSymlinkWriteFailsClosed(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outside, "created.txt")
	if err := os.Symlink(outsideFile, "link"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	a := app{cfg: store.Settings{Harness: store.HarnessFull}}
	call := func(path string) error {
		args, err := json.Marshal(map[string]string{"path": path, "content": "written"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = fullToolHandlerWithApproval(context.Background(), chat.ToolCall{Name: "write", Arguments: string(args)}, a.authorizeFullTool)
		return err
	}
	for _, path := range []string{"link", filepath.Join("link", "child")} {
		if err := call(path); err == nil {
			t.Fatalf("dangling symlink write %q succeeded without authorization", path)
		}
	}
	if _, err := os.Stat(outsideFile); !os.IsNotExist(err) {
		t.Fatalf("outside file created: %v", err)
	}
	if err := call(filepath.Join("new", "inside.txt")); err != nil {
		t.Fatalf("ordinary inside write failed: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "new", "inside.txt")); err != nil || string(data) != "written" {
		t.Fatalf("inside write = %q, %v", data, err)
	}
}

func TestApprovalCallbackCancelsBeforeMutation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outside.txt")
	_, err := fullToolHandlerWithApproval(context.Background(), chat.ToolCall{Name: "write", Arguments: `{"path":"` + path + `","content":"x"}`}, func(context.Context, chat.ToolCall) error { return errors.New("denied") })
	if err == nil {
		t.Fatal("expected denial")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("denied write happened: %v", err)
	}
}

func TestFullApprovalLabelUsesInlineMarkedLines(t *testing.T) {
	a := app{lang: "en"}
	got := a.fullApprovalLabel("write", "/tmp/output.txt", "write outside the workspace")
	want := "! Full harness permission requested\n! write · /tmp/output.txt\n! write outside the workspace"
	if got != want {
		t.Fatalf("approval label = %q, want %q", got, want)
	}
	zh := app{lang: "zh"}
	if got := zh.fullApprovalLabel("edit", "/tmp/output.txt", ""); got != "! 需要完整工具权限\n! edit · /tmp/output.txt" {
		t.Fatalf("approval label without reason = %q", got)
	}
}

func TestAuthorizationResultIsOneMarkedAuditLine(t *testing.T) {
	var out strings.Builder
	a := app{out: &out, lang: "en"}
	a.authorizationResult(true, "edit", "/tmp/output.txt")
	if got, want := strings.TrimSpace(out.String()), "✓ Approved once · edit · /tmp/output.txt"; got != want {
		t.Fatalf("authorization audit = %q, want %q", got, want)
	}
}
