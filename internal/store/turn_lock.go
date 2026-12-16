package store

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
)

var ErrSessionBusy = errors.New("conversation is busy; wait for the current turn to finish")

// TrySessionWriter reserves an interactive session across idle time and turns.
// Use the target filename even before the first flush: two --session opens
// of a missing file can have different provisional IDs.
func (s Store) TrySessionWriter(session Session) (func(), error) {
	if !s.Enabled || session.ExternalPi {
		return func() {}, nil
	}
	path := session.ListPath
	if session.Pi != nil {
		path = session.Pi.Path()
		if path == "" && !session.Pi.Persisted() {
			return func() {}, nil
		}
	}
	if path != "" {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		return trySessionLock(filepath.Dir(path), filepath.Base(path), "writer", ErrSessionOpen)
	}
	dir := s.Root
	if session.HistoryRoot != "" {
		dir = session.HistoryRoot
	}
	return trySessionLock(dir, session.ID, "writer", ErrSessionOpen)
}

var ErrSessionOpen = errors.New("session already open for writing")

// TrySessionTurn covers generation through persistence, independently of the
// short locks used for individual appends. Never unlink a lock file: another
// process may already have opened the same inode for its next turn.
func (s Store) TrySessionTurn(session Session) (func(), error) {
	dir, id := s.Root, session.ID
	if session.Pi != nil {
		if !session.Pi.Persisted() {
			return func() {}, nil
		}
		// The Web server can discover sessions outside its configured PiDir.
		path := session.Pi.Path()
		if path == "" {
			return nil, errors.New("missing session path")
		}
		dir, id = filepath.Dir(path), session.Pi.Header().ID
	} else if !s.Enabled {
		return func() {}, nil
	} else if session.HistoryRoot != "" {
		dir = session.HistoryRoot
	}
	return trySessionLock(dir, id, "turn", ErrSessionBusy)
}

func trySessionLock(dir, id, kind string, busy error) (func(), error) {
	if dir == "" || id == "" {
		return nil, errors.New("missing session lock identity")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	name := fmt.Sprintf(".hoshi-%s-%x.lock", kind, sha256.Sum256([]byte(id)))
	lock := flock.New(filepath.Join(dir, name), flock.SetPermissions(0600))
	ok, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, busy
	}
	return func() { _ = lock.Unlock() }, nil
}
