package server

import (
	"sync"

	"github.com/swingstate/oarfish/backend/internal/auth"
)

// maxViewsPerSession is how many live views (event streams) one session may
// hold; the device-wide limit is the sampler's (ADR 0012 N7 item 11).
const maxViewsPerSession = 3

// viewCounter counts the open event streams of each session.
type viewCounter struct {
	max int
	mu  sync.Mutex
	n   map[*auth.Session]int
}

func newViewCounter(max int) *viewCounter { return &viewCounter{max: max, n: map[*auth.Session]int{}} }

// acquire takes one view for s. It returns false when s holds the maximum.
func (v *viewCounter) acquire(s *auth.Session) (release func(), ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.n[s] >= v.max {
		return nil, false
	}
	v.n[s]++
	var once sync.Once
	return func() {
		once.Do(func() {
			v.mu.Lock()
			defer v.mu.Unlock()
			if v.n[s]--; v.n[s] <= 0 {
				delete(v.n, s)
			}
		})
	}, true
}
