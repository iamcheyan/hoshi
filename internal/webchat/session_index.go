package webchat

import (
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
)

const sessionIndexRefreshInterval = 2 * time.Second

// startSessionIndex starts a scan without making the first HTTP request wait.
// Refreshes are coalesced, and only complete successful snapshots are published.
func (s *Server) startSessionIndex() {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	if !s.indexStarted {
		s.indexStarted = true
		s.refreshSessionIndexLocked()
	}
}

func (s *Server) refreshSessionIndexLocked() {
	if s.indexScanning {
		s.indexDirty = true
		return
	}
	s.indexScanning = true
	go func() {
		for {
			hoshi, err := s.allSessions()
			var pi []store.Session
			if s.ListPiSessions != nil {
				pi = s.ListPiSessions()
			}
			// Indexes must never retain transcript data or session managers.
			for i := range hoshi {
				hoshi[i].Turns, hoshi[i].Pi = nil, nil
			}
			for i := range pi {
				pi[i].Turns, pi[i].Pi = nil, nil
			}
			s.indexMu.Lock()
			if s.indexDirty {
				s.indexDirty = false
				s.indexMu.Unlock()
				continue
			}
			if err == nil {
				s.indexHoshi = hoshi
				paths := make(map[string]string, len(hoshi))
				for _, item := range hoshi {
					if item.ID != "" && item.ListPath != "" {
						paths[item.ID] = item.ListPath
					}
				}
				s.indexPaths = paths
			}
			s.indexFailed = err != nil
			s.indexLastScan = time.Now()
			s.indexPi = pi
			s.indexScanning = false
			s.indexMu.Unlock()
			return
		}
	}()
}

func (s *Server) removeFromSessionIndex(id string) {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	filtered := s.indexHoshi[:0]
	delete(s.indexPaths, id)
	for _, session := range s.indexHoshi {
		if session.ID != id {
			filtered = append(filtered, session)
		}
	}
	s.indexHoshi = filtered
	if s.indexStarted {
		s.refreshSessionIndexLocked()
	}
}

func (s *Server) invalidateSessionIndex() {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	if s.indexStarted {
		s.refreshSessionIndexLocked()
	}
}

func (s *Server) sessionPath(id string) string {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	return s.indexPaths[id]
}

func (s *Server) rememberSessionPath(id, path string) {
	if id == "" || path == "" {
		return
	}
	s.indexMu.Lock()
	if s.indexPaths == nil {
		s.indexPaths = make(map[string]string)
	}
	s.indexPaths[id] = path
	s.indexMu.Unlock()
}

func (s *Server) forgetSessionPath(id string) {
	s.indexMu.Lock()
	delete(s.indexPaths, id)
	s.indexMu.Unlock()
}

func (s *Server) sessionIndexSnapshot(refresh string) ([]store.Session, []store.Session, string) {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	// Clients waiting for the current scan use refresh=0. They can still see
	// a completed snapshot if their next poll arrives after the freshness window.
	// An explicit refresh or mutation may enqueue one follow-up scan.
	if refresh == "1" {
		s.refreshSessionIndexLocked()
	} else if refresh != "0" && !s.indexScanning && time.Since(s.indexLastScan) >= sessionIndexRefreshInterval {
		s.refreshSessionIndexLocked()
	}
	status := "ready"
	if s.indexScanning {
		status = "scanning"
	} else if s.indexFailed {
		status = "error"
	}
	return append([]store.Session(nil), s.indexHoshi...), append([]store.Session(nil), s.indexPi...), status
}
