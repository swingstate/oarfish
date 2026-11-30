package server

import (
	"context"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/clock"
)

// ADR 0012 N7 item 11: 8 live views device-wide, at most 3 per session.
func TestLiveViewLimits(t *testing.T) {
	f := newAccessFixture(t, clock.System())
	first := f.setupViaAPI()
	srv := httptest.NewServer(f.handler)
	defer srv.Close()

	type stream struct {
		resp   *http.Response
		cancel context.CancelFunc
	}
	open := func(s session) (*stream, int) {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
		req.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
		resp, err := srv.Client().Do(req)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			cancel()
			return nil, resp.StatusCode
		}
		return &stream{resp, cancel}, resp.StatusCode
	}
	closeAll := func(ss ...*stream) {
		for _, s := range ss {
			if s != nil {
				s.cancel()
				s.resp.Body.Close()
			}
		}
	}

	// Three for one session, the fourth is refused.
	var a []*stream
	for i := 0; i < 3; i++ {
		s, code := open(first)
		if s == nil {
			t.Fatalf("view %d of the session refused (%d)", i+1, code)
		}
		a = append(a, s)
	}
	if s, code := open(first); s != nil || code != http.StatusServiceUnavailable {
		closeAll(s)
		t.Fatalf("a fourth view of one session: %d", code)
	}
	// Another session is not affected.
	second := session{token: f.auth.login(t).token}
	third := session{token: f.auth.login(t).token}
	var b, c []*stream
	for i := 0; i < 3; i++ {
		s, code := open(second)
		if s == nil {
			t.Fatalf("view %d of the second session refused (%d)", i+1, code)
		}
		b = append(b, s)
	}
	// 3 + 3 + 2 = 8 device-wide; the ninth is refused although the third session has none.
	for i := 0; i < 2; i++ {
		s, code := open(third)
		if s == nil {
			t.Fatalf("view %d of the third session refused (%d)", i+1, code)
		}
		c = append(c, s)
	}
	if s, code := open(third); s != nil || code != http.StatusServiceUnavailable {
		closeAll(s)
		t.Fatalf("a ninth view device-wide: %d", code)
	}
	// A closed view gives its place back.
	closeAll(a[0])
	deadline := 200
	for ; deadline > 0; deadline-- {
		s, code := open(first)
		if s != nil {
			closeAll(s)
			break
		}
		if code != http.StatusServiceUnavailable {
			t.Fatalf("code %d", code)
		}
		waitABit()
	}
	if deadline == 0 {
		t.Fatal("a closed view did not give its place back")
	}
	closeAll(a[1:]...)
	closeAll(b...)
	closeAll(c...)
}

func TestViewCounter(t *testing.T) {
	v := newViewCounter(3)
	s1, s2 := newSessionPtr(t), newSessionPtr(t)
	var rel []func()
	for i := 0; i < 3; i++ {
		r, ok := v.acquire(s1)
		if !ok {
			t.Fatal("refused below the bound")
		}
		rel = append(rel, r)
	}
	if _, ok := v.acquire(s1); ok {
		t.Fatal("fourth view taken")
	}
	if _, ok := v.acquire(s2); !ok {
		t.Fatal("another session refused")
	}
	rel[0]()
	rel[0]()
	if _, ok := v.acquire(s1); !ok {
		t.Fatal("no place after a release")
	}
	if _, ok := v.acquire(s1); ok {
		t.Fatal("a release was counted twice")
	}
}

func waitABit() { time.Sleep(10 * time.Millisecond) }

func newSessionPtr(t *testing.T) *auth.Session {
	t.Helper()
	a := newTestAuth(t, clock.System())
	a.completeSetup(t)
	_, s, err := a.m.Login(context.Background(), auth.Attempt{}, testUser, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
