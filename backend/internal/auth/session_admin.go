package auth

import (
	"sync"
	"time"
)

// The administration mode of a session (ADR 0014 S3, TR1b-1). The broker keeps
// the truth: it holds the grant's hash and its deadline and checks the grant on
// every changing operation. The session keeps the grant itself, in memory
// only: not in the browser, not in a file, not in a log. It is gone with the
// session. The deadline here is the service's estimate, for the page's counter;
// the broker's is the one that counts.

type adminState struct {
	mu      sync.Mutex
	grant   string
	until   time.Time
	watched bool
}

// SetAdmin stores the grant that the broker made, valid until the given time on
// the service's clock.
func (s *Session) SetAdmin(grant string, until time.Time) {
	s.admin.mu.Lock()
	defer s.admin.mu.Unlock()
	s.admin.grant, s.admin.until = grant, until
}

// Admin returns the grant and the time it ends while the mode is open at now.
// An ended grant is forgotten.
func (s *Session) Admin(now time.Time) (grant string, until time.Time, open bool) {
	s.admin.mu.Lock()
	defer s.admin.mu.Unlock()
	if s.admin.grant == "" {
		return "", time.Time{}, false
	}
	if !now.Before(s.admin.until) {
		s.admin.grant, s.admin.until = "", time.Time{}
		return "", time.Time{}, false
	}
	return s.admin.grant, s.admin.until, true
}

// TakeAdmin removes and returns the grant, or "" when the mode is not open.
func (s *Session) TakeAdmin() string {
	s.admin.mu.Lock()
	defer s.admin.mu.Unlock()
	g := s.admin.grant
	s.admin.grant, s.admin.until = "", time.Time{}
	return g
}

// WatchOnce reports true the first time it is called for the session: the
// caller then starts the one goroutine that closes the grant when the session
// ends (Done).
func (s *Session) WatchOnce() bool {
	s.admin.mu.Lock()
	defer s.admin.mu.Unlock()
	first := !s.admin.watched
	s.admin.watched = true
	return first
}
