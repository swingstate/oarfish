package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
)

// Throwaway values only.
const (
	fakeGrant    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	fakeGrant2   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	fakePassword = "fake-test-password-1"
)

type fakeBroker struct {
	mu        sync.Mutex
	available bool
	minutes   bool                       // the broker takes the lifetime
	answers   []brokerclient.AdminAnswer // used in order; the last one repeats
	reqs      []brokerclient.AdminRequest
}

func (b *fakeBroker) Available() bool { return b.available }

func (b *fakeBroker) Admin(_ context.Context, r brokerclient.AdminRequest) brokerclient.AdminAnswer {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reqs = append(b.reqs, r)
	if len(b.answers) == 0 {
		return brokerclient.AdminAnswer{Code: brokerclient.CodeSuccess}
	}
	a := b.answers[0]
	if len(b.answers) > 1 {
		b.answers = b.answers[1:]
	}
	return a
}

func (b *fakeBroker) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	return brokerclient.Status{AdminMinutes: b.minutes}, brokerclient.CodeSuccess
}

func (b *fakeBroker) ops() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var o []string
	for _, r := range b.reqs {
		o = append(o, string(r.Op))
	}
	return o
}

func (b *fakeBroker) last() brokerclient.AdminRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reqs[len(b.reqs)-1]
}

type fakeAccount struct {
	err     error
	matches bool
}

func (a fakeAccount) ConfirmPassword(context.Context, *auth.Session, string) error { return a.err }

func (a fakeAccount) Matches(context.Context, string) (bool, error) { return a.matches, nil }

type sink struct {
	mu sync.Mutex
	ev []audit.Event
}

func (s *sink) record(e audit.Event) { s.mu.Lock(); s.ev = append(s.ev, e); s.mu.Unlock() }
func (s *sink) list() []audit.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]audit.Event(nil), s.ev...)
}

type rig struct {
	m     *Mode
	b     *fakeBroker
	clk   *clocktest.Fake
	audit *sink
	sess  *auth.Sessions
}

func newRig(t *testing.T, acct error, answers ...brokerclient.AdminAnswer) *rig {
	t.Helper()
	r := &rig{b: &fakeBroker{available: true, answers: answers}, clk: clocktest.New(), audit: &sink{}}
	r.m = New(Config{Broker: r.b, Account: fakeAccount{err: acct}, Clock: r.clk, Audit: r.audit.record, NewID: func() string { return "00000000000000aa" }})
	r.sess = auth.NewSessions(r.clk)
	return r
}

func (r *rig) session(t *testing.T) (string, *auth.Session) {
	t.Helper()
	tok, s, err := r.sess.Create("admin-test")
	if err != nil {
		t.Fatal(err)
	}
	return tok, s
}

func opened(grant string) brokerclient.AdminAnswer {
	return brokerclient.AdminAnswer{Code: brokerclient.CodeSuccess, Grant: grant, ExpiresInS: 900}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 2000; i++ {
		if ok() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("never: %s", what)
}

func TestOpenKeepsTheGrantInTheSession(t *testing.T) {
	r := newRig(t, nil, opened(fakeGrant))
	_, s := r.session(t)
	until, err := r.m.Open(context.Background(), s, fakePassword, 15, "0123456789abcdef")
	if err != nil || !until.Equal(r.clk.Now().Add(15*time.Minute)) {
		t.Fatalf("%v %v", until, err)
	}
	if got := r.b.last(); got.Op != brokerclient.AdminOpen || got.Password != fakePassword {
		t.Fatalf("%+v", got)
	}
	if g, ok := r.m.Grant(s); !ok || g != fakeGrant {
		t.Fatalf("grant %q %v", g, ok)
	}
	if rem, ok := r.m.Remaining(s); !ok || rem != 15*time.Minute {
		t.Fatalf("remaining %v %v", rem, ok)
	}
	// Another session has none.
	_, other := r.session(t)
	if _, ok := r.m.Grant(other); ok {
		t.Fatal("the mode is open for another session")
	}
	// 15 minutes from the password; use does not move it.
	r.clk.Advance(14*time.Minute + 59*time.Second)
	if _, ok := r.m.Grant(s); !ok {
		t.Fatal("ended early")
	}
	r.clk.Advance(time.Second)
	if _, ok := r.m.Grant(s); ok {
		t.Fatal("did not end after 15 minutes")
	}
	ev := r.audit.list()
	if len(ev) != 1 || ev[0].Action != audit.AdminOpened || ev[0].Target != audit.TargetAdmin || ev[0].Result != audit.Success || ev[0].User != "admin-test" {
		t.Fatalf("%+v", ev)
	}
}

func TestOpenRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		ans    brokerclient.AdminAnswer
		code   string
		retry  int
		result audit.Result
	}{
		"wrong password": {brokerclient.AdminAnswer{Code: brokerclient.CodeWrongPassword}, "wrong_password", 0, audit.WrongPassword},
		"rate limited":   {brokerclient.AdminAnswer{Code: brokerclient.CodeRateLimited, RetryAfterS: 7}, "rate_limited", 7, audit.RateLimited},
		"ninth grant":    {brokerclient.AdminAnswer{Code: brokerclient.CodeTooManyGrants}, "too_many_grants", 0, audit.TooManyGrants},
		"unreachable":    {brokerclient.AdminAnswer{Code: brokerclient.CodeUnavailable}, "unavailable", 0, audit.Unavailable},
		"internal":       {brokerclient.AdminAnswer{Code: brokerclient.CodeInternal}, "internal", 0, audit.Failed},
		"bad request":    {brokerclient.AdminAnswer{Code: brokerclient.CodeBadRequest}, "bad_request", 0, audit.Failed},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, nil, tc.ans)
			_, s := r.session(t)
			_, err := r.m.Open(context.Background(), s, fakePassword, 15, "0123456789abcdef")
			var e *Error
			if !errors.As(err, &e) || e.Code != tc.code || e.RetryAfterS != tc.retry {
				t.Fatalf("%v", err)
			}
			if _, ok := r.m.Grant(s); ok {
				t.Fatal("a refusal opened the mode")
			}
			ev := r.audit.list()
			if len(ev) != 1 || ev[0].Action != audit.AdminFailed || ev[0].Result != tc.result {
				t.Fatalf("%+v", ev)
			}
		})
	}
}

func TestOpenWithoutABroker(t *testing.T) {
	r := newRig(t, nil)
	r.b.available = false
	_, s := r.session(t)
	if _, err := r.m.Open(context.Background(), s, fakePassword, 15, ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("%v", err)
	}
	if len(r.b.ops()) != 0 {
		t.Fatal("an unreachable broker was called")
	}
	if _, err := New(Config{}).Open(context.Background(), s, fakePassword, 15, ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no broker: %v", err)
	}
}

// ADR 0014 S3: with no verifier yet the service checks the password against its
// own account and enrols it; a password the account does not accept enrols
// nothing.
func TestOpenEnrolsOnce(t *testing.T) {
	r := newRig(t, nil, brokerclient.AdminAnswer{Code: brokerclient.CodeNotEnrolled}, brokerclient.AdminAnswer{Code: brokerclient.CodeSuccess}, opened(fakeGrant))
	_, s := r.session(t)
	if _, err := r.m.Open(context.Background(), s, fakePassword, 15, ""); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.b.ops(), " "); got != "admin.open admin.enroll admin.open" {
		t.Fatalf("ops %s", got)
	}
	wrong := errors.New("the account refuses")
	r = newRig(t, wrong, brokerclient.AdminAnswer{Code: brokerclient.CodeNotEnrolled})
	_, s = r.session(t)
	if _, err := r.m.Open(context.Background(), s, fakePassword, 15, ""); !errors.Is(err, wrong) {
		t.Fatalf("%v", err)
	}
	if got := strings.Join(r.b.ops(), " "); got != "admin.open" {
		t.Fatalf("ops %s: enrolled a password the account refused", got)
	}
}

// The grant ends at the broker with the session, whichever way the session ends.
func TestSessionEndClosesTheGrant(t *testing.T) {
	ends := map[string]func(t *testing.T, r *rig, tok string, s *auth.Session){
		"sign-out": func(_ *testing.T, r *rig, tok string, _ *auth.Session) { r.sess.Delete(tok) },
		"other sessions": func(t *testing.T, r *rig, _ string, _ *auth.Session) {
			_, keep := r.session(t)
			r.sess.DeleteOthers(keep)
		},
		"close all": func(_ *testing.T, r *rig, _ string, _ *auth.Session) { r.sess.CloseAll() },
		"expiry": func(_ *testing.T, r *rig, tok string, _ *auth.Session) {
			r.clk.Advance(auth.IdleTimeout + time.Second)
			r.sess.Lookup(tok, false)
		},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, nil, opened(fakeGrant))
			tok, s := r.session(t)
			if _, err := r.m.Open(context.Background(), s, fakePassword, 15, ""); err != nil {
				t.Fatal(err)
			}
			end(t, r, tok, s)
			waitFor(t, "admin.close", func() bool { return len(r.b.ops()) == 2 })
			if got := r.b.last(); got.Op != brokerclient.AdminClose || got.Grant != fakeGrant {
				t.Fatalf("%+v", got)
			}
			waitFor(t, "the audit entry", func() bool { return len(r.audit.list()) == 2 })
			if ev := r.audit.list()[1]; ev.Action != audit.AdminClosed || ev.Result != audit.Success {
				t.Fatalf("%+v", ev)
			}
			if _, ok := r.m.Grant(s); ok {
				t.Fatal("the session still holds the grant")
			}
		})
	}
}

// A session that never opened the mode sends nothing when it ends.
func TestSessionEndWithoutTheModeSendsNothing(t *testing.T) {
	r := newRig(t, nil, opened(fakeGrant))
	tok, s := r.session(t)
	_ = s
	r.sess.Delete(tok)
	time.Sleep(20 * time.Millisecond)
	if len(r.b.ops()) != 0 {
		t.Fatalf("%v", r.b.ops())
	}
}

func TestCloseByThePerson(t *testing.T) {
	r := newRig(t, nil, opened(fakeGrant))
	_, s := r.session(t)
	if r.m.Close(context.Background(), s, "") {
		t.Fatal("closed a mode that was not open")
	}
	r.m.Open(context.Background(), s, fakePassword, 15, "")
	if !r.m.Close(context.Background(), s, "0123456789abcdef") {
		t.Fatal("not closed")
	}
	if got := r.b.last(); got.Op != brokerclient.AdminClose || got.Grant != fakeGrant {
		t.Fatalf("%+v", got)
	}
	if _, ok := r.m.Grant(s); ok {
		t.Fatal("still open")
	}
	if r.m.Close(context.Background(), s, "") {
		t.Fatal("closed twice")
	}
}

func TestOpenAgainReplacesTheGrant(t *testing.T) {
	r := newRig(t, nil, opened(fakeGrant), opened(fakeGrant2))
	_, s := r.session(t)
	r.m.Open(context.Background(), s, fakePassword, 15, "")
	r.clk.Advance(5 * time.Minute)
	if _, err := r.m.Open(context.Background(), s, fakePassword, 15, ""); err != nil {
		t.Fatal(err)
	}
	if g, _ := r.m.Grant(s); g != fakeGrant2 {
		t.Fatalf("grant %q", g)
	}
	if got := r.b.last(); got.Op != brokerclient.AdminClose || got.Grant != fakeGrant {
		t.Fatalf("the old grant was not closed: %+v", got)
	}
	if rem, _ := r.m.Remaining(s); rem != 15*time.Minute {
		t.Fatalf("remaining %v", rem)
	}
}

func TestCloseAllAndEnrollAndChange(t *testing.T) {
	r := newRig(t, nil, opened(fakeGrant))
	if err := r.m.CloseAll(context.Background()); err != nil || r.b.last().Op != brokerclient.AdminCloseAll {
		t.Fatalf("%v", err)
	}
	r.b.answers = []brokerclient.AdminAnswer{{Code: brokerclient.CodeAlreadyEnrolled}}
	if err := r.m.Enroll(context.Background(), fakePassword, ""); err != nil {
		t.Fatalf("an existing verifier is not an error: %v", err)
	}
	// A change forgets the session's grant, also when the broker refuses it.
	_, s := r.session(t)
	s.SetAdmin(fakeGrant, r.clk.Now().Add(time.Minute))
	r.b.answers = []brokerclient.AdminAnswer{{Code: brokerclient.CodeWrongPassword}}
	var e *Error
	if err := r.m.Change(context.Background(), s, "old-fake", "new-fake", ""); !errors.As(err, &e) || e.Code != "verifier_mismatch" {
		t.Fatalf("%v", err)
	}
	if _, ok := r.m.Grant(s); ok {
		t.Fatal("the grant outlived a password change")
	}
	// Without a verifier the new password is enrolled.
	r.b.answers = []brokerclient.AdminAnswer{{Code: brokerclient.CodeNotEnrolled}, {Code: brokerclient.CodeSuccess}}
	r.b.reqs = nil
	if err := r.m.Change(context.Background(), s, "old-fake", "new-fake", ""); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.b.ops(), " "); got != "admin.change admin.enroll" || r.b.last().Password != "new-fake" {
		t.Fatalf("%s %+v", got, r.b.last())
	}
	r.b.available = false
	if err := r.m.CloseAll(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("%v", err)
	}
}

// No password and no grant is in an audit entry or in the text of an error.
func TestNothingSecretIsAudited(t *testing.T) {
	r := newRig(t, nil, opened(fakeGrant), brokerclient.AdminAnswer{Code: brokerclient.CodeWrongPassword})
	_, s := r.session(t)
	r.m.Open(context.Background(), s, fakePassword, 15, "")
	_, err := r.m.Open(context.Background(), s, fakePassword, 15, "")
	r.m.Close(context.Background(), s, "")
	text := fmt.Sprintf("%+v %v", r.audit.list(), err)
	for _, secret := range []string{fakePassword, fakeGrant} {
		if strings.Contains(text, secret) {
			t.Errorf("a secret is in %s", text)
		}
	}
}

// ADR 0014 TP6: a password that the account takes and the broker refuses is
// told apart from a wrong one.
func TestOpenTellsAMismatchFromAWrongPassword(t *testing.T) {
	for _, tc := range []struct {
		matches bool
		want    string
	}{{true, "verifier_mismatch"}, {false, "wrong_password"}} {
		r := newRig(t, nil, brokerclient.AdminAnswer{Code: brokerclient.CodeWrongPassword})
		r.m = New(Config{Broker: r.b, Account: fakeAccount{matches: tc.matches}, Clock: r.clk, Audit: r.audit.record})
		_, s := r.session(t)
		var e *Error
		if _, err := r.m.Open(context.Background(), s, fakePassword, 15, ""); !errors.As(err, &e) || e.Code != tc.want {
			t.Errorf("matches %v: %v, want %s", tc.matches, err, tc.want)
		}
	}
}

// TR1-FIX2: the broker's full window is its own error and its own audit result,
// on the opening and on the change, not internal.
func TestOpenWindowRefusalIsItsOwnReason(t *testing.T) {
	r := newRig(t, nil, brokerclient.AdminAnswer{Code: brokerclient.CodeOpenRateLimited})
	_, s := r.session(t)
	_, openErr := r.m.Open(context.Background(), s, fakePassword, 15, "")
	changeErr := r.m.Change(context.Background(), s, "old-fake", "new-fake", "")
	for _, err := range []error{openErr, changeErr} {
		var e *Error
		if !errors.As(err, &e) || e.Code != "open_rate_limited" || e.RetryAfterS != 0 {
			t.Errorf("%v", err)
		}
	}
	got := r.audit.list()
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	for _, e := range got {
		if e.Action != audit.AdminFailed || e.Result != audit.OpenRateLimited {
			t.Errorf("%+v", e)
		}
	}
}

// The lifetime the person chose goes to a broker that takes it; an older one is
// asked for its own 15 minutes (ADR 0014 A15).
func TestOpenAsksForTheChosenMinutes(t *testing.T) {
	for _, tc := range []struct {
		takes      bool
		want, sent int
	}{{true, 60, 60}, {true, 720, 720}, {true, 15, 0}, {false, 60, 0}} {
		r := newRig(t, nil, opened(fakeGrant))
		r.b.minutes = tc.takes
		_, s := r.session(t)
		if _, err := r.m.Open(context.Background(), s, fakePassword, tc.want, ""); err != nil {
			t.Fatal(err)
		}
		if got := r.b.last().Minutes; got != tc.sent {
			t.Errorf("%+v: sent %d", tc, got)
		}
		if r.m.Choosable(context.Background()) != tc.takes {
			t.Errorf("%+v: choosable is wrong", tc)
		}
	}
}
