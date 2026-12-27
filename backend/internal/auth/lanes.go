package auth

import (
	"net/netip"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/clock"
)

// The login lanes (ADR 0012 N6, TR1c-2). A failure in one lane never delays
// another. The state is in memory; a restart clears the counters.
//
//	L1 known browser  a sign-in with a valid device cookie, per cookie
//	L2 unknown source a sign-in from the LAN without one, per source, plus caps for all of L2
//	L3 loopback       a sign-in on the loopback listener without a device cookie
//	L4 signed-in      every password check of a session (session.go: sessionLane)
//	L5 setup          the setup token, per source, no backoff
const (
	// FailuresBeforeBackoff consecutive failures start the backoff of L1, L2,
	// L3 and L4: after the fifth failure the next attempt must wait
	// BackoffStart, after the sixth twice as long, and so on.
	FailuresBeforeBackoff = 5
	BackoffStart          = time.Second
	// BackoffMax is the longest wait of L1, L2 and L3; SessionBackoffMax that of L4.
	BackoffMax        = 15 * time.Minute
	SessionBackoffMax = time.Minute
	// SessionFailuresEnd consecutive failures in L4 end the session.
	SessionFailuresEnd = 10
	// DeviceFailuresFallback consecutive failures of one device cookie make
	// its sign-ins fall back to L2.
	DeviceFailuresFallback = 20

	KnownAttemptsPerMinute    = 5
	LoopbackAttemptsPerMinute = 10
	UnknownAttemptsPerMinute  = 10 // all of L2 together
	UnknownFailuresPerHour    = 60 // all of L2 together
	SetupAttemptsPerMinute    = 10 // per source
	MaxSources                = 256
	MaxDevices                = 1024

	Window     = time.Minute
	FailWindow = time.Hour
)

// Attempt says where a sign-in comes from. The zero value is a sign-in on the
// loopback listener without a device cookie (L3).
type Attempt struct {
	// Device is the raw value of the device cookie, or "". Only a value whose
	// MAC verifies puts the attempt in L1.
	Device string
	// Trust is the raw value of the cookie of a trusted browser, or "" (ADR
	// 0024 T12). It only spares the code after a right password.
	Trust string
	// Remote is the remote address of the connection on a LAN listener. It is
	// never taken from a header. Invalid means the loopback listener.
	Remote netip.Addr
}

// sourceKey is the unit of L2 and L5: an IPv4 address, or the /64 of an IPv6
// address (an IPv4-mapped address counts as IPv4).
func sourceKey(a netip.Addr) string {
	a = a.WithZone("").Unmap()
	if a.Is4() {
		return a.String()
	}
	return netip.PrefixFrom(a, 64).Masked().String()
}

type laneID int

const (
	laneKnown laneID = iota
	laneUnknown
	laneLoopback
	laneSetup
)

// ring remembers the last n times of an event; the n-th oldest decides when
// the next one may happen.
type ring struct {
	t    []time.Time
	next int
}

func newRing(n int) *ring { return &ring{t: make([]time.Time, n)} }

// wait is how long until one more event fits into window.
func (r *ring) wait(now time.Time, window time.Duration) time.Duration {
	if old := r.t[r.next]; !old.IsZero() && now.Sub(old) < window {
		return window - now.Sub(old)
	}
	return 0
}

func (r *ring) add(now time.Time) {
	r.t[r.next] = now
	r.next = (r.next + 1) % len(r.t)
}

// bucket is the state of one source, cookie or session.
type bucket struct {
	failures     int
	blockedUntil time.Time
	touched      time.Time
	rate         *ring // nil: no attempt rate
}

func (b *bucket) blocked(now time.Time) time.Duration {
	if now.Before(b.blockedUntil) {
		return b.blockedUntil.Sub(now)
	}
	return 0
}

func (b *bucket) fail(now time.Time, max time.Duration) {
	if b.failures < 64 {
		b.failures++
	}
	if b.failures >= FailuresBeforeBackoff {
		b.blockedUntil = now.Add(backoff(b.failures, max))
	}
}

func (b *bucket) reset() {
	b.failures = 0
	b.blockedUntil = time.Time{}
}

// backoff is the wait after the n-th consecutive failure (n >= 5).
func backoff(n int, max time.Duration) time.Duration {
	d := BackoffStart
	for i := FailuresBeforeBackoff; i < n && d < max; i++ {
		d *= 2
	}
	return min(d, max)
}

// lanes is the state of L1, L2, L3 and L5.
type lanes struct {
	clock clock.Clock

	mu          sync.Mutex
	known       map[string]*bucket // L1, by device id
	unknown     map[string]*bucket // L2, by source key
	unknownRate *ring              // all of L2
	unknownFail *ring              // failures of all of L2
	loopback    bucket             // L3
	setup       map[string]*ring   // L5, by source key
	setupTouch  map[string]time.Time
}

func newLanes(c clock.Clock) *lanes {
	return &lanes{
		clock: c, known: map[string]*bucket{}, unknown: map[string]*bucket{},
		unknownRate: newRing(UnknownAttemptsPerMinute), unknownFail: newRing(UnknownFailuresPerHour),
		loopback: bucket{rate: newRing(LoopbackAttemptsPerMinute)},
		setup:    map[string]*ring{}, setupTouch: map[string]time.Time{},
	}
}

// ticket remembers which lane an admitted attempt is in, so its result is
// booked there.
type ticket struct {
	lane laneID
	key  string
}

// priority is the place of the lane in the waiting order for the one hash
// (ADR 0012 N6): L4, L1, L3, L2. The setup comes last; it hashes once.
func (t ticket) priority() int {
	switch t.lane {
	case laneKnown:
		return prioKnown
	case laneLoopback:
		return prioLoopback
	case laneUnknown:
		return prioUnknown
	}
	return prioSetup
}

// admit picks the lane of a sign-in and counts the attempt. device is the id
// of a verified device cookie, or "". A refused attempt changes nothing.
func (l *lanes) admit(att Attempt, device string) (ticket, time.Duration) {
	now := l.clock.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if device != "" {
		b := l.known[device]
		if b == nil || b.failures < DeviceFailuresFallback {
			if b == nil {
				b = &bucket{rate: newRing(KnownAttemptsPerMinute)}
			}
			if w := max(b.blocked(now), b.rate.wait(now, Window)); w > 0 {
				return ticket{}, w
			}
			b.rate.add(now)
			b.touched = now
			l.known[device] = b
			l.trim(l.known, MaxDevices, now)
			return ticket{laneKnown, device}, 0
		}
	}
	if !att.Remote.IsValid() {
		b := &l.loopback
		if w := max(b.blocked(now), b.rate.wait(now, Window)); w > 0 {
			return ticket{}, w
		}
		b.rate.add(now)
		return ticket{lane: laneLoopback}, 0
	}
	key := sourceKey(att.Remote)
	b := l.unknown[key]
	var w time.Duration
	if b != nil {
		w = b.blocked(now)
	}
	w = max(w, l.unknownRate.wait(now, Window), l.unknownFail.wait(now, FailWindow))
	if w > 0 {
		return ticket{}, w
	}
	l.unknownRate.add(now)
	return ticket{laneUnknown, key}, 0
}

// failure books a failed attempt in its lane.
func (l *lanes) failure(t ticket) {
	now := l.clock.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	switch t.lane {
	case laneKnown:
		if b := l.known[t.key]; b != nil {
			b.fail(now, BackoffMax)
			b.touched = now
		}
	case laneLoopback:
		l.loopback.fail(now, BackoffMax)
	case laneUnknown:
		b := l.unknown[t.key]
		if b == nil {
			b = &bucket{}
			l.unknown[t.key] = b
		}
		b.fail(now, BackoffMax)
		b.touched = now
		l.unknownFail.add(now)
		l.trim(l.unknown, MaxSources, now)
	}
}

// success resets the consecutive failures of the lane's source.
func (l *lanes) success(t ticket) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch t.lane {
	case laneKnown:
		if b := l.known[t.key]; b != nil {
			b.reset()
		}
	case laneLoopback:
		l.loopback.reset()
	case laneUnknown:
		delete(l.unknown, t.key)
	}
}

// trim keeps a map at its bound by dropping the entry that was touched
// longest ago.
func (l *lanes) trim(m map[string]*bucket, limit int, now time.Time) {
	for len(m) > limit {
		var oldest string
		var at time.Time
		for k, b := range m {
			if at.IsZero() || b.touched.Before(at) {
				oldest, at = k, b.touched
			}
		}
		delete(m, oldest)
	}
}

// admitSetup counts a setup attempt of a source (L5): 10 per minute, no
// backoff. The token is compared after this, before any hash.
func (l *lanes) admitSetup(att Attempt) time.Duration {
	now := l.clock.Now()
	key := "loopback"
	if att.Remote.IsValid() {
		key = sourceKey(att.Remote)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.setup[key]
	if r == nil {
		r = newRing(SetupAttemptsPerMinute)
	}
	if w := r.wait(now, Window); w > 0 {
		return w
	}
	r.add(now)
	l.setup[key] = r
	l.setupTouch[key] = now
	for len(l.setup) > MaxSources {
		var oldest string
		var at time.Time
		for k, t := range l.setupTouch {
			if at.IsZero() || t.Before(at) {
				oldest, at = k, t
			}
		}
		delete(l.setup, oldest)
		delete(l.setupTouch, oldest)
	}
	return 0
}

// forgetDevices drops the state of every device cookie (new key).
func (l *lanes) forgetDevices() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.known = map[string]*bucket{}
}

// ---- L4: the signed-in lane ----------------------------------------------

// sessionLane is the state of L4 for one session. No other lane touches it.
type sessionLane struct {
	mu sync.Mutex
	b  bucket
}

// SessionAllow reports how long the session must wait before its next password
// check, or 0.
func (m *Manager) SessionAllow(s *Session) time.Duration {
	s.lane.mu.Lock()
	defer s.lane.mu.Unlock()
	return s.lane.b.blocked(m.clock.Now())
}

// SessionFailed books a wrong password of a signed-in session. It reports
// true when this was the SessionFailuresEnd-th in a row and the session has
// ended.
func (m *Manager) SessionFailed(s *Session) (ended bool) {
	s.lane.mu.Lock()
	s.lane.b.fail(m.clock.Now(), SessionBackoffMax)
	ended = s.lane.b.failures >= SessionFailuresEnd
	s.lane.mu.Unlock()
	if ended {
		m.sessions.End(s)
	}
	return ended
}

// SessionOK resets the failures of the session.
func (m *Manager) SessionOK(s *Session) {
	s.lane.mu.Lock()
	s.lane.b.reset()
	s.lane.mu.Unlock()
}
