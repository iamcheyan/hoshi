package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/iamcheyan/hoshi/internal/fsutil"
	pisession "github.com/iamcheyan/hoshi/internal/session"
)

// resumeCache is disposable, private display/search metadata, never the source
// of a session used for conversation or writes.
type resumeCache struct {
	Version  int
	Size     int64
	Modified int64
	View     resumeCacheView
}
type resumeCacheView struct {
	ID, Name, Model, Cwd, Updated string
	ExternalPi                    bool
	LastUser                      string
	Turns                         []resumeCacheTurn
}
type resumeCacheTurn struct{ User, Assistant string }

var resumeCacheMu sync.Mutex

func resumeCachePath(path string) string {
	root, err := os.UserCacheDir()
	if err != nil || root == "" {
		return ""
	}
	dir := filepath.Join(root, "hoshi", "resume-v1")
	// Refuse shared or symlinked cache directories.
	for _, p := range []string{filepath.Join(root, "hoshi"), dir} {
		if err := fsutil.MkdirPrivate(p); err != nil {
			return ""
		}
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() || !fsutil.IsPrivate(p, info) {
			return ""
		}
	}
	sum := sha256.Sum256([]byte(path))
	return filepath.Join(dir, hex.EncodeToString(sum[:])+".json")
}

// ResumeProjection returns disposable list/search data without opening a writable session.
func ResumeProjection(path string) (Session, bool) { return resumeProjection(path) }
func resumeProjection(path string) (Session, bool) {
	resumeCacheMu.Lock()
	defer resumeCacheMu.Unlock()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return Session{}, false
	}
	cache := resumeCachePath(path)
	if cache != "" {
		// Reject symlinks and excessively large/untrusted cache files.
		if st, err := os.Lstat(cache); err == nil && st.Mode().IsRegular() && fsutil.IsPrivate(cache, st) && st.Size() <= 64<<20 {
			if data, err := os.ReadFile(cache); err == nil {
				var c resumeCache
				if json.Unmarshal(data, &c) == nil && c.Version == 2 && c.Size == info.Size() && c.Modified == info.ModTime().UnixNano() {
					return c.View.session(path), true
				}
			}
		}
	}
	manager, err := pisession.OpenReadOnly(path)
	if err != nil {
		return Session{}, false
	}
	view := PiSessionView(manager)
	view.ExternalPi = !IsHoshiPiSession(manager)
	projection := resumeCacheView{ID: view.ID, Name: view.Name, Model: view.Model, Cwd: view.Cwd, Updated: view.Updated, ExternalPi: view.ExternalPi}
	for _, turn := range view.Turns {
		projection.Turns = append(projection.Turns, resumeCacheTurn{turn.User, turn.Assistant})
		projection.LastUser = turn.User
	}
	// Do not cache a projection if the source changed during parsing.
	after, err := os.Lstat(path)
	if err == nil && os.SameFile(info, after) && info.Size() == after.Size() && info.ModTime().Equal(after.ModTime()) && cache != "" {
		c := resumeCache{Version: 2, Size: info.Size(), Modified: info.ModTime().UnixNano(), View: projection}
		if data, err := json.Marshal(c); err == nil {
			if f, err := fsutil.PrivateTemp(filepath.Dir(cache), ".resume-"); err == nil {
				name := f.Name()
				if _, err = f.Write(data); err == nil {
					err = f.Close()
					if err == nil {
						_ = fsutil.Replace(name, cache)
					}
				} else {
					_ = f.Close()
				}
				_ = os.Remove(name)
			}
		}
	}
	return projection.session(path), true
}
func (v resumeCacheView) session(path string) Session {
	s := Session{ID: v.ID, Name: v.Name, Model: v.Model, Cwd: v.Cwd, Updated: v.Updated, ExternalPi: v.ExternalPi, ListPath: path}
	for _, turn := range v.Turns {
		s.Turns = append(s.Turns, Turn{User: turn.User, Assistant: turn.Assistant})
	}
	return s
}

// ResumeSummary returns a lightweight picker row; full text is loaded on search.
func ResumeSummary(path string) (Session, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return Session{}, false
	}
	cache := resumeCachePath(path)
	if cache != "" {
		if st, err := os.Lstat(cache); err == nil && st.Mode().IsRegular() && fsutil.IsPrivate(cache, st) && st.Size() <= 64<<20 {
			if data, err := os.ReadFile(cache); err == nil {
				var c struct {
					Version        int
					Size, Modified int64
					View           struct {
						ID, Name, Model, Cwd, Updated string
						ExternalPi                    bool
						LastUser                      string
					}
				}
				if json.Unmarshal(data, &c) == nil && c.Version == 2 && c.Size == info.Size() && c.Modified == info.ModTime().UnixNano() {
					s := Session{ID: c.View.ID, Name: c.View.Name, Model: c.View.Model, Cwd: c.View.Cwd, Updated: c.View.Updated, ExternalPi: c.View.ExternalPi, ListPath: path}
					if c.View.LastUser != "" {
						s.Turns = []Turn{{User: c.View.LastUser}}
					}
					return s, true
				}
			}
		}
	}
	s, ok := resumeProjection(path)
	if !ok {
		return Session{}, false
	}
	if len(s.Turns) > 0 {
		s.Turns = s.Turns[len(s.Turns)-1:]
	}
	return s, true
}

func ResumeSearchText(path string) string {
	s, ok := resumeProjection(path)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, t := range s.Turns {
		b.WriteByte(' ')
		b.WriteString(t.User)
		b.WriteByte(' ')
		b.WriteString(t.Assistant)
	}
	return b.String()
}
