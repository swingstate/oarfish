package server

import (
	"context"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
)

// testGrant is a visibly fake grant: 64 lowercase hexadecimal digits.
const testGrant = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// fakeAdmin stands in for the administration mode in the route tests: the mode
// is open (the grant is testGrant) until open is set to false. It records what
// the routes ask of it.
type fakeAdmin struct {
	mu        sync.Mutex
	closed    bool  // the mode is not open
	openErr   error // what Open answers
	openCalls []string
	minutes   []int // the lifetimes of the Open calls
	closes    int
	enrolls   []string
	changes   []string
	changeErr []error // what the Change calls answer, in order; then nil
}

func (f *fakeAdmin) Open(_ context.Context, s *auth.Session, password string, minutes int, _ string) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.minutes = append(f.minutes, minutes)
	f.openCalls = append(f.openCalls, password)
	if f.openErr != nil {
		return time.Time{}, f.openErr
	}
	f.closed = false
	return time.Now().Add(15 * time.Minute), nil
}

func (f *fakeAdmin) Choosable(context.Context) bool { return true }

func (f *fakeAdmin) Close(context.Context, *auth.Session, string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closes++
	was := !f.closed
	f.closed = true
	return was
}

func (f *fakeAdmin) Grant(*auth.Session) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return testGrant, !f.closed
}

func (f *fakeAdmin) Remaining(*auth.Session) (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return 12*time.Minute + 30*time.Second, !f.closed
}

func (f *fakeAdmin) Enroll(_ context.Context, password, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enrolls = append(f.enrolls, password)
	return nil
}

func (f *fakeAdmin) Change(_ context.Context, _ *auth.Session, oldPassword, newPassword, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes = append(f.changes, oldPassword+">"+newPassword)
	if len(f.changeErr) > 0 {
		err := f.changeErr[0]
		f.changeErr = f.changeErr[1:]
		return err
	}
	return nil
}
