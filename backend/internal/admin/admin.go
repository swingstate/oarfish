// Package admin is the service side of the administration mode (ADR 0014 S3,
// TR1b-1). The person enters the password once; the broker checks it against a
// root-owned verifier and returns a grant that lives 15 minutes, or as long as
// the person chose (ADR 0014 A15), and is not extended by use. The service keeps the grant in the memory of that session
// only (auth.Session), sends it with every changing operation, and closes it at
// the broker when the session ends.
//
// What the root side protects, and what not, is said in ADR 0014 S3: it does
// not protect against a service that has captured the password. This package
// never logs or audits a password or a grant.
package admin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
)

// Broker is what the mode needs of the broker client.
type Broker interface {
	Available() bool
	Admin(ctx context.Context, r brokerclient.AdminRequest) brokerclient.AdminAnswer
	Status(ctx context.Context, cid string) (brokerclient.Status, brokerclient.Code)
}

// Account checks a password against the service's own account. It is used once
// per device, when the broker has no verifier yet (admin.enroll): the broker
// trusts the service of that moment (ADR 0014 S3, stated).
type Account interface {
	ConfirmPassword(ctx context.Context, s *auth.Session, password string) error
	// Matches checks the password without counting it, after the broker has
	// refused it.
	Matches(ctx context.Context, password string) (bool, error)
}

// Config is what New needs. Audit and NewID may be nil in tests.
type Config struct {
	Broker  Broker
	Account Account
	Clock   clock.Clock
	// NewID returns a 16-digit hexadecimal correlation ID for an operation that
	// no request started (the close at the end of a session).
	NewID func() string
	Audit func(audit.Event)
}

// Mode is the administration mode of all sessions.
type Mode struct {
	cfg Config
}

// New returns the mode. A nil Broker means the broker is not part of this
// build: every call answers unavailable.
func New(cfg Config) *Mode {
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	if cfg.Audit == nil {
		cfg.Audit = func(audit.Event) {}
	}
	return &Mode{cfg: cfg}
}

// Error is a refusal of the broker or the service's own unavailable. Code is a
// closed word: wrong_password, rate_limited, open_rate_limited,
// too_many_grants, unavailable, bad_request, internal or verifier_mismatch (the password is the account's and
// the broker refuses it).
type Error struct {
	Code        string
	RetryAfterS int
}

func (e *Error) Error() string { return "administration mode: " + e.Code }

// Is lets errors.Is match on the code alone.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

var (
	ErrUnavailable      = &Error{Code: "unavailable"}
	ErrVerifierMismatch = &Error{Code: "verifier_mismatch"}
	ErrNotOpen          = errors.New("administration mode is not open")
)

// available is the check before every call: a stat of the broker's socket.
func (m *Mode) available() bool { return m.cfg.Broker != nil && m.cfg.Broker.Available() }

func (m *Mode) call(ctx context.Context, r brokerclient.AdminRequest) brokerclient.AdminAnswer {
	return m.cfg.Broker.Admin(ctx, r)
}

func (m *Mode) cid(fallback string) string {
	if fallback != "" {
		return fallback
	}
	if m.cfg.NewID != nil {
		return m.cfg.NewID()
	}
	return "0000000000000000"
}

func (m *Mode) record(user string, action audit.Action, result audit.Result, cid string) {
	m.cfg.Audit(audit.Event{User: user, Action: action, Target: audit.TargetAdmin, Result: result, CorrelationID: m.cid(cid)})
}

// failure turns an answer of the broker into the error and the audit result.
func failure(a brokerclient.AdminAnswer) (*Error, audit.Result) {
	switch a.Code {
	case brokerclient.CodeWrongPassword:
		return &Error{Code: "wrong_password"}, audit.WrongPassword
	case brokerclient.CodeRateLimited:
		return &Error{Code: "rate_limited", RetryAfterS: a.RetryAfterS}, audit.RateLimited
	case brokerclient.CodeOpenRateLimited:
		return &Error{Code: "open_rate_limited"}, audit.OpenRateLimited
	case brokerclient.CodeTooManyGrants:
		return &Error{Code: "too_many_grants"}, audit.TooManyGrants
	case brokerclient.CodeUnavailable:
		return ErrUnavailable, audit.Unavailable
	case brokerclient.CodeBadRequest:
		return &Error{Code: "bad_request"}, audit.Failed
	}
	return &Error{Code: "internal"}, audit.Failed
}

// Open opens the mode for the session with the password it just entered. When
// the broker has no verifier yet, the service checks the password against its
// own account (an error of the auth package is returned as it is) and enrols
// it, then opens. An open mode is replaced: the old grant is closed. minutes is
// the lifetime the person chose; a broker that does not take it opens for its
// own 15 minutes.
func (m *Mode) Open(ctx context.Context, s *auth.Session, password string, minutes int, cid string) (until time.Time, err error) {
	if !m.available() {
		m.record(s.Username, audit.AdminFailed, audit.Unavailable, cid)
		return time.Time{}, ErrUnavailable
	}
	req := brokerclient.AdminRequest{Op: brokerclient.AdminOpen, Password: password, CorrelationID: m.cid(cid)}
	if minutes != auth.DefaultAdminMinutes && m.Choosable(ctx) {
		req.Minutes = minutes
	}
	a := m.call(ctx, req)
	if a.Code == brokerclient.CodeNotEnrolled {
		if err := m.cfg.Account.ConfirmPassword(ctx, s, password); err != nil {
			return time.Time{}, err // the limiter and the wrong-password audit are the account's
		}
		en := m.call(ctx, brokerclient.AdminRequest{Op: brokerclient.AdminEnroll, Password: password, CorrelationID: m.cid(cid)})
		if en.Code != brokerclient.CodeSuccess && en.Code != brokerclient.CodeAlreadyEnrolled {
			e, res := failure(en)
			m.record(s.Username, audit.AdminFailed, res, cid)
			return time.Time{}, e
		}
		a = m.call(ctx, req)
	}
	if a.Code != brokerclient.CodeSuccess {
		e, res := failure(a)
		if a.Code == brokerclient.CodeWrongPassword {
			if ok, err := m.cfg.Account.Matches(ctx, password); err == nil && ok {
				e, res = ErrVerifierMismatch, audit.Failed
			}
		}
		m.record(s.Username, audit.AdminFailed, res, cid)
		return time.Time{}, e
	}
	if old, _, open := s.Admin(m.cfg.Clock.Now()); open && old != "" {
		m.closeGrant(ctx, old, cid)
	}
	until = m.cfg.Clock.Now().Add(time.Duration(a.ExpiresInS) * time.Second)
	s.SetAdmin(a.Grant, until)
	if s.WatchOnce() {
		go m.watch(s)
	}
	m.record(s.Username, audit.AdminOpened, audit.Success, cid)
	return until, nil
}

// Choosable says whether the running broker lets the person choose how long the
// mode lasts. An older component set does not.
func (m *Mode) Choosable(ctx context.Context) bool {
	if !m.available() {
		return false
	}
	st, code := m.cfg.Broker.Status(ctx, m.cid(""))
	return code == brokerclient.CodeSuccess && st.AdminMinutes
}

// watch closes the grant at the broker when the session ends: sign-out, idle or
// absolute expiry, eviction, or the end of the other sessions by a password
// change. Even if it did not, the grant is gone with the session memory and ends
// by itself at its deadline.
func (m *Mode) watch(s *auth.Session) {
	<-s.Done()
	if g := s.TakeAdmin(); g != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.closeGrant(ctx, g, "")
		m.record(s.Username, audit.AdminClosed, audit.Success, "")
	}
}

// closeGrant asks the broker to forget a grant. A failure is not an error: the
// grant ends at its deadline anyway.
func (m *Mode) closeGrant(ctx context.Context, grant, cid string) {
	if !m.available() {
		return
	}
	m.call(ctx, brokerclient.AdminRequest{Op: brokerclient.AdminClose, Grant: grant, CorrelationID: m.cid(cid)})
}

// Close ends the mode of the session at the person's request. It reports
// whether it was open.
func (m *Mode) Close(ctx context.Context, s *auth.Session, cid string) bool {
	g := s.TakeAdmin()
	if g == "" {
		return false
	}
	m.closeGrant(ctx, g, cid)
	m.record(s.Username, audit.AdminClosed, audit.Success, cid)
	return true
}

// Grant returns the grant of the session while its mode is open. This is the
// check every changing route makes before it asks anything else.
func (m *Mode) Grant(s *auth.Session) (string, bool) {
	g, _, open := s.Admin(m.cfg.Clock.Now())
	return g, open
}

// Remaining is how long the mode of the session stays open, by the service's
// clock, rounded down to whole seconds; zero when it is not open.
func (m *Mode) Remaining(s *auth.Session) (time.Duration, bool) {
	_, until, open := s.Admin(m.cfg.Clock.Now())
	if !open {
		return 0, false
	}
	return until.Sub(m.cfg.Clock.Now()).Truncate(time.Second), true
}

// CloseAll asks the broker to forget every grant: the service has just started
// and holds none of them in memory any more.
func (m *Mode) CloseAll(ctx context.Context) error {
	if !m.available() {
		return ErrUnavailable
	}
	if a := m.call(ctx, brokerclient.AdminRequest{Op: brokerclient.AdminCloseAll, CorrelationID: m.cid("")}); a.Code != brokerclient.CodeSuccess {
		return fmt.Errorf("admin.close_all: %s", a.Code)
	}
	return nil
}

// Enroll writes the verifier at the first setup. The password is the one the
// service has just accepted for the new account. An existing verifier is not
// replaced.
func (m *Mode) Enroll(ctx context.Context, password, cid string) error {
	if !m.available() {
		return ErrUnavailable
	}
	a := m.call(ctx, brokerclient.AdminRequest{Op: brokerclient.AdminEnroll, Password: password, CorrelationID: m.cid(cid)})
	if a.Code == brokerclient.CodeSuccess || a.Code == brokerclient.CodeAlreadyEnrolled {
		return nil
	}
	e, _ := failure(a)
	return e
}

// Change replaces the verifier, before the service stores the account's new
// password (ADR 0014 TP6, A5) and, with the passwords swapped, to take that back
// when the account could not be stored. The caller has checked oldPassword
// against the account, so a broker that refuses it is ErrVerifierMismatch. The
// broker checks the old one, deletes every grant and stores the
// new one. A broker without a verifier gets the new password enrolled. The
// grant of the session is forgotten here as well.
func (m *Mode) Change(ctx context.Context, s *auth.Session, oldPassword, newPassword, cid string) error {
	defer s.TakeAdmin()
	if !m.available() {
		return ErrUnavailable
	}
	a := m.call(ctx, brokerclient.AdminRequest{Op: brokerclient.AdminChange, Password: oldPassword, NewPassword: newPassword, CorrelationID: m.cid(cid)})
	switch a.Code {
	case brokerclient.CodeSuccess:
		return nil
	case brokerclient.CodeNotEnrolled:
		return m.Enroll(ctx, newPassword, cid)
	}
	e, res := failure(a)
	if a.Code == brokerclient.CodeWrongPassword {
		e, res = ErrVerifierMismatch, audit.Failed
	}
	m.record(s.Username, audit.AdminFailed, res, cid)
	return e
}
