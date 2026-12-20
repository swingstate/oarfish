package server

import (
	"crypto/tls"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/lanaddr"
)

// GateLimits are the bounds of ADR 0012 N7 item 7.
type GateLimits struct {
	// LANTotal is the number of open connections on all LAN listeners.
	LANTotal int
	// PerSource is the number of open connections of one source address.
	PerSource int
	// Handshakes is the number of TLS handshakes of LAN sources at a time. Own
	// addresses take none of these places; the Reserve bounds them.
	Handshakes int
	// HandshakeTimeout bounds one handshake.
	HandshakeTimeout time.Duration
	// Reserve is the number of open connections of the loopback listener,
	// together with those from an own address of the device. It is the helper's
	// check and the SSH tunnel, so a flood from the LAN cannot reach it.
	Reserve int
}

// DefaultGateLimits are the production values.
var DefaultGateLimits = GateLimits{LANTotal: 64, PerSource: 16, Handshakes: 4, HandshakeTimeout: 5 * time.Second, Reserve: 32}

// Gate decides which connections are taken before any TLS or HTTP is done. It
// is shared by the loopback listener and every LAN listener.
type Gate struct {
	lim GateLimits
	// allowSource says whether the source of a connection to a LAN listener is
	// in the private ranges of ADR 0012 N1 rule 2; allowTailnet whether the
	// source of a connection to a tailnet listener is in a tailnet range (ADR
	// 0012 A6 T-2). Tests replace them.
	allowSource  func(netip.Addr) bool
	allowTailnet func(netip.Addr) bool

	mu        sync.Mutex
	lan       int
	perSource map[netip.Addr]int
	reserve   int
	own       map[netip.Addr]bool

	handshakes chan struct{}
}

// NewGate returns a gate with the given limits.
func NewGate(lim GateLimits) *Gate {
	return &Gate{
		lim: lim, allowSource: lanaddr.IsPrivate, allowTailnet: lanaddr.IsTailnet,
		perSource: map[netip.Addr]int{}, own: map[netip.Addr]bool{},
		handshakes: make(chan struct{}, lim.Handshakes),
	}
}

// SetOwn replaces the set of the device's own addresses. A connection from one
// of them counts against the reserve and not against the LAN bounds.
func (g *Gate) SetOwn(addrs []netip.Addr) {
	own := make(map[netip.Addr]bool, len(addrs))
	for _, a := range addrs {
		own[a.Unmap()] = true
	}
	g.mu.Lock()
	g.own = own
	g.mu.Unlock()
}

// admitReserve takes one place of the reserve.
func (g *Gate) admitReserve() (func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.reserve >= g.lim.Reserve {
		return nil, false
	}
	g.reserve++
	return onceFunc(func() {
		g.mu.Lock()
		g.reserve--
		g.mu.Unlock()
	}), true
}

// AdmitLoopback is for a connection to the loopback listener.
func (g *Gate) AdmitLoopback() (release func(), ok bool) { return g.admitReserve() }

// AdmitLAN is for a connection to a LAN listener from src. A source that is an
// own address of the device (or loopback) counts against the reserve. Any
// other source must be private (a router that forwards the port is the common
// case this refuses, TL6) and must be within the total and the per-source bound.
func (g *Gate) AdmitLAN(src netip.Addr) (release func(), ok bool) {
	release, _, ok = g.admitLAN(src, false)
	return release, ok
}

// admitLAN is AdmitLAN and also says whether the source counted as the device's
// own, decided once so that the reserve and the handshake rule agree. For a
// tailnet listener the source must be in a tailnet range instead; it shares
// the bounds of the LAN (ADR 0012 A6 T-4).
func (g *Gate) admitLAN(src netip.Addr, tailnet bool) (release func(), own, ok bool) {
	src = src.Unmap()
	g.mu.Lock()
	own = src.IsLoopback() || g.own[src]
	g.mu.Unlock()
	if own {
		release, ok = g.admitReserve()
		return release, true, ok
	}
	allow := g.allowSource
	if tailnet {
		allow = g.allowTailnet
	}
	if !allow(src) {
		return nil, false, false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.lan >= g.lim.LANTotal || g.perSource[src] >= g.lim.PerSource {
		return nil, false, false
	}
	g.lan++
	g.perSource[src]++
	return onceFunc(func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.lan--
		if g.perSource[src]--; g.perSource[src] <= 0 {
			delete(g.perSource, src)
		}
	}), false, true
}

// tryHandshake takes one of the handshake places without waiting.
func (g *Gate) tryHandshake() (release func(), ok bool) {
	select {
	case g.handshakes <- struct{}{}:
		return onceFunc(func() { <-g.handshakes }), true
	default:
		return nil, false
	}
}

func onceFunc(f func()) func() {
	var once sync.Once
	return func() { once.Do(f) }
}

// sourceOf is the address a connection comes from.
func sourceOf(c net.Conn) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil {
		return netip.Addr{}, false
	}
	return ap.Addr().Unmap(), true
}

// gatedConn gives its place back when it is closed.
type gatedConn struct {
	net.Conn
	release func()
}

func (c *gatedConn) Close() error {
	err := c.Conn.Close()
	c.release()
	return err
}

// ---- loopback ----------------------------------------------------------------

// GateLoopback wraps the loopback listener: at most Reserve connections are
// open, the rest is closed at once.
func GateLoopback(ln net.Listener, g *Gate) net.Listener {
	return &loopbackListener{Listener: ln, g: g}
}

type loopbackListener struct {
	net.Listener
	g *Gate
}

func (l *loopbackListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		release, ok := l.g.AdmitLoopback()
		if !ok {
			_ = c.Close()
			continue
		}
		return &gatedConn{Conn: c, release: release}, nil
	}
}

// ---- LAN: bounds, handshake, plain HTTP --------------------------------------

// plainHTTPAnswer is the whole answer to plain HTTP sent to an HTTPS port
// (ADR 0012 N1): one fixed line, no cookie, no redirect, no device data.
const plainHTTPBody = "Oarfish answers only on https://. Open this address with https:// instead of http://.\n"

var plainHTTPAnswer = "HTTP/1.1 400 Bad Request\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"Connection: close\r\n" +
	"Content-Length: " + strconv.Itoa(len(plainHTTPBody)) + "\r\n" +
	"\r\n" + plainHTTPBody

// looksLikeHTTP is the test net/http uses for the first five bytes of a
// connection that is not TLS.
func looksLikeHTTP(hdr [5]byte) bool {
	switch string(hdr[:]) {
	case "GET /", "HEAD ", "POST ", "PUT /", "OPTIO":
		return true
	}
	return false
}

// TLSListener wraps the TCP listener of one LAN address. A connection is
// admitted by the gate, then its handshake is done here, with a place of its
// own and a time limit, so that a slow client holds neither Accept nor a place
// beyond 5 s. Only a connection with a finished handshake is returned, as a
// *tls.Conn (the HTTP server sets r.TLS from it). There is no way to get a
// connection from this listener without TLS: ORB-SEC-011.
func TLSListener(ln net.Listener, cfg *tls.Config, g *Gate) net.Listener {
	return newTLSListener(ln, cfg, g, false)
}

// TailnetTLSListener is TLSListener for a tailnet address (ADR 0012 A6 T-2): a
// connection whose source is not in a tailnet range, or an own address of the
// device, is closed before TLS.
func TailnetTLSListener(ln net.Listener, cfg *tls.Config, g *Gate) net.Listener {
	return newTLSListener(ln, cfg, g, true)
}

func newTLSListener(ln net.Listener, cfg *tls.Config, g *Gate, tailnet bool) net.Listener {
	l := &tlsListener{Listener: ln, cfg: cfg, g: g, tailnet: tailnet, ready: make(chan net.Conn), done: make(chan struct{})}
	go l.acceptLoop()
	return l
}

type tlsListener struct {
	net.Listener
	cfg     *tls.Config
	g       *Gate
	tailnet bool
	ready   chan net.Conn
	done    chan struct{}
	once    sync.Once
	errMu   sync.Mutex
	err     error
}

func (l *tlsListener) acceptLoop() {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			l.errMu.Lock()
			l.err = err
			l.errMu.Unlock()
			l.once.Do(func() { close(l.done) })
			return
		}
		src, ok := sourceOf(c)
		if !ok {
			_ = c.Close()
			continue
		}
		release, own, ok := l.g.admitLAN(src, l.tailnet)
		if !ok {
			_ = c.Close() // before TLS: the bound is full or the source is foreign
			continue
		}
		// A flood from the LAN can hold every handshake place, so a connection
		// from an own address (the helper's probe) does not compete for one.
		hsRelease := func() {}
		if !own {
			if hsRelease, ok = l.g.tryHandshake(); !ok {
				_ = c.Close()
				release()
				continue
			}
		}
		raw := &gatedConn{Conn: c, release: release}
		go l.handshake(raw, hsRelease)
	}
}

func (l *tlsListener) handshake(raw *gatedConn, hsRelease func()) {
	_ = raw.SetDeadline(time.Now().Add(l.g.lim.HandshakeTimeout))
	tc := tls.Server(raw, l.cfg)
	err := tc.Handshake()
	hsRelease()
	if err != nil {
		var rhe tls.RecordHeaderError
		if errors.As(err, &rhe) && rhe.Conn != nil && looksLikeHTTP(rhe.RecordHeader) {
			_ = raw.SetWriteDeadline(time.Now().Add(2 * time.Second))
			_, _ = raw.Write([]byte(plainHTTPAnswer))
		}
		_ = raw.Close()
		return
	}
	_ = raw.SetDeadline(time.Time{})
	select {
	case l.ready <- tc:
	case <-l.done:
		_ = tc.Close()
	}
}

// Accept returns the next connection whose handshake is done.
func (l *tlsListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ready:
		return c, nil
	case <-l.done:
		l.errMu.Lock()
		defer l.errMu.Unlock()
		if l.err == nil {
			return nil, net.ErrClosed
		}
		return nil, l.err
	}
}

// Close stops accepting and closes the connections that are in a handshake.
func (l *tlsListener) Close() error {
	err := l.Listener.Close()
	l.once.Do(func() { close(l.done) })
	return err
}
