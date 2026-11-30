package auth

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"testing"
	"time"
)

const wrongPassword = "wrong-password-123"

var ctx = context.Background()

func lan(a string) Attempt { return Attempt{Remote: netip.MustParseAddr(a)} }

func (c counted) fail(t *testing.T, att Attempt) {
	t.Helper()
	if _, _, err := c.m.Login(ctx, att, "admin-test", wrongPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("a wrong password: %v", err)
	}
}

func (c counted) ok(t *testing.T, att Attempt) {
	t.Helper()
	if _, _, err := c.m.Login(ctx, att, "admin-test", sentinelPassword); err != nil {
		t.Fatalf("sign-in refused: %v", err)
	}
}

func (c counted) refused(t *testing.T, att Attempt) time.Duration {
	t.Helper()
	_, _, err := c.m.Login(ctx, att, "admin-test", sentinelPassword)
	var rl *RateLimitedError
	if !errors.As(err, &rl) {
		t.Fatalf("expected a refusal, got %v", err)
	}
	return rl.RetryAfter
}

// known is an attempt of a browser that holds a valid device cookie.
func (c counted) known(t *testing.T, src string) Attempt {
	t.Helper()
	v, err := c.m.IssueDevice("")
	if err != nil {
		t.Fatal(err)
	}
	att := Attempt{Device: v}
	if src != "" {
		att.Remote = netip.MustParseAddr(src)
	}
	return att
}

// N6: from the 5th consecutive failure 1 s, doubling; L1, L2 and L3 up to 15
// minutes, L4 up to 1 minute.
func TestBackoffTable(t *testing.T) {
	for _, tc := range []struct {
		n    int
		max  time.Duration
		want time.Duration
	}{
		{5, BackoffMax, time.Second}, {6, BackoffMax, 2 * time.Second}, {7, BackoffMax, 4 * time.Second},
		{9, BackoffMax, 16 * time.Second}, {14, BackoffMax, 512 * time.Second}, {15, BackoffMax, 15 * time.Minute},
		{64, BackoffMax, 15 * time.Minute}, {9, SessionBackoffMax, 16 * time.Second}, {10, SessionBackoffMax, 32 * time.Second},
		{11, SessionBackoffMax, time.Minute}, {20, SessionBackoffMax, time.Minute},
	} {
		if got := backoff(tc.n, tc.max); got != tc.want {
			t.Errorf("backoff(%d, %s) = %s, want %s", tc.n, tc.max, got, tc.want)
		}
	}
}

// L2: a source waits from its 5th failure; another source does not.
func TestL2PerSource(t *testing.T) {
	c := newCounted(t)
	c.setup(t)
	a, b := lan("192.0.2.10"), lan("192.0.2.11")
	for i := 0; i < FailuresBeforeBackoff; i++ {
		c.clock.Advance(7 * time.Second)
		c.fail(t, a)
	}
	if w := c.refused(t, a); w != time.Second {
		t.Fatalf("wait %s, want 1s", w)
	}
	c.ok(t, b)
	c.clock.Advance(time.Second)
	c.ok(t, a)
}

// L2: an IPv6 source is its /64; an IPv4-mapped address is the IPv4 address.
func TestL2SourceGrouping(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"2001:db8:1:2::1", "2001:db8:1:2:ffff::9", true},
		{"2001:db8:1:2::1", "2001:db8:1:3::1", false},
		{"192.0.2.1", "::ffff:192.0.2.1", true},
		{"192.0.2.1", "192.0.2.2", false},
		{"fe80::1%eth0", "fe80::2%eth1", true},
	} {
		got := sourceKey(netip.MustParseAddr(tc.a)) == sourceKey(netip.MustParseAddr(tc.b))
		if got != tc.same {
			t.Errorf("%s and %s: same source = %v, want %v", tc.a, tc.b, got, tc.same)
		}
	}
	c := newCounted(t)
	c.setup(t)
	for i := 0; i < FailuresBeforeBackoff; i++ {
		c.clock.Advance(7 * time.Second)
		c.fail(t, lan(fmt.Sprintf("2001:db8:1:2::%x", i+1)))
	}
	c.refused(t, lan("2001:db8:1:2:aaaa::1"))
	c.ok(t, lan("2001:db8:1:3::1"))
}

// L2 together: 10 attempts per minute, 60 failures per hour.
func TestL2GlobalCaps(t *testing.T) {
	c := newCounted(t)
	c.setup(t)
	for i := 0; i < UnknownAttemptsPerMinute; i++ {
		c.fail(t, lan(fmt.Sprintf("192.0.2.%d", i+1)))
	}
	if w := c.refused(t, lan("192.0.2.200")); w <= 0 || w > Window {
		t.Fatalf("wait %s", w)
	}
	c.clock.Advance(Window)
	c.ok(t, lan("192.0.2.200"))

	// 60 failures per hour: spread so that the rate cap does not bite.
	c = newCounted(t)
	c.setup(t)
	for i := 0; i < UnknownFailuresPerHour; i++ {
		c.clock.Advance(7 * time.Second)
		c.fail(t, lan(fmt.Sprintf("198.51.100.%d", i+1)))
	}
	c.clock.Advance(7 * time.Second)
	w := c.refused(t, lan("203.0.113.1"))
	if w < 40*time.Minute || w > time.Hour {
		t.Fatalf("hourly cap: wait %s", w)
	}
	c.clock.Advance(w)
	c.ok(t, lan("203.0.113.1"))
}

// L2 remembers at most 256 sources; the oldest is dropped.
func TestL2RemembersAtMost256Sources(t *testing.T) {
	c := newCounted(t)
	for i := 0; i < MaxSources+20; i++ {
		c.clock.Advance(time.Second)
		a := netip.MustParseAddr(fmt.Sprintf("10.1.%d.%d", i/256, i%256))
		c.m.lanes.failure(ticket{laneUnknown, sourceKey(a)})
		if n := len(c.m.lanes.unknown); n > MaxSources {
			t.Fatalf("%d sources remembered", n)
		}
	}
	if _, ok := c.m.lanes.unknown["10.1.0.0"]; ok {
		t.Fatal("the oldest source is still remembered")
	}
	if _, ok := c.m.lanes.unknown["10.1.1.19"]; !ok { // a recent one
		t.Fatal("a recent source was dropped")
	}
}

// L1 per cookie: 5 attempts per minute, backoff from the 5th failure.
func TestL1KnownBrowser(t *testing.T) {
	c := newCounted(t)
	c.setup(t)
	att := c.known(t, "192.0.2.20")
	for i := 0; i < FailuresBeforeBackoff; i++ {
		c.clock.Advance(20 * time.Second)
		c.fail(t, att)
	}
	if w := c.refused(t, att); w != time.Second {
		t.Fatalf("wait %s, want 1s", w)
	}
	c.clock.Advance(time.Second)
	c.ok(t, att)

	// Five attempts per minute, successes included.
	c = newCounted(t)
	c.setup(t)
	att = c.known(t, "192.0.2.21")
	for i := 0; i < KnownAttemptsPerMinute; i++ {
		c.ok(t, att)
	}
	if w := c.refused(t, att); w <= 0 || w > Window {
		t.Fatalf("wait %s", w)
	}
	c.clock.Advance(Window)
	c.ok(t, att)
}

// L1: 20 consecutive failures of one cookie send it to L2.
func TestL1FallsBackToL2After20Failures(t *testing.T) {
	c := newCounted(t)
	c.setup(t)
	att := c.known(t, "192.0.2.30")
	id, _ := c.m.DeviceID(att.Device)
	for i := 0; i < DeviceFailuresFallback; i++ {
		c.clock.Advance(BackoffMax + time.Minute)
		tk, w := c.m.lanes.admit(att, id)
		if w != 0 || tk.lane != laneKnown {
			t.Fatalf("attempt %d: lane %v wait %s", i+1, tk.lane, w)
		}
		c.m.lanes.failure(tk)
	}
	c.clock.Advance(BackoffMax + time.Minute)
	tk, w := c.m.lanes.admit(att, id)
	if w != 0 || tk.lane != laneUnknown {
		t.Fatalf("after 20 failures: lane %v wait %s, want L2", tk.lane, w)
	}
}

// L3: loopback without a cookie is one source of its own, 10 per minute, and
// never counted in L2.
func TestL3Loopback(t *testing.T) {
	c := newCounted(t)
	c.setup(t)
	for i := 0; i < FailuresBeforeBackoff; i++ {
		c.clock.Advance(7 * time.Second)
		c.fail(t, Attempt{})
	}
	if w := c.refused(t, Attempt{}); w != time.Second {
		t.Fatalf("wait %s, want 1s", w)
	}
	if n := c.m.lanes.unknownFail.next; n != 0 {
		t.Fatalf("loopback failures counted in L2 (%d)", n)
	}
	c = newCounted(t)
	c.setup(t)
	for i := 0; i < LoopbackAttemptsPerMinute; i++ {
		c.ok(t, Attempt{})
	}
	c.refused(t, Attempt{})
	c.clock.Advance(Window)
	c.ok(t, Attempt{})
}

// A failure in one lane never delays another: L2 is flooded to both caps and
// L1, L3 and L4 stay untouched.
func TestLanesDoNotDelayEachOther(t *testing.T) {
	c := newCounted(t)
	sess := c.setup(t)
	known := c.known(t, "192.0.2.40")
	for i := 0; i < UnknownFailuresPerHour; i++ {
		c.clock.Advance(7 * time.Second)
		c.fail(t, lan(fmt.Sprintf("198.51.100.%d", i+1)))
	}
	for i := 0; i < FailuresBeforeBackoff; i++ {
		c.clock.Advance(7 * time.Second)
		c.fail(t, Attempt{}) // and L3 itself
	}
	c.refused(t, lan("203.0.113.9")) // L2 is closed
	c.refused(t, Attempt{})          // so is L3, by its own failures
	c.ok(t, known)                   // L1 is not
	if err := c.m.ConfirmPassword(ctx, sess, sentinelPassword); err != nil {
		t.Fatalf("L4 delayed by another lane: %v", err)
	}
	// And the other way: a session in backoff does not delay L1 or L2.
	c = newCounted(t)
	sess = c.setup(t)
	for i := 0; i < FailuresBeforeBackoff; i++ {
		_ = c.m.ConfirmPassword(ctx, sess, wrongPassword)
	}
	if c.m.SessionAllow(sess) == 0 {
		t.Fatal("the session is not waiting")
	}
	c.ok(t, c.known(t, "192.0.2.41"))
	c.ok(t, lan("192.0.2.42"))
	c.ok(t, Attempt{})
}

// L4: from the 5th failure 1 s doubling to 1 min; the 10th ends the session.
func TestL4SessionEndsAtTheTenthFailure(t *testing.T) {
	c := newCounted(t)
	raw, sess, err := c.m.Setup(ctx, Attempt{}, readToken(t, c.dir), "admin-test", sentinelPassword)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < SessionFailuresEnd; i++ {
		c.clock.Advance(SessionBackoffMax)
		if err := c.m.ConfirmPassword(ctx, sess, wrongPassword); !errors.Is(err, ErrWrongPassword) {
			t.Fatalf("failure %d: %v", i, err)
		}
		if _, _, ok := c.m.Sessions().Lookup(raw, false); !ok {
			t.Fatalf("the session ended at failure %d", i)
		}
	}
	c.clock.Advance(SessionBackoffMax)
	if err := c.m.ConfirmPassword(ctx, sess, wrongPassword); !errors.Is(err, ErrSessionEnded) {
		t.Fatalf("the 10th failure: %v", err)
	}
	if _, _, ok := c.m.Sessions().Lookup(raw, false); ok {
		t.Fatal("the session survived the 10th failure")
	}
	select {
	case <-sess.Done():
	default:
		t.Fatal("the session context is not closed")
	}
}

// L4: a success resets the count; the change of password uses the same lane.
func TestL4SuccessResetsAndPasswordChangeCounts(t *testing.T) {
	c := newCounted(t)
	sess := c.setup(t)
	for i := 0; i < SessionFailuresEnd-1; i++ {
		c.clock.Advance(SessionBackoffMax)
		if err := c.m.ChangePassword(ctx, sess, wrongPassword, "another-password-456"); !errors.Is(err, ErrWrongPassword) {
			t.Fatal(err)
		}
	}
	c.clock.Advance(SessionBackoffMax)
	if err := c.m.ConfirmPassword(ctx, sess, sentinelPassword); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < SessionFailuresEnd-1; i++ {
		c.clock.Advance(SessionBackoffMax)
		_ = c.m.ConfirmPassword(ctx, sess, wrongPassword)
	}
	c.clock.Advance(SessionBackoffMax)
	if err := c.m.ChangePassword(ctx, sess, wrongPassword, "another-password-456"); !errors.Is(err, ErrSessionEnded) {
		t.Fatalf("%v", err)
	}
}

// L5: per source; a wrong token costs no hash; another source is not affected.
func TestL5SetupPerSource(t *testing.T) {
	c := newCounted(t)
	a, b := lan("192.0.2.50"), lan("192.0.2.51")
	for i := 0; i < SetupAttemptsPerMinute; i++ {
		if _, _, err := c.m.Setup(ctx, a, "wrong", "admin-test", sentinelPassword); !errors.Is(err, ErrInvalidSetupToken) {
			t.Fatal(err)
		}
	}
	var rl *RateLimitedError
	if _, _, err := c.m.Setup(ctx, a, readToken(t, c.dir), "admin-test", sentinelPassword); !errors.As(err, &rl) {
		t.Fatalf("%v", err)
	}
	if c.hashes.Load() != 0 {
		t.Fatal("a hash before the token matched")
	}
	if _, _, err := c.m.Setup(ctx, b, readToken(t, c.dir), "admin-test", sentinelPassword); err != nil {
		t.Fatalf("another source: %v", err)
	}
}

// One hash at a time; the waiting order is L4, L1, L3, L2.
func TestHashWaitingOrder(t *testing.T) {
	h := NewHasherWithParams(cheap)
	if err := h.acquire(ctx); err != nil { // someone hashes
		t.Fatal(err)
	}
	order := make(chan int, 4)
	started := make(chan struct{})
	for _, p := range []int{prioUnknown, prioLoopback, prioKnown, prioSession} {
		go func() {
			started <- struct{}{}
			if err := h.acquire(withPriority(ctx, p)); err != nil {
				return
			}
			order <- p
			h.gate.release()
		}()
		<-started
		// Let the goroutine park in the queue before the next one starts.
		for {
			h.gate.mu.Lock()
			n := len(h.gate.waiters[p])
			h.gate.mu.Unlock()
			if n == 1 {
				break
			}
			time.Sleep(time.Millisecond)
		}
	}
	h.gate.release()
	for _, want := range []int{prioSession, prioKnown, prioLoopback, prioUnknown} {
		select {
		case got := <-order:
			if got != want {
				t.Fatalf("got priority %d, want %d", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out")
		}
	}
}

// A waiter that gives up leaves the queue and does not keep the turn.
func TestGateWaiterCancelled(t *testing.T) {
	g := newGate()
	if err := g.acquire(ctx); err != nil {
		t.Fatal(err)
	}
	cctx, cancel := context.WithCancel(ctx)
	done := make(chan error)
	go func() { done <- g.acquire(cctx) }()
	for {
		g.mu.Lock()
		n := len(g.waiters[prioUnknown])
		g.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	g.release()
	if err := g.acquire(ctx); err != nil {
		t.Fatal(err)
	}
}
