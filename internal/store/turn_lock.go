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
	if dir == "" || id == "" {
		return nil, errors.New("missing session lock identity")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	name := fmt.Sprintf(".hoshi-turn-%x.lock", sha256.Sum256([]byte(id)))
	lock := flock.New(filepath.Join(dir, name), flock.SetPermissions(0600))
	ok, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrSessionBusy
	}
	return func() { _ = lock.Unlock() }, nil
}
