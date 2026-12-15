package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/iamcheyan/hoshi/internal/store"
)

// tabCheckpointLock belongs in the host's background fork worker. After taking
// it, refresh the parent session and leaf and keep it through workspace.Create.
// External editors don't participate, so Create still needs its second scan.
func tabCheckpointLock(ctx context.Context, cwd string) (func(), error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	return tabWorkspaceLock(ctx, cwd, true)
}

func (a *app) tabTurnLock() (func(), error) {
	if !tabEnabled() {
		return func() {}, nil
	}
	// Bound the wait before busy input starts. Never read the editor's stdin.
	interrupt, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(interrupt, 30*time.Second)
	defer cancel()
	return tabWorkspaceLock(ctx, a.cwd(), false)
}

func tabWorkspaceLock(ctx context.Context, cwd string, exclusive bool) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cwd == "" {
		return nil, errors.New("cannot determine workspace for tab checkpoint")
	}
	state, err := store.StateDirectory()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(state, "tab-locks")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(canonicalProjectPath(cwd)))
	lock := flock.New(filepath.Join(dir, fmt.Sprintf("%x.lock", key)), flock.SetPermissions(0600))
	acquire := lock.TryRLockContext
	if exclusive {
		acquire = lock.TryLockContext
	}
	ok, err := acquire(ctx, 25*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("workspace checkpoint lock unavailable")
	}
	// Never unlink the file. Other processes may already have the inode open.
	return func() { _ = lock.Unlock() }, nil
}
