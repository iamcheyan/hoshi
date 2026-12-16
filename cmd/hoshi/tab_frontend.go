package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/iamcheyan/hoshi/internal/startupdiag"
	"github.com/iamcheyan/hoshi/internal/tabs"
)

const tabHostCommand = "__hoshi_tab_host"
const tabFrontendProtocol = 1

type tabHostEndpoint struct {
	Version int
	Address string
	Token   string
}

func runWindowTabs(a *app, args []string, in, out *os.File, diag *startupdiag.Log) error {
	root, _, err := tabWorkspace()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serveTabHost(ctx, a, args, root, "", nil, diag, in, out)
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
func attachTabHost(in, out *os.File, diag *startupdiag.Log) (bool, error) {
	began := time.Now()
	_, dir, err := tabWorkspace()
	if err != nil {
		diag.Result("frontend.workspace", began, err)
		return false, nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	conn, err := connectTabFrontend(ctx, filepath.Join(dir, "frontend.json"), out)
	diag.Result("frontend.attach_existing", began, err)
	if err != nil {
		return false, nil
	}
	return true, runAttachedFrontend(ctx, conn, in, out, diag)
}

func runTabHost(args []string, in, out *os.File, diag *startupdiag.Log) error {
	began := time.Now()
	root, dir, err := tabWorkspace()
	if err == nil {
		err = os.MkdirAll(dir, 0700)
	}
	diag.Result("frontend.workspace", began, err)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := openTabFrontend(startup, root, dir, args, out, diag)
	if err != nil {
		return err
	}
	return runAttachedFrontend(ctx, conn, in, out, diag)
}

func runAttachedFrontend(ctx context.Context, conn net.Conn, in, out *os.File, diag *startupdiag.Log) error {
	defer conn.Close()
	began := time.Now()
	diag.Event("frontend.run.begin")
	err := tabs.RunFrontend(ctx, conn, in, out)
	if ctx.Err() != nil {
		diag.Event("frontend.run.canceled")
	}
	diag.Result("frontend.run.end", began, err)
	return err
}

func newTabStartupLog(dir string) (*os.File, func(), error) {
	// Root.OpenFile shares deletion on Windows, so cleanup can remove the
	// capture even while the detached owner has its output handles open.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	name := ".startup-" + rand.Text()
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	return file, func() {
		_ = root.Remove(name)
		_ = root.Close()
	}, nil
}

func readTabStartupLog(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 16<<10))
	return strings.TrimSpace(string(b))
}

func openTabFrontend(ctx context.Context, root, dir string, args []string, out *os.File, diag *startupdiag.Log) (_ net.Conn, err error) {
	path := filepath.Join(dir, "frontend.json")
	began := time.Now()
	diag.Event("frontend.connect.begin")
	var attempts int
	var lastErr error
	var lastAttempt time.Time
	connect := func() (net.Conn, error) {
		attempts++
		lastAttempt = time.Now()
		conn, err := connectTabFrontend(ctx, path, out)
		lastErr = err
		return conn, err
	}
	defer func() {
		diag.Number("frontend.connect.attempts", "count", attempts)
		if err != nil && lastErr != nil {
			diag.Result("frontend.connect.last_attempt", lastAttempt, lastErr)
		}
		if err != nil && ctx.Err() != nil {
			diag.Result("frontend.connect.end", began, ctx.Err())
		} else {
			diag.Result("frontend.connect.end", began, err)
		}
	}()
	if conn, err := connect(); err == nil {
		return conn, nil
	}
	// Serialize startup attempts separately from the lifetime lock. The owner
	// acquires its own lock and keeps it through controller and PTY cleanup.
	startup := flock.New(filepath.Join(dir, "startup.lock"))
	lockBegan := time.Now()
	diag.Event("frontend.startup_lock.wait")
	locked, err := startup.TryLockContext(ctx, 40*time.Millisecond)
	lockAcquired := time.Now()
	defer func() {
		if closeErr := startup.Close(); locked {
			diag.Result("frontend.startup_lock.release", lockAcquired, closeErr)
		}
	}()
	diag.Result("frontend.startup_lock", lockBegan, err)
	if err != nil {
		return nil, err
	}
	if !locked {
		diag.Event("frontend.startup_lock.unavailable")
		return nil, errors.New("timed out starting the Hoshi workspace")
	}
	var done <-chan error
	var logPath string
	var cleanupLog func()
	defer func() {
		if cleanupLog != nil {
			cleanupLog()
		}
	}()
	var ownerPID int
	var ownerWait time.Time
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	for {
		if conn, err := connect(); err == nil {
			return conn, nil
		}
		if done == nil {
			if ownerWait.IsZero() {
				ownerWait = time.Now()
				diag.Event("frontend.owner_lock.wait")
			}
			owner := flock.New(filepath.Join(dir, "owner.lock"))
			available, err := owner.TryLock()
			_ = owner.Close()
			if err != nil || available {
				diag.Result("frontend.owner_lock.probe", ownerWait, err)
			}
			if err != nil {
				return nil, err
			}
			if available {
				spawn := time.Now()
				exe, err := os.Executable()
				if err != nil {
					diag.Result("frontend.owner_executable", spawn, err)
					return nil, err
				}
				// A real file is inherited directly, with no Go pipe or copier
				// tied to this frontend's lifetime.
				logFile, cleanup, err := newTabStartupLog(dir)
				if err != nil {
					diag.Result("frontend.owner_capture", spawn, err)
					return nil, err
				}
				logPath, cleanupLog = logFile.Name(), cleanup
				cmd := exec.Command(exe, append([]string{tabHostCommand}, args...)...)
				cmd.Dir = root
				cmd.Env = append(cmd.Environ(), startupLogRunEnv+"="+diag.RunName())
				cmd.Stdout, cmd.Stderr = logFile, logFile
				detachTabHostProcess(cmd)
				err = cmd.Start()
				_ = logFile.Close()
				diag.Result("frontend.owner_spawn", spawn, err)
				if err != nil {
					return nil, err
				}
				ownerPID = cmd.Process.Pid
				diag.Number("frontend.owner_spawned", "pid", ownerPID)
				result := make(chan error, 1)
				go func() { result <- cmd.Wait() }()
				done = result
			}
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("timed out connecting to the Hoshi workspace owner")
		case err := <-done:
			diag.ProcessExit("frontend.owner_early_exit", ownerPID, err)
			if err != nil {
				detail := readTabStartupLog(logPath)
				if detail == "" {
					detail = err.Error()
				}
				return nil, fmt.Errorf("Hoshi workspace startup failed: %s", detail)
			}
			// An owner that lost the startup race exits successfully. Attach
			// to the winner, or start again when the lifetime lock is free.
			cleanupLog()
			cleanupLog = nil
			done = nil
			ownerWait = time.Time{}
		case <-ticker.C:
		}
	}
}

func runDetachedTabHost(a *app, args []string, diag *startupdiag.Log) error {
	began := time.Now()
	root, dir, err := tabWorkspace()
	if err == nil {
		err = os.MkdirAll(dir, 0700)
	}
	diag.Result("owner.workspace", began, err)
	if err != nil {
		return err
	}
	owner := flock.New(filepath.Join(dir, "owner.lock"))
	lockBegan := time.Now()
	locked, err := owner.TryLock()
	defer func() {
		if closeErr := owner.Close(); locked {
			diag.Result("owner.lifetime_lock.release", lockBegan, closeErr)
		}
	}()
	diag.Result("owner.lifetime_lock", lockBegan, err)
	if err != nil {
		return err
	}
	if !locked {
		diag.Event("owner.lifetime_lock.busy")
		return nil
	}
	began = time.Now()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	diag.Result("owner.frontend_listener", began, err)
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
	shared.StartupLog = diag
	defer shared.Close()
	began = time.Now()
	path, err := publishTabEndpoint(dir, endpoint)
	diag.Result("owner.endpoint.publish", began, err)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	began = time.Now()
	err = serveTabHost(ctx, a, args, root, dir, shared, diag)
	diag.Result("owner.serve.end", began, err)
	return err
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
