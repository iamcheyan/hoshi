// Package tabstate persists UI-independent tab, session and worktree relations.
//
// Open constructs a store for an existing workspace and creates only its private
// .hoshi/tabstate metadata directory. Call Load once when starting a runtime to
// recover initializing/running tabs as interrupted. List reads without recovery,
// so polling it cannot interrupt live work. Store methods reload state under a
// stable cross-process lock, and writes use a synced temporary file and rename.
// Corrupt or unsupported state is returned as an error and is never replaced.
//
// Add persists a pending tab before session/worktree creation. Update attaches
// their paths afterwards. Close only hides a tab, Reopen reveals it, and Select
// persists the active open tab. List(true) includes closed tabs. No operation
// creates or deletes a session, worktree or workspace. MissingWorktrees detects
// externally removed directories without changing the saved relations.
//
// Persist only non-secret metadata. Settings deliberately has no arbitrary map,
// environment, credentials, headers or provider configuration. Callers must also
// avoid putting credentials into names, paths, errors or other string fields.
package tabstate

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gofrs/flock"
	"github.com/iamcheyan/hoshi/internal/fsutil"
)

// Version is the supported on-disk schema version.
const Version = 1

// Status describes runtime activity independently of tab visibility.
type Status string

const (
	StatusInitializing Status = "initializing"
	StatusRunning      Status = "running"
	StatusInterrupted  Status = "interrupted"
	StatusWaiting      Status = "waiting"
	StatusIdle         Status = "idle"
	StatusFailed       Status = "failed"
	StatusCompleted    Status = "completed"
)

// Settings contains non-secret per-tab model and execution preferences.
type Settings struct {
	Model         string `json:"model,omitempty"`
	Provider      string `json:"provider,omitempty"`
	ThinkingLevel string `json:"thinkingLevel,omitempty"`
	Harness       string `json:"harness,omitempty"`
}

// Tab is a durable relation. Empty paths are valid while initialization is pending.
// ID and CreatedAt are immutable after Add. Snapshot is a snapshot identifier or
// path, SourceHead is the source revision, and ParentTab is another tab's ID.
type Tab struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	SessionPath    string    `json:"sessionPath,omitempty"`
	ParentSession  string    `json:"parentSession,omitempty"`
	ParentTab      string    `json:"parentTab,omitempty"`
	DraftSource    string    `json:"draftSource,omitempty"` // Source checkout for a pending tab.
	Worktree       string    `json:"worktree,omitempty"`
	Branch         string    `json:"branch,omitempty"`
	Snapshot       string    `json:"snapshot,omitempty"`
	SnapshotCommit string    `json:"snapshotCommit,omitempty"`
	Leaf           string    `json:"leaf,omitempty"`
	ParentLeaf     string    `json:"parentLeaf,omitempty"`
	Fork           bool      `json:"fork,omitempty"`
	SourceHead     string    `json:"sourceHead,omitempty"`
	Open           bool      `json:"open"`
	Status         Status    `json:"status"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
	LastError      string    `json:"lastError,omitempty"`
	HandoffPath    string    `json:"handoffPath,omitempty"`
	Settings       Settings  `json:"settings,omitempty"`
	// CheckpointTab identifies the live tab whose finishing turn will pin the checkpoint.
	CheckpointTab string `json:"checkpointTab,omitempty"`
}

// State is a detached snapshot. Changes to it do not modify persisted data.
type State struct {
	Version   int    `json:"version"`
	Workspace string `json:"workspace"`
	ActiveTab string `json:"activeTab,omitempty"`
	Tabs      []Tab  `json:"tabs"`
}

var (
	ErrNotFound     = errors.New("tab not found")
	ErrInvalidState = errors.New("invalid tab state")
)

// Store references a workspace's metadata. It is safe for concurrent use by
// goroutines and processes. A fresh lock handle is used for each transaction.
type Store struct {
	workspace, dir string
	mu             sync.Mutex
	window         *State
}

// NewWindow keeps only tab layout in this process. Transcript files remain durable.
func NewWindow(root string) *Store {
	return &Store{workspace: root, window: &State{Version: Version, Workspace: root}}
}

// Open prepares metadata for an existing workspace. It never creates the workspace.
// Use Load explicitly at runtime startup to recover interrupted activity.
func Open(workspace string, metadata ...string) (*Store, error) {
	absolute, err := filepath.Abs(workspace)
	if err != nil {
		return nil, err
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("workspace is not a directory")
	}
	s := &Store{workspace: absolute, dir: filepath.Join(absolute, ".hoshi", "tabstate")}
	if len(metadata) > 0 {
		s.dir = metadata[0]
	}
	if err := fsutil.MkdirPrivate(s.dir); err != nil {
		return nil, err
	}
	if err := os.Chmod(s.dir, 0o700); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) transaction(change func(*State) error, write bool) (State, error) {
	if s.dir == "" && s.window != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		state := *s.window
		state.Tabs = append([]Tab(nil), state.Tabs...)
		if change != nil {
			if err := change(&state); err != nil {
				return State{}, err
			}
		}
		if err := s.validate(state); err != nil {
			return State{}, err
		}
		if write {
			*s.window = state
			s.window.Tabs = append([]Tab(nil), state.Tabs...)
		}
		return state, nil
	}
	path := filepath.Join(s.dir, "state.lock")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return State{}, err
	}
	err = file.Chmod(0o600)
	closeErr := file.Close()
	if err != nil {
		return State{}, err
	}
	if closeErr != nil {
		return State{}, closeErr
	}
	lock := flock.New(path)
	if err := lock.Lock(); err != nil {
		return State{}, err
	}
	defer lock.Close()
	state, err := s.read()
	if err != nil {
		return State{}, err
	}
	if change != nil {
		if err := change(&state); err != nil {
			return State{}, err
		}
	}
	if err := s.validate(state); err != nil {
		return State{}, err
	}
	if write {
		if err := s.save(state); err != nil {
			return State{}, err
		}
	}
	return state, nil
}

func (s *Store) read() (State, error) {
	file, err := os.Open(filepath.Join(s.dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return State{Version: Version, Workspace: s.workspace, Tabs: []Tab{}}, nil
	}
	if err != nil {
		return State{}, err
	}
	defer file.Close()
	var state State
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return State{}, fmt.Errorf("%w: %v", ErrInvalidState, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return State{}, fmt.Errorf("%w: trailing data", ErrInvalidState)
	}
	if err := s.validate(state); err != nil {
		return State{}, err
	}
	return state, nil
}

func (s *Store) validate(state State) error {
	if state.Version != Version || state.Workspace != s.workspace {
		return fmt.Errorf("%w: unsupported version or workspace mismatch", ErrInvalidState)
	}
	seen := make(map[string]bool)
	active := state.ActiveTab == ""
	for _, tab := range state.Tabs {
		if tab.ID == "" || seen[tab.ID] || tab.CreatedAt.IsZero() || tab.UpdatedAt.IsZero() {
			return ErrInvalidState
		}
		switch tab.Status {
		case StatusInitializing, StatusRunning, StatusInterrupted, StatusWaiting, StatusIdle, StatusFailed, StatusCompleted:
		default:
			return ErrInvalidState
		}
		seen[tab.ID] = true
		if tab.ID == state.ActiveTab && tab.Open {
			active = true
		}
	}
	if !active {
		return ErrInvalidState
	}
	return nil
}

func (s *Store) save(state State) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	file, err := fsutil.PrivateTemp(s.dir, ".state-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(0o600); err != nil {
		return err
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(s.dir, "state.json")); err != nil {
		return err
	}
	return syncDirectory(s.dir)
}

// Load recovers stale initializing/running tabs as interrupted and persists the
// result. Call only when starting/restarting the owning runtime, never to poll.
func (s *Store) Load() (State, error) {
	return s.transaction(func(state *State) error {
		for i := range state.Tabs {
			tab := &state.Tabs[i]
			if tab.Status == StatusInitializing || tab.Status == StatusRunning {
				tab.Status = StatusInterrupted
				tab.UpdatedAt = time.Now().UTC()
			}
		}
		return nil
	}, true)
}

// Add assigns a cryptographically random stable ID, timestamps and Open=true,
// then immediately persists the tab. Empty status defaults to initializing.
// The caller's value is updated only after the transaction succeeds.
func (s *Store) Add(tab *Tab) error {
	if tab == nil {
		return errors.New("nil tab")
	}
	candidate := *tab
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	candidate.ID = hex.EncodeToString(id[:])
	candidate.CreatedAt = time.Now().UTC()
	candidate.UpdatedAt = candidate.CreatedAt
	candidate.Open = true
	if candidate.Status == "" {
		candidate.Status = StatusInitializing
	}
	_, err := s.transaction(func(state *State) error {
		state.Tabs = append(state.Tabs, candidate)
		state.ActiveTab = candidate.ID
		return nil
	}, true)
	if err == nil {
		*tab = candidate
	}
	return err
}

// Update runs change under the cross-process lock against the latest saved tab.
// Returning an error rolls back the transaction. ID and CreatedAt are immutable.
// The callback must not call Store methods or retain the supplied pointer.
func (s *Store) Update(id string, change func(*Tab) error) error {
	if change == nil {
		return errors.New("nil change")
	}
	_, err := s.transaction(func(state *State) error {
		for i := range state.Tabs {
			if state.Tabs[i].ID == id {
				tab := &state.Tabs[i]
				original := *tab
				if err := change(tab); err != nil {
					return err
				}
				if tab.ID != original.ID || tab.CreatedAt != original.CreatedAt {
					return errors.New("tab identity is immutable")
				}
				tab.UpdatedAt = time.Now().UTC()
				if !tab.Open && state.ActiveTab == id {
					state.ActiveTab = ""
				}
				return nil
			}
		}
		return ErrNotFound
	}, true)
	return err
}

// Close hides a tab and clears its selection without deleting any resources.
func (s *Store) Close(id string) error {
	return s.Update(id, func(tab *Tab) error { tab.Open = false; return nil })
}

// Reopen reveals an existing tab without changing its activity or selection.
func (s *Store) Reopen(id string) error {
	return s.Update(id, func(tab *Tab) error { tab.Open = true; return nil })
}

// Select persists the active open tab. An empty ID clears the selection.
func (s *Store) Select(id string) error {
	_, err := s.transaction(func(state *State) error {
		if id == "" {
			state.ActiveTab = ""
			return nil
		}
		for _, tab := range state.Tabs {
			if tab.ID == id && tab.Open {
				state.ActiveTab = id
				return nil
			}
		}
		return ErrNotFound
	}, true)
	return err
}

// List returns tabs in creation order, optionally including closed tabs. It
// leaves live runtime statuses untouched and returns independently owned values.
func (s *Store) List(includeClosed bool) ([]Tab, error) {
	state, err := s.transaction(nil, false)
	if err != nil {
		return nil, err
	}
	tabs := make([]Tab, 0, len(state.Tabs))
	for _, tab := range state.Tabs {
		if includeClosed || tab.Open {
			tabs = append(tabs, tab)
		}
	}
	return tabs, nil
}

// MissingWorktrees returns open and closed tabs whose nonempty worktree path
// is missing or no longer a directory. Other filesystem errors are returned.
// Relative paths are resolved against the workspace. Pending empty paths are skipped.
func (s *Store) MissingWorktrees() ([]Tab, error) {
	tabs, err := s.List(true)
	if err != nil {
		return nil, err
	}
	missing := []Tab{}
	for _, tab := range tabs {
		if tab.Worktree == "" {
			continue
		}
		path := tab.Worktree
		if !filepath.IsAbs(path) {
			path = filepath.Join(s.workspace, path)
		}
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, tab)
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			missing = append(missing, tab)
		}
	}
	return missing, nil
}
