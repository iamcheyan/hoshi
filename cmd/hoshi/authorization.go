package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

// authorizeFullTool preserves Hoshi's per-write path boundary. Shell commands
// run like Pi's built-in bash tool without per-command approval prompts.
func (a *app) authorizeFullTool(ctx context.Context, call chat.ToolCall) error {
	if a.cfg.Harness != store.HarnessFull {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	switch call.Name {
	case "write", "edit":
		obj, err := fullToolObject(call.Arguments)
		if err != nil {
			return err
		}
		raw, err := fullToolString(obj, "path")
		if err != nil {
			return err
		}
		path, err := filepath.Abs(expandPath(raw))
		if err != nil {
			return err
		}
		path, err = resolveAuthorizationPath(path)
		if err != nil {
			return err
		}
		if target, ok := ctx.Value(editTargetKey{}).(string); ok && target != path {
			return errEditRace
		}
		root, err := os.Getwd()
		if err != nil {
			return err
		}
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return a.confirmFullTool(ctx, call.Name, path, "write outside the workspace")
		}
	}
	return ctx.Err()
}

// Resolve existing symlink ancestors before classifying a destination, so a
// path lexically inside the workspace cannot write through an outside link.
func resolveAuthorizationPath(path string) (string, error) {
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return filepath.Clean(resolved), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		// EvalSymlinks also returns ENOENT for a dangling link. Never treat
		// that link itself as a missing path component: WriteFile follows it.
		info, statErr := os.Lstat(path)
		if statErr == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("cannot authorize dangling symlink %q", path)
		}
		if statErr != nil && !os.IsNotExist(statErr) {
			return "", statErr
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", err
		}
		suffix = append(suffix, filepath.Base(path))
		path = parent
	}
}

func (a *app) confirmFullTool(ctx context.Context, tool, target, reason string) error {
	if !a.interactive || a.editor == nil {
		return fmt.Errorf("%s requires per-operation authorization in full harness; no interactive approval UI is available", tool)
	}
	if a.busyBrowserPause != nil {
		a.busyBrowserPause(true)
		a.editor.DiscardQueuedBusyInput()
		defer a.busyBrowserPause(false)
	}
	prompt := "? " + a.tr("输入以下验证码并按 Enter 允许一次；其他输入取消：", "Type this code and press Enter to allow once; other input cancels:", "一度だけ許可するにはコードを入力して Enter、その他はキャンセル：")
	allowed, err := a.editor.ConfirmChallengeContext(ctx, a.fullApprovalLabel(tool, target, reason), prompt)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !allowed {
		a.authorizationResult(false, tool, target)
		return fmt.Errorf("%s was not authorized", tool)
	}
	a.authorizationResult(true, tool, target)
	return nil
}

// fullApprovalLabel shows the operation and why it needs approval as ordinary
// transcript lines, with the label in the first column and content in the third.
func (a *app) fullApprovalLabel(tool, target, reason string) string {
	lines := []string{"! " + a.tr("需要完整工具权限", "Full harness permission requested", "Full harness の許可が必要です")}
	detail := "! " + tool
	if target = strings.TrimSpace(target); target != "" {
		detail += " · " + target
	}
	lines = append(lines, detail)
	if reason = strings.TrimSpace(reason); reason != "" {
		lines = append(lines, "! "+reason)
	}
	return strings.Join(lines, "\n")
}

func (a *app) authorizationResult(allowed bool, tool, target string) {
	marker, result := "✓", a.tr("已批准一次", "Approved once", "一度だけ許可しました")
	if !allowed {
		marker, result = "✗", a.tr("已取消授权", "Authorization cancelled", "許可をキャンセルしました")
	}
	detail := tool
	if target = strings.TrimSpace(target); target != "" {
		detail += " · " + target
	}
	fmt.Fprintln(a.out, a.statusText(marker+" "+result+" · "+detail))
}
