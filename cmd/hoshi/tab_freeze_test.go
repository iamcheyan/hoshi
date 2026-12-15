package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestTabFreezeAcrossProcesses(t *testing.T) {
	t.Setenv("HOSHI_TAB_ENDPOINT", "127.0.0.1:1")
	t.Setenv("HOSHI_TAB_TOKEN", "test")
	t.Setenv("HOSHI_TAB_ID", "test")
	a := &app{}
	if alias := os.Getenv("HOSHI_TEST_CHECKPOINT_CWD"); alias != "" {
		// Another process can share the turn, but not checkpoint it.
		release, err := a.tabTurnLock()
		if err != nil {
			t.Fatal(err)
		}
		release()
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		if unlock, err := tabCheckpointLock(ctx, alias); !errors.Is(err, context.DeadlineExceeded) {
			if unlock != nil {
				unlock()
			}
			t.Fatalf("checkpoint during parent turn: %v", err)
		}
		return
	}

	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(a.cwd(), alias); err != nil {
		alias = a.cwd()
	}
	release, err := a.tabTurnLock()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTabFreezeAcrossProcesses$")
	cmd.Env = append(os.Environ(), "HOSHI_TEST_CHECKPOINT_CWD="+alias)
	out, err := cmd.CombinedOutput()
	release()
	if err != nil {
		t.Fatalf("child: %v: %s", err, out)
	}
	unlock, err := tabCheckpointLock(ctx, alias)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestTabFreezeWaitAndCancel(t *testing.T) {
	t.Setenv("HOSHI_TAB_ENDPOINT", "127.0.0.1:1")
	t.Setenv("HOSHI_TAB_TOKEN", "test")
	t.Setenv("HOSHI_TAB_ID", "test")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	a := &app{}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	unlock, err := tabCheckpointLock(ctx, a.cwd())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	other, err := tabCheckpointLock(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other()
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := tabCheckpointLock(canceled, a.cwd()); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled checkpoint: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		release, err := a.tabTurnLock()
		if err == nil {
			release()
		}
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("turn returned during checkpoint: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
