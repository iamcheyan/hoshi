//go:build unix

package tabs

import (
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// A process group is insufficient: full shell and MCP children each create
// their own group. The PTY session also identifies children after reparenting.
// Remember descendants which create a new session, and retain birth identities
// so a recycled PID is never treated as one of this tab's children.
type tabProcess struct {
	cmd     *exec.Cmd
	mu      sync.Mutex
	owned   map[int]string
	stop    chan struct{}
	stopped chan struct{}
	once    sync.Once
}

type tabProcessInfo struct {
	pid, parent, session int
	birth                string
}

func configureTabProcess(cmd *exec.Cmd) *tabProcess {
	p := &tabProcess{cmd: cmd, owned: make(map[int]string), stop: make(chan struct{}), stopped: make(chan struct{})}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	cmd.Cancel = func() error {
		p.snapshot()
		// Give the application a chance to cancel tools and close MCP connections.
		// Do not close the PTY first: its hangup would bypass graceful shutdown.
		err := cmd.Process.Signal(syscall.SIGINT)
		timer := time.NewTimer(300 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-p.stop:
		case <-timer.C:
		}
		p.kill()
		return err
	}
	return p
}

func (p *tabProcess) start() {
	p.snapshot()
	go func() {
		defer close(p.stopped)
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-ticker.C:
				p.snapshot()
			}
		}
	}()
}

func (p *tabProcess) remember(all []tabProcessInfo) {
	root := p.cmd.Process.Pid
	byPID := make(map[int]tabProcessInfo, len(all))
	for _, proc := range all {
		byPID[proc.pid] = proc
	}
	// A session ID remains valid after its leader exits, but not after that
	// PID has been reused by a different process.
	sameSession := true
	if proc, ok := byPID[root]; ok && p.owned[root] != "" && p.owned[root] != proc.birth {
		sameSession = false
	}
	for changed := true; changed; {
		changed = false
		for _, proc := range all {
			if p.owned[proc.pid] == proc.birth {
				continue
			}
			parent, exists := byPID[proc.parent]
			parentOwned := exists && p.owned[parent.pid] == parent.birth
			if (sameSession && proc.session == root) || parentOwned {
				p.owned[proc.pid] = proc.birth
				changed = true
			}
		}
	}
}

func (p *tabProcess) snapshot() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.remember(tabProcessSnapshot())
}

func (p *tabProcess) kill() {
	p.mu.Lock()
	defer p.mu.Unlock()
	all := tabProcessSnapshot()
	p.remember(all)
	// Signal individual verified identities, never a group which may contain
	// processes outside the tab's ownership. Kill the root last.
	root := p.cmd.Process.Pid
	for _, proc := range all {
		if proc.pid != root && p.owned[proc.pid] == proc.birth {
			killTabProcess(proc)
		}
	}
	for _, proc := range all {
		if proc.pid == root && p.owned[proc.pid] == proc.birth {
			killTabProcess(proc)
		}
	}
}

func (p *tabProcess) finish() {
	p.once.Do(func() { close(p.stop); <-p.stopped; p.kill() })
}
