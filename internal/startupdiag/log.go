// Package startupdiag records opt-in startup events for a host and its tab children.
package startupdiag

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const runPrefix = "run-"

// Log writes to a separate file per process. A nil Log is disabled. Event and
// field names must be constant strings from code. Never pass application data.
type Log struct {
	mu      sync.Mutex
	file    *os.File
	started time.Time
	failed  bool
}

func New(base string, started time.Time) (*Log, error) {
	if err := os.MkdirAll(base, 0700); err != nil {
		return nil, err
	}
	name := runPrefix + rand.Text()
	dir := filepath.Join(base, name)
	if err := mkdirPrivate(dir); err != nil {
		return nil, err
	}
	log, err := open(base, name, "host", started)
	if err != nil {
		_ = os.Remove(dir)
	}
	return log, err
}

func OpenChild(base, name string, started time.Time) (*Log, error) {
	return open(base, name, "child", started)
}

func open(base, name, role string, started time.Time) (*Log, error) {
	id, ok := strings.CutPrefix(name, runPrefix)
	if !ok || len(id) < 26 || strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7')
	}) {
		return nil, os.ErrInvalid
	}
	dir := filepath.Join(base, name)
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, os.ErrPermission
	}
	file, err := os.CreateTemp(dir, role+"-*.log")
	if err != nil {
		return nil, err
	}
	return &Log{file: file, started: started}, nil
}

func (l *Log) Dir() string {
	if l == nil {
		return ""
	}
	return filepath.Dir(l.file.Name())
}

func (l *Log) RunName() string {
	if l == nil {
		return ""
	}
	return filepath.Base(l.Dir())
}

func (l *Log) Close() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	err := l.file.Close()
	l.failed = l.failed || err != nil
	return !l.failed
}

func (l *Log) Event(event string) { l.record(event, "") }

func (l *Log) Number(event, key string, value int) {
	if l != nil {
		l.record(event, fmt.Sprintf(" %s=%d", key, value))
	}
}

func (l *Log) Result(event string, began time.Time, err error) {
	if l != nil {
		l.record(event, fmt.Sprintf(" result=%s duration_ms=%d", errorKind(err), time.Since(began).Milliseconds()))
	}
}

func (l *Log) ProcessExit(event string, pid int, err error) {
	if l != nil {
		detail := fmt.Sprintf(" pid=%d result=%s", pid, errorKind(err))
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			detail += fmt.Sprintf(" exit_code=%d", exit.ExitCode())
		}
		l.record(event, detail)
	}
}

func (l *Log) record(event, detail string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.failed {
		now := time.Now()
		_, err := fmt.Fprintf(l.file, "%s +%dms %s%s\n", now.UTC().Format(time.RFC3339Nano), now.Sub(l.started).Milliseconds(), event, detail)
		l.failed = err != nil
	}
}

// errorKind deliberately never formats errors, which can contain arguments,
// paths, endpoints, response bodies or other private data.
func errorKind(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), os.IsTimeout(err):
		return "timeout"
	case errors.Is(err, os.ErrNotExist):
		return "not_found"
	case errors.Is(err, os.ErrPermission):
		return "permission_denied"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	}
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return "process_failed"
	}
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
		return "timeout"
	}
	return "error"
}
