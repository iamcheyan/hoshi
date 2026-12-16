package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/iamcheyan/hoshi/internal/tabs"
)

const tabHostCommand = "__hoshi_tab_host"
const tabFrontendProtocol = 1

type tabHostEndpoint struct {
	Version int
	Address string
	Token   string
}

func tabWorkspace() (root, dir string, err error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	root, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", "", err
	}
	dir = filepath.Join(tabPrivateBase(), "workspaces", tabKey(root))
	return root, dir, nil
}

func connectTabFrontend(ctx context.Context, endpointPath string, out *os.File) (net.Conn, error) {
	data, err := os.ReadFile(endpointPath)
	if err != nil {
		return nil, err
	}
	var endpoint tabHostEndpoint
	if err := json.Unmarshal(data, &endpoint); err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(endpoint.Address)
	if err != nil || host != "127.0.0.1" || len(endpoint.Token) != 64 || endpoint.Version != tabFrontendProtocol {
		return nil, errors.New("invalid Hoshi workspace endpoint")
	}
	return tabs.Attach(ctx, endpoint.Address, endpoint.Token, out)
}

// Attach before model setup so a working directory with a live owner can be
// opened without repeating the first frontend's startup arguments.
func attachTabHost(in, out *os.File) (bool, error) {
	_, dir, err := tabWorkspace()
	if err != nil {
		return false, nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	conn, err := connectTabFrontend(ctx, filepath.Join(dir, "frontend.json"), out)
	if err != nil {
		return false, nil
	}
	defer conn.Close()
	return true, tabs.RunFrontend(ctx, conn, in, out)
}

func runTabHost(args []string, in, out *os.File) error {
	root, dir, err := tabWorkspace()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := openTabFrontend(startup, root, dir, args, out)
	if err != nil {
		return err
	}
	defer conn.Close()
	return tabs.RunFrontend(ctx, conn, in, out)
}

func openTabFrontend(ctx context.Context, root, dir string, args []string, out *os.File) (net.Conn, error) {
	path := filepath.Join(dir, "frontend.json")
	connect := func() (net.Conn, error) { return connectTabFrontend(ctx, path, out) }
	if conn, err := connect(); err == nil {
		return conn, nil
	}
	// Serialize startup attempts separately from the lifetime lock. The owner
	// acquires its own lock and keeps it through controller and PTY cleanup.
	startup := flock.New(filepath.Join(dir, "startup.lock"))
	defer startup.Close()
	locked, err := startup.TryLockContext(ctx, 40*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, errors.New("timed out starting the Hoshi workspace")
	}
	var done <-chan error
	var output bytes.Buffer
	var started bool
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	for {
		if conn, err := connect(); err == nil {
			return conn, nil
		}
		if !started {
			owner := flock.New(filepath.Join(dir, "owner.lock"))
			available, err := owner.TryLock()
			_ = owner.Close()
			if err != nil {
				return nil, err
			}
			if available {
				exe, err := os.Executable()
				if err != nil {
					return nil, err
				}
				cmd := exec.Command(exe, append([]string{tabHostCommand}, args...)...)
				cmd.Dir = root
				cmd.Stdout, cmd.Stderr = &output, &output
				detachTabHostProcess(cmd)
				if err := cmd.Start(); err != nil {
					return nil, err
				}
				result := make(chan error, 1)
				go func() { result <- cmd.Wait() }()
				done, started = result, true
			}
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("timed out connecting to the Hoshi workspace owner")
		case err := <-done:
			if err != nil {
				return nil, fmt.Errorf("Hoshi workspace startup failed: %s", strings.TrimSpace(output.String()))
			}
			// An owner that lost the startup race exits successfully. Attach
			// to the winner, or start again when the lifetime lock is free.
			done, started = nil, false
		case <-ticker.C:
		}
	}
}

func runDetachedTabHost(a *app, args []string) error {
	root, dir, err := tabWorkspace()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	owner := flock.New(filepath.Join(dir, "owner.lock"))
	defer owner.Close()
	locked, err := owner.TryLock()
	if err != nil || !locked {
		return err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return err
	}
	endpoint := tabHostEndpoint{tabFrontendProtocol, listener.Addr().String(), hex.EncodeToString(secret[:])}
	shared := tabs.NewShared(listener, endpoint.Token)
	defer shared.Close()
	path, err := publishTabEndpoint(dir, endpoint)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serveTabHost(ctx, a, args, root, dir, shared)
}

func publishTabEndpoint(dir string, endpoint tabHostEndpoint) (string, error) {
	file, err := os.CreateTemp(dir, ".frontend-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(endpoint)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "frontend.json")
	return path, os.Rename(file.Name(), path)
}

// An exit from the last live tab leaves the workspace available to other
// attached frontends. A sole frontend retains the regular Hoshi exit behavior.
type sharedTabController struct {
	*tabController
	shared *tabs.Shared
}

func (c sharedTabController) Tick() bool {
	quit := c.tabController.Tick()
	if quit && c.shared.FrontendCount() > 1 {
		c.mu.Lock()
		c.quit = false
		c.mu.Unlock()
		return false
	}
	return quit
}
