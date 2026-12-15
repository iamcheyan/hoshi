package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"
	pisession "github.com/iamcheyan/hoshi/internal/session"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/tabs"
	"github.com/iamcheyan/hoshi/internal/tabstate"
	"github.com/iamcheyan/hoshi/internal/workspace"
)

// Child processes report metadata and request actions through a loopback endpoint
// protected by a per-host random bearer token. Explicit fork tasks may be sent
// through this channel alongside session metadata.
type tabEvent struct {
	Task     string            `json:"task,omitempty"`
	Settings tabstate.Settings `json:"settings,omitempty"`
	ID       string            `json:"id"`
	Action   string            `json:"action"`
	Path     string            `json:"path,omitempty"`
	Leaf     string            `json:"leaf,omitempty"`
	Status   string            `json:"status,omitempty"`
}

type tabController struct {
	mu             sync.Mutex
	workers        sync.WaitGroup
	closing        bool
	state          *tabstate.Store
	root           string
	args           []string
	exe            string
	sessions       map[string]*tabs.Session
	tasks          map[string]string
	initializing   map[string]context.CancelFunc
	messages       map[string]string
	active         string
	width, height  int
	quit, showList bool
	ctx            context.Context
	addr, token    string
	events         chan tabEvent
	sourceApp      *app
}

func tabEnabled() bool {
	return os.Getenv("HOSHI_TAB_ENDPOINT") != "" && os.Getenv("HOSHI_TAB_TOKEN") != "" && os.Getenv("HOSHI_TAB_ID") != ""
}
func sendTabEvent(ev tabEvent) error {
	if !tabEnabled() {
		return errors.New("tab host is unavailable")
	}
	ev.ID = os.Getenv("HOSHI_TAB_ID")
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+os.Getenv("HOSHI_TAB_ENDPOINT")+"/event", strings.NewReader(string(b)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("HOSHI_TAB_TOKEN"))
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("tab host rejected request (%s)", res.Status)
	}
	return nil
}
func (a *app) tabAction(action string, source *store.Session) error {
	ev := tabEvent{Action: action}
	if source != nil {
		ev.Path = source.ListPath
		if source.Pi != nil {
			ev.Path = source.Pi.Path()
			ev.Leaf = source.Pi.LeafID()
		}
	}
	return sendTabEvent(ev)
}
func (a *app) tabReport(status string) {
	if !tabEnabled() {
		return
	}
	if status == "idle" && a.session.Pi != nil && !a.session.ExternalPi {
		_ = a.session.Pi.SaveEmpty()
	}
	ev := tabEvent{Action: "status", Status: status, Path: a.session.ListPath, Settings: tabstate.Settings{Model: a.session.Model, Provider: piProviderForSettings(a.cfg), Harness: a.harnessMode()}}
	if a.session.Pi != nil {
		ev.Path = a.session.Pi.Path()
		ev.Leaf = a.session.Pi.LeafID()
	}
	_ = sendTabEvent(ev)
}

func (c *tabController) Views() ([]tabs.View, string) {
	ts, _ := c.state.List(true)
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]tabs.View, 0, len(ts))
	for _, t := range ts {
		out = append(out, tabs.View{ID: t.ID, Name: t.Name, Status: string(t.Status), Open: t.Open, Session: c.sessions[t.ID], Message: c.messages[t.ID]})
	}
	return out, c.active
}
func (c *tabController) Resize(w, h int) {
	c.mu.Lock()
	c.width, c.height = w, h
	sessions := make([]*tabs.Session, 0, len(c.sessions))
	for _, s := range c.sessions {
		sessions = append(sessions, s)
	}
	c.mu.Unlock()
	for _, s := range sessions {
		_ = s.Resize(w, h)
	}
}
func (c *tabController) TakeList() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.showList
	c.showList = false
	return v
}
func (c *tabController) Tick() bool {
	for {
		select {
		case ev := <-c.events:
			c.event(ev)
		default:
			goto done
		}
	}
done:
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, s := range c.sessions {
		select {
		case err, ok := <-s.Done:
			if !ok {
				err = s.ExitError()
			}
			if err != nil || ok {
				if err != nil {
					c.messages[id] = "Tab process exited: " + err.Error()
				}
				_ = c.state.Update(id, func(t *tabstate.Tab) error {
					if err != nil {
						t.Status = tabstate.StatusInterrupted
						t.LastError = "Tab process exited"
					} else {
						t.Status = tabstate.StatusIdle
					}
					return nil
				})
			}
			delete(c.sessions, id)
		default:
		}
	}
	return c.quit
}
func (c *tabController) event(ev tabEvent) {
	if ev.Action == "status" {
		_ = c.state.Update(ev.ID, func(t *tabstate.Tab) error {
			// Older reports may omit Harness; never discard the tab's pinned value.
			harness := t.Settings.Harness
			if store.ValidHarness(ev.Settings.Harness) {
				harness = ev.Settings.Harness
			}
			if ev.Settings.Model != "" {
				t.Settings = ev.Settings
			}
			t.Settings.Harness = harness
			switch ev.Status {
			case "idle":
				t.Status = tabstate.StatusIdle
			case "running":
				t.Status = tabstate.StatusRunning
			case "waiting":
				t.Status = tabstate.StatusWaiting
			case "failed":
				t.Status = tabstate.StatusFailed
			}
			if ev.Path != "" {
				t.SessionPath = ev.Path
				t.Leaf = ev.Leaf
			}
			return nil
		})
		return
	}
	switch ev.Action {
	case "fork":
		c.create(ev.ID, ev.Path, ev.Leaf, true, ev.Task)
	case "new", "close", "diff", "list":
		c.action(ev.Action, ev.ID, ev.Path, ev.Leaf)
	default:
	}
}
func (c *tabController) Action(action, id string) { c.action(action, id, "", "") }
func (c *tabController) action(action, id, path, leaf string) {
	switch action {
	case "select":
		if err := c.state.Reopen(id); err != nil {
			c.setMessage(id, err.Error())
			return
		}
		if err := c.state.Select(id); err != nil {
			c.setMessage(id, err.Error())
			return
		}
		c.mu.Lock()
		c.active = id
		running := c.sessions[id] != nil || c.initializing[id] != nil
		c.mu.Unlock()
		if !running {
			if err := c.launch(id); err != nil {
				c.setMessage(id, err.Error())
				return
			}
			_ = c.state.Update(id, func(t *tabstate.Tab) error { t.Status = tabstate.StatusIdle; t.LastError = ""; return nil })
		}
	case "new", "fork":
		c.create(id, path, leaf, action == "fork", "")
	case "list":
		c.mu.Lock()
		c.showList = true
		c.mu.Unlock()
	case "dismiss":
		c.mu.Lock()
		delete(c.messages, id)
		c.mu.Unlock()
	case "close":
		_ = c.state.Close(id)
		ts, _ := c.state.List(false)
		c.mu.Lock()
		if c.active == id {
			c.active = ""
			if len(ts) > 0 {
				c.active = ts[0].ID
				_ = c.state.Select(c.active)
			}
		}
		c.mu.Unlock()
	case "stop":
		c.mu.Lock()
		s := c.sessions[id]
		if s == nil && c.initializing[id] != nil {
			c.initializing[id]()
		}
		c.mu.Unlock()
		if s != nil {
			c.startWorker(func() { _ = s.Close() })
		}
	case "retry":
		c.retry(id)
	case "diff":
		c.startWorker(func() { c.diff(id) })
	case "quit":
		c.mu.Lock()
		c.quit = true
		c.mu.Unlock()
	}
}
func (c *tabController) lookup(id string) (tabstate.Tab, error) {
	ts, err := c.state.List(true)
	if err != nil {
		return tabstate.Tab{}, err
	}
	for _, t := range ts {
		if t.ID == id {
			return t, nil
		}
	}
	return tabstate.Tab{}, tabstate.ErrNotFound
}
func (c *tabController) startWorker(fn func()) bool {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return false
	}
	c.workers.Add(1)
	c.mu.Unlock()
	go func() { defer c.workers.Done(); fn() }()
	return true
}

func (c *tabController) setMessage(id, message string) {
	c.mu.Lock()
	c.messages[id] = message
	c.mu.Unlock()
}

func (c *tabController) fail(id string, err error) {
	_ = c.state.Update(id, func(t *tabstate.Tab) error { t.Status = tabstate.StatusFailed; t.LastError = err.Error(); return nil })
	c.setMessage(id, err.Error())
}

func (c *tabController) initialize(id string, run func(context.Context) error) {
	c.mu.Lock()
	if c.closing || c.initializing[id] != nil || c.sessions[id] != nil {
		c.mu.Unlock()
		return
	}
	if err := c.state.Update(id, func(t *tabstate.Tab) error {
		t.Status, t.LastError = tabstate.StatusInitializing, ""
		return nil
	}); err != nil {
		c.messages[id] = err.Error()
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.initializing[id] = cancel
	c.workers.Add(1)
	c.mu.Unlock()
	go func() {
		defer c.workers.Done()
		defer cancel()
		err := run(ctx)
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.initializing, id)
		if err == nil {
			delete(c.messages, id)
			return
		}
		status := tabstate.StatusFailed
		if ctx.Err() != nil {
			status = tabstate.StatusInterrupted
		}
		_ = c.state.Update(id, func(t *tabstate.Tab) error {
			t.Status, t.LastError = status, err.Error()
			return nil
		})
		c.messages[id] = err.Error()
	}()
}

// takeTask consumes a one-shot task with c.mu held.
func (c *tabController) takeTask(id string) string {
	task := c.tasks[id]
	delete(c.tasks, id)
	return task
}

func (c *tabController) create(id, path, leaf string, fork bool, task string) {
	var parent tabstate.Tab
	var err error
	if id == "" {
		parent = tabstate.Tab{Name: "Main", Worktree: c.root, Settings: tabstate.Settings{Provider: piProviderForSettings(c.sourceApp.cfg), Model: c.sourceApp.session.Model, Harness: c.sourceApp.harnessMode()}}
	} else {
		parent, err = c.lookup(id)
		if err != nil {
			return
		}
	}
	// Legacy metadata may use an explicit host CLI authorization, but must
	// never inherit another tab's shared runtime preferences.
	if !store.ValidHarness(parent.Settings.Harness) {
		parent.Settings.Harness = tabStartupHarness(c.args)
	}
	historical := path != "" && (path != parent.SessionPath || leaf != parent.Leaf)
	if path == "" {
		path = parent.SessionPath
		leaf = parent.Leaf
	}
	pending := tabstate.Tab{Name: "New", ParentTab: id, ParentSession: path, ParentLeaf: leaf, Worktree: "", Settings: parent.Settings, Fork: fork, Status: tabstate.StatusInitializing}
	if fork {
		pending.Name = "Fork"
	}
	if err = c.state.Add(&pending); err != nil {
		return
	}
	c.mu.Lock()
	c.active = pending.ID
	if task != "" {
		if c.tasks == nil {
			c.tasks = make(map[string]string)
		}
		c.tasks[pending.ID] = task
	}
	c.mu.Unlock()
	c.initialize(pending.ID, func(ctx context.Context) error {
		unlock, e := tabCheckpointLock(ctx, parent.Worktree)
		if e != nil {
			return e
		}
		unlock = sync.OnceFunc(unlock)
		defer unlock()
		// An active turn reports its final leaf before releasing the lock.
		// Historical selections keep the explicitly selected checkpoint.
		if !historical && id != "" {
			current, lookupErr := c.lookup(id)
			if lookupErr != nil {
				return lookupErr
			}
			if current.SessionPath != "" {
				path, leaf = current.SessionPath, current.Leaf
			}
		}
		var frozenSource *store.Session
		if fork && path != "" {
			current, openErr := store.OpenPiPath(path)
			if openErr != nil {
				return openErr
			}
			if current.Pi == nil {
				return errors.New("parent session has no persistent Pi history")
			}
			if leaf == "" && historical {
				current.Pi.ResetLeaf()
			} else if leaf == "" {
				// A fresh tab can be forked before its first status report.
				leaf = current.Pi.LeafID()
			} else if branchErr := current.Pi.Branch(leaf); branchErr != nil {
				return branchErr
			}
			if e = c.state.Update(pending.ID, func(t *tabstate.Tab) error { t.ParentSession = path; t.ParentLeaf = leaf; return nil }); e != nil {
				return e
			}
			frozenSource = &current
		}
		wm, e := workspace.New(parent.Worktree)
		if e != nil {
			return e
		}
		snap, e := wm.Create(ctx)
		if e != nil {
			return e
		}
		unlock()
		e = c.state.Update(pending.ID, func(t *tabstate.Tab) error {
			t.Worktree = snap.Path
			t.Branch = snap.Branch
			t.Snapshot = snap.ID
			t.SnapshotCommit = snap.SnapshotCommit
			t.SourceHead = snap.SourceHead
			return nil
		})
		if e != nil {
			if cleanupErr := wm.Remove(context.Background(), snap, false); cleanupErr != nil {
				e = fmt.Errorf("%w; worktree cleanup failed at %s: %v", e, snap.Path, cleanupErr)
			}
			return e
		}
		return c.prepare(ctx, pending.ID, frozenSource)
	})
}
func (c *tabController) prepare(ctx context.Context, id string, frozenSource *store.Session) error {
	tab, err := c.lookup(id)
	if err != nil {
		return err
	}
	var source store.Session
	if frozenSource != nil {
		source = *frozenSource
	} else if tab.Fork && tab.ParentSession != "" {
		source, err = store.OpenPiPath(tab.ParentSession)
		if err == nil && source.Pi != nil && source.Pi.LeafID() != tab.ParentLeaf {
			if tab.ParentLeaf == "" {
				source.Pi.ResetLeaf()
			} else {
				err = source.Pi.Branch(tab.ParentLeaf)
			}
		}
	}
	if err != nil {
		return err
	}
	if source.Model == "" {
		source.Model = tab.Settings.Model
	}
	a, err := tabApp(c.sourceApp, tab, source)
	if err != nil {
		return err
	}
	dir := c.sessionDir(tab.Worktree)
	path, err := a.prepareTabSession(ctx, source, tab.Worktree, tab.SnapshotCommit, dir, tab.Fork)
	if err != nil {
		return err
	}
	err = c.state.Update(id, func(t *tabstate.Tab) error {
		t.SessionPath = path
		return nil
	})
	if err != nil {
		return err
	}
	return c.launchWithContext(ctx, id)
}
func (c *tabController) sessionDir(worktree string) string {
	for i := 0; i < len(c.args); i++ {
		arg := c.args[i]
		if strings.HasPrefix(arg, "--session-dir=") || strings.HasPrefix(arg, "-session-dir=") {
			return strings.SplitN(arg, "=", 2)[1]
		}
		if (arg == "--session-dir" || arg == "-session-dir") && i+1 < len(c.args) {
			return c.args[i+1]
		}
	}
	return hoshiSessionDirForTab(worktree)
}
func hoshiSessionDirForTab(dir string) string { return pisession.DefaultDir(dir, "") }
func tabKey(s string) string                  { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func tabPrivateBase() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "hoshi", "tabs")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "state", "hoshi", "tabs")
}
// tabStartupHarness reads only explicit CLI authorization. In particular, it
// does not reload mutable runtime preferences when restoring legacy tabs.
func tabStartupHarness(args []string) string {
	harness := store.HarnessReadOnly
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			break
		}
		flag, value, assigned := strings.Cut(args[i], "=")
		switch strings.TrimLeft(flag, "-") {
		case "config", "provider", "endpoint", "region", "profile", "model", "thinking", "style", "theme",
			"harness", "response-timeout", "lang", "prompt", "p", "stdin", "max-input-tokens",
			"max-output-tokens", "session", "fork", "session-id", "session-dir", "name", "n", "export", "system-prompt", "append-system-prompt":
			if !assigned && i+1 < len(args) {
				i++
				value = args[i]
			}
		default:
			continue
		}
		if (flag == "--harness" || flag == "-harness") && store.ValidHarness(value) {
			harness = value
		}
	}
	return harness
}

func (c *tabController) launch(id string) error { return c.launchWithContext(c.ctx, id) }

func (c *tabController) launchWithContext(ctx context.Context, id string) error {
	t, err := c.lookup(id)
	if err != nil {
		return err
	}
	if t.Worktree == "" || t.SessionPath == "" {
		return errors.New("tab workspace or session is missing")
	}
	if _, err = os.Stat(t.Worktree); err != nil {
		return err
	}
	if _, err = os.Stat(t.SessionPath); err != nil {
		return err
	}
	if t.Snapshot != "" {
		wm, e := workspace.New(c.root)
		if e != nil {
			return e
		}
		if e = wm.Verify(ctx, tabSnapshot(t)); e != nil {
			return e
		}
	}
	source, err := store.OpenPiPath(t.SessionPath)
	if err != nil {
		return err
	}
	if source.Pi == nil || canonicalProjectPath(source.Pi.CWD()) != canonicalProjectPath(t.Worktree) {
		return errors.New("tab session workspace does not match its worktree")
	}
	if t.Leaf != "" {
		if err = source.Pi.Branch(t.Leaf); err != nil {
			return fmt.Errorf("tab session checkpoint is missing: %w", err)
		}
	}
	args := append([]string(nil), c.args...)
	harness := t.Settings.Harness
	if !store.ValidHarness(harness) {
		harness = tabStartupHarness(c.args)
	}
	// CLI options override shared runtime preferences, including changes made
	// by other tabs after this tab was created.
	args = append(args, "--session", t.SessionPath, "--harness", harness)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	w, h := c.width, c.height
	if w < 1 {
		w = 80
	}
	if h < 1 {
		h = 23
	}
	task := c.takeTask(id)
	child, err := tabs.Start(c.ctx, c.exe, args, t.Worktree, []string{
		"HOSHI_TAB_CHILD=1", "HOSHI_TAB_ENDPOINT=" + c.addr, "HOSHI_TAB_TOKEN=" + c.token,
		"HOSHI_TAB_ID=" + id, "HOSHI_TAB_LEAF=" + t.Leaf, "HOSHI_TAB_TASK=" + task,
	}, w, h)
	if err != nil {
		if task != "" {
			c.tasks[id] = task
		}
		return err
	}
	c.sessions[id] = child
	return nil
}
func (c *tabController) retry(id string) {
	c.initialize(id, func(ctx context.Context) error {
		t, err := c.lookup(id)
		if err != nil {
			return err
		}
		if t.Worktree == "" {
			return errors.New("workspace initialization failed; create another tab")
		}
		if t.SessionPath == "" {
			return c.prepare(ctx, id, nil)
		}
		return c.launchWithContext(ctx, id)
	})
}
func tabSnapshot(t tabstate.Tab) workspace.Snapshot {
	return workspace.Snapshot{ID: t.Snapshot, SourceHead: t.SourceHead, SnapshotCommit: t.SnapshotCommit, Branch: t.Branch, Path: t.Worktree}
}
func (c *tabController) diff(id string) {
	t, err := c.lookup(id)
	if err != nil {
		return
	}
	if t.Snapshot != "" {
		var wm *workspace.Manager
		wm, err = workspace.New(c.root)
		if err == nil {
			var b []byte
			b, err = wm.Diff(c.ctx, tabSnapshot(t))
			if err == nil {
				c.mu.Lock()
				c.messages[id] = string(b)
				if len(b) == 0 {
					c.messages[id] = "No changes since fork"
				}
				c.mu.Unlock()
				return
			}
		}
	}
	c.mu.Lock()
	if err != nil {
		c.messages[id] = err.Error()
	} else {
		c.messages[id] = "No fork baseline"
	}
	c.mu.Unlock()
}

func runTabHost(a *app, args []string, in, out *os.File) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(tabPrivateBase(), "workspaces", tabKey(root))
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(dir, "owner.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("another Hoshi tab host owns this workspace")
	}
	defer lock.Close()
	state, err := tabstate.Open(root, dir)
	if err != nil {
		return err
	}
	saved, err := state.Load()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	tokenBytes := make([]byte, 32)
	if _, err = rand.Read(tokenBytes); err != nil {
		listener.Close()
		return err
	}
	token := hex.EncodeToString(tokenBytes)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &tabController{state: state, root: root, args: args, exe: exe, sessions: map[string]*tabs.Session{}, initializing: map[string]context.CancelFunc{}, messages: map[string]string{}, active: saved.ActiveTab, width: 80, height: 23, ctx: ctx, addr: listener.Addr().String(), token: token, events: make(chan tabEvent, 128), sourceApp: a}
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/event" || r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var ev tabEvent
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&ev) != nil || ev.ID == "" {
			http.Error(w, "invalid", http.StatusBadRequest)
			return
		}
		if _, e := c.lookup(ev.ID); e != nil {
			http.Error(w, "invalid", http.StatusBadRequest)
			return
		}
		if ev.Action == "status" {
			c.event(ev)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		select {
		case c.events <- ev:
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
		}
	})}
	go server.Serve(listener)
	defer server.Close()
	if len(saved.Tabs) == 0 {
		t := tabstate.Tab{Name: "Main", Worktree: root, Settings: tabstate.Settings{Model: a.session.Model, Harness: a.harnessMode()}, Status: tabstate.StatusInitializing}
		if err = state.Add(&t); err != nil {
			return err
		}
		c.active = t.ID
		a.session = store.Session{Model: t.Settings.Model}
		path, e := a.prepareTabSession(ctx, a.session, root, "", c.sessionDir(root), false)
		if e != nil {
			return e
		}
		if e = state.Update(t.ID, func(x *tabstate.Tab) error { x.SessionPath = path; x.Status = tabstate.StatusIdle; return nil }); e != nil {
			return e
		}
		t.SessionPath = path
		saved.Tabs = append(saved.Tabs, t)
	}
	for _, t := range saved.Tabs {
		if t.Open && t.Worktree != "" && t.SessionPath != "" {
			if err = c.launch(t.ID); err != nil {
				c.fail(t.ID, err)
			}
			if c.active == "" {
				c.active = t.ID
				_ = state.Select(t.ID)
			}
		}
	}
	if c.active == "" {
		ts, _ := state.List(true)
		if len(ts) > 0 {
			_ = state.Reopen(ts[0].ID)
			_ = state.Select(ts[0].ID)
			c.active = ts[0].ID
			if err = c.launch(ts[0].ID); err != nil {
				c.fail(ts[0].ID, err)
			}
		}
	}
	defer func() {
		c.mu.Lock()
		c.closing = true
		c.mu.Unlock()
		cancel()
		c.workers.Wait()
		c.mu.Lock()
		ss := make([]*tabs.Session, 0, len(c.sessions))
		for _, s := range c.sessions {
			ss = append(ss, s)
		}
		c.mu.Unlock()
		for _, s := range ss {
			_ = s.Close()
		}
	}()
	return tabs.Run(ctx, in, out, c)
}
