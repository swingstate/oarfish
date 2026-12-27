package server

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/tlscert"
)

// ---- the gate ----------------------------------------------------------------

func addr(s string) netip.Addr { return netip.MustParseAddr(s) }

func TestGateTotalAndPerSource(t *testing.T) {
	g := NewGate(DefaultGateLimits)
	var releases []func()
	// 16 per source.
	for i := 0; i < 16; i++ {
		r, ok := g.AdmitLAN(addr("192.168.0.20"))
		if !ok {
			t.Fatalf("connection %d of one source refused", i+1)
		}
		releases = append(releases, r)
	}
	if _, ok := g.AdmitLAN(addr("192.168.0.20")); ok {
		t.Fatal("the 17th connection of one source was taken")
	}
	// Another source is not affected by it.
	r, ok := g.AdmitLAN(addr("192.168.0.21"))
	if !ok {
		t.Fatal("another source was refused because of the first")
	}
	releases = append(releases, r)
	// 64 in all: 16 + 16 + 16 + 16 = 64, then the next source is refused.
	for _, src := range []string{"192.168.0.21", "192.168.0.22", "192.168.0.23"} {
		for len(releases) < 64 {
			r, ok := g.AdmitLAN(addr(src))
			if !ok {
				break
			}
			releases = append(releases, r)
		}
	}
	if len(releases) != 64 {
		t.Fatalf("%d connections taken, want 64", len(releases))
	}
	if _, ok := g.AdmitLAN(addr("192.168.0.99")); ok {
		t.Fatal("the 65th connection was taken")
	}
	// Closing one gives its place back, once only.
	releases[0]()
	releases[0]()
	if _, ok := g.AdmitLAN(addr("192.168.0.99")); !ok {
		t.Fatal("a closed connection did not give its place back")
	}
	if _, ok := g.AdmitLAN(addr("192.168.0.99")); ok {
		t.Fatal("a release was counted twice")
	}
}

func TestGateForeignSourceRefused(t *testing.T) {
	g := NewGate(DefaultGateLimits)
	for _, s := range []string{"203.0.113.9", "8.8.8.8", "2001:db8::1", "169.254.1.1", "fe80::1", "0.0.0.0", "172.32.0.1"} {
		if _, ok := g.AdmitLAN(addr(s)); ok {
			t.Errorf("source %s taken", s)
		}
	}
	for _, s := range []string{"10.1.2.3", "172.16.0.1", "192.168.5.5", "fd00:db8::9", "::ffff:192.168.5.6"} {
		r, ok := g.AdmitLAN(addr(s))
		if !ok {
			t.Errorf("private source %s refused", s)
			continue
		}
		r()
	}
}

// ADR 0012 N7 item 7: a connection from an own address counts against the
// loopback reserve, so a flood from the LAN cannot fail the helper's probe.
func TestGateReserve(t *testing.T) {
	g := NewGate(DefaultGateLimits)
	g.SetOwn([]netip.Addr{addr("192.168.0.7"), addr("fd00:db8::7")})

	// Fill the whole LAN side.
	var lan []func()
	for i := 0; len(lan) < 64; i++ {
		r, ok := g.AdmitLAN(addr("192.168.1." + itoaT(1+i/16)))
		if !ok {
			t.Fatalf("filling the LAN bounds failed at %d", len(lan))
		}
		lan = append(lan, r)
	}
	if _, ok := g.AdmitLAN(addr("192.168.2.1")); ok {
		t.Fatal("LAN bounds not full")
	}
	// The probe still gets through: from an own address and on loopback.
	for _, src := range []string{"192.168.0.7", "fd00:db8::7", "127.0.0.1", "::1"} {
		r, ok := g.AdmitLAN(addr(src))
		if !ok {
			t.Fatalf("a connection from the own address %s was refused although the reserve is free", src)
		}
		r()
	}
	if r, ok := g.AdmitLoopback(); !ok {
		t.Fatal("the loopback listener was refused with a full LAN side")
	} else {
		r()
	}

	// 32 in the reserve in all, loopback and own addresses together.
	var res []func()
	for i := 0; i < 32; i++ {
		var r func()
		var ok bool
		if i%2 == 0 {
			r, ok = g.AdmitLoopback()
		} else {
			r, ok = g.AdmitLAN(addr("192.168.0.7"))
		}
		if !ok {
			t.Fatalf("reserve place %d refused", i+1)
		}
		res = append(res, r)
	}
	if _, ok := g.AdmitLoopback(); ok {
		t.Fatal("33rd connection of the reserve taken")
	}
	if _, ok := g.AdmitLAN(addr("192.168.0.7")); ok {
		t.Fatal("an own address got past the reserve into the LAN bounds")
	}
	res[0]()
	if _, ok := g.AdmitLoopback(); !ok {
		t.Fatal("the reserve did not give a place back")
	}
}

func itoaT(n int) string { return string(rune('0' + n)) }

func TestGateHandshakePlaces(t *testing.T) {
	g := NewGate(DefaultGateLimits)
	var rs []func()
	for i := 0; i < 4; i++ {
		r, ok := g.tryHandshake()
		if !ok {
			t.Fatalf("handshake place %d refused", i+1)
		}
		rs = append(rs, r)
	}
	if _, ok := g.tryHandshake(); ok {
		t.Fatal("the fifth handshake was taken")
	}
	rs[0]()
	if _, ok := g.tryHandshake(); !ok {
		t.Fatal("a finished handshake did not give its place back")
	}
}

// ---- the TLS listener --------------------------------------------------------

// fakeListener hands out the connections a test pushes, with a chosen source.
type fakeListener struct {
	ch     chan net.Conn
	once   sync.Once
	closed chan struct{}
}

func newFakeListener() *fakeListener {
	return &fakeListener{ch: make(chan net.Conn, 128), closed: make(chan struct{})}
}

func (l *fakeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *fakeListener) Close() error { l.once.Do(func() { close(l.closed) }); return nil }
func (l *fakeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("192.168.0.7"), Port: 8484}
}

// from queues a connection from src and returns the client end.
func (l *fakeListener) from(src string) net.Conn {
	c, s := net.Pipe()
	l.ch <- &sourceConn{Conn: s, src: &net.TCPAddr{IP: net.ParseIP(src), Port: 40000}}
	return c
}

type sourceConn struct {
	net.Conn
	src net.Addr
}

func (c *sourceConn) RemoteAddr() net.Addr { return c.src }
func (c *sourceConn) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("192.168.0.7"), Port: 8484}
}

func testCerts(t *testing.T) *tlscert.Manager {
	t.Helper()
	m, err := tlscert.Open(tlscert.Config{Dir: t.TempDir() + "/tls", Floor: time.Now().Add(-24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Check(tlscert.Names{Host: lanLabel, Addrs: []netip.Addr{addr(lanV4)}}); err != nil {
		t.Fatal(err)
	}
	return m
}

// closedBeforeTLS reports whether the client end sees the connection end
// without the server having read or written a byte.
func closedWithin(c net.Conn, d time.Duration) bool {
	_ = c.SetReadDeadline(time.Now().Add(d))
	_, err := c.Read(make([]byte, 1))
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe)
}

func TestTLSListenerForeignSourceClosedBeforeTLS(t *testing.T) {
	fl := newFakeListener()
	ln := TLSListener(fl, testCerts(t).TLSConfig(), NewGate(DefaultGateLimits))
	defer ln.Close()
	for _, src := range []string{"203.0.113.9", "2001:db8::1", "8.8.8.8"} {
		c := fl.from(src)
		if !closedWithin(c, time.Second) {
			t.Errorf("a connection from %s was not closed at once", src)
		}
		c.Close()
	}
	// A private source is not: it waits for its ClientHello.
	c := fl.from("192.168.0.50")
	if closedWithin(c, 200*time.Millisecond) {
		t.Error("a private source was closed")
	}
	c.Close()
}

func TestTLSListenerPerSourceBound(t *testing.T) {
	lim := DefaultGateLimits
	lim.Handshakes = 100
	fl := newFakeListener()
	ln := TLSListener(fl, testCerts(t).TLSConfig(), NewGate(lim))
	defer ln.Close()
	var held []net.Conn
	for i := 0; i < 16; i++ {
		held = append(held, fl.from("192.168.0.60"))
	}
	for _, c := range held {
		if closedWithin(c, 20*time.Millisecond) {
			t.Fatal("one of the first 16 connections of a source was closed")
		}
	}
	extra := fl.from("192.168.0.60")
	if !closedWithin(extra, time.Second) {
		t.Fatal("the 17th connection of one source was not closed before TLS")
	}
	if other := fl.from("192.168.0.61"); closedWithin(other, 50*time.Millisecond) {
		t.Fatal("another source was closed")
	}
	for _, c := range held {
		c.Close()
	}
}

func TestTLSListenerHandshakeLimits(t *testing.T) {
	lim := DefaultGateLimits
	lim.Handshakes = 4
	lim.HandshakeTimeout = 300 * time.Millisecond
	fl := newFakeListener()
	g := NewGate(lim)
	ln := TLSListener(fl, testCerts(t).TLSConfig(), g)
	defer ln.Close()

	// Four silent clients hold the four handshake places.
	var silent []net.Conn
	for i := 0; i < 4; i++ {
		silent = append(silent, fl.from("192.168.0."+itoaT(70+i%3)+"0"))
	}
	time.Sleep(50 * time.Millisecond)
	fifth := fl.from("192.168.0.80")
	if !closedWithin(fifth, time.Second) {
		t.Fatal("a fifth handshake at a time was not closed")
	}
	// The slow ones are closed after the handshake time.
	for i, c := range silent {
		if !closedWithin(c, 2*time.Second) {
			t.Fatalf("silent client %d was not closed after the handshake time", i)
		}
	}
	// The places are free again.
	c := fl.from("192.168.0.81")
	if closedWithin(c, 50*time.Millisecond) {
		t.Fatal("a place was not given back after the handshake time")
	}
	c.Close()
}

// ADR 0012 N7 item 7: LAN clients that hang in their handshake hold all the
// handshake places, and the helper's probe from an own address still gets TLS.
func TestOwnAddressHandshakeWithFullPlaces(t *testing.T) {
	lim := DefaultGateLimits
	lim.HandshakeTimeout = 30 * time.Second // the silent clients stay for the whole test
	fl := newFakeListener()
	g := NewGate(lim)
	g.SetOwn([]netip.Addr{addr("192.168.0.7")})
	ln := TLSListener(fl, testCerts(t).TLSConfig(), g)
	defer ln.Close()

	for i := 0; i < lim.Handshakes; i++ {
		c := fl.from("192.168.0.7" + itoaT(i))
		defer c.Close()
	}
	extra := fl.from("192.168.0.80")
	defer extra.Close()
	if !closedWithin(extra, 2*time.Second) {
		t.Fatal("the handshake places are not full")
	}

	for _, src := range []string{"192.168.0.7", "127.0.0.1"} {
		c := fl.from(src)
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		tc := tls.Client(c, &tls.Config{InsecureSkipVerify: true})
		accepted := make(chan net.Conn, 1)
		go func() {
			if s, err := ln.Accept(); err == nil {
				accepted <- s
			}
		}()
		if err := tc.Handshake(); err != nil {
			t.Fatalf("no TLS from the own address %s while LAN handshakes hang: %v", src, err)
		}
		select {
		case s := <-accepted:
			defer s.Close()
		case <-time.After(5 * time.Second):
			t.Fatalf("the connection from %s was not returned", src)
		}
	}
}

// ADR 0012 A11: GET and HEAD over plain HTTP are sent to the same address with
// https://; everything else gets the one fixed line. Neither carries a cookie
// or device data.
func TestTLSListenerPlainHTTP(t *testing.T) {
	fl := newFakeListener()
	ln := TLSListener(fl, testCerts(t).TLSConfig(), NewGate(DefaultGateLimits))
	defer ln.Close()
	answer := func(first string) string {
		c := fl.from("192.168.0.90")
		defer c.Close()
		go func() { _, _ = c.Write([]byte(first)) }()
		_ = c.SetReadDeadline(time.Now().Add(6 * time.Second))
		got, _ := io.ReadAll(c)
		low := strings.ToLower(string(got))
		for _, bad := range []string{"set-cookie", "oarfish_session", "version", "pid:"} {
			if strings.Contains(low, bad) {
				t.Errorf("the answer to plain HTTP contains %q: %q", bad, got)
			}
		}
		return string(got)
	}

	redirected := []struct{ method, target, host, want string }{
		{"GET", "/", "192.168.0.7:8484", "https://192.168.0.7:8484/"},
		{"GET", "/a/b%20c?x=1&y=2", "oarfish.local:8484", "https://oarfish.local:8484/a/b%20c?x=1&y=2"},
		{"HEAD", "/", "My-Pi.local:8484", "https://my-pi.local:8484/"},
		{"GET", "//example.org/", "192.168.0.7:8484", "https://192.168.0.7:8484//example.org/"},
		// A request longer than what the handshake reads at once.
		{"GET", "/" + strings.Repeat("a", 4000), "192.168.0.7:8484", "https://192.168.0.7:8484/" + strings.Repeat("a", 4000)},
	}
	for _, r := range redirected {
		got := answer(r.method + " " + r.target + " HTTP/1.1\r\nHost: " + r.host + "\r\n\r\n")
		if !strings.HasPrefix(got, "HTTP/1.1 307 Temporary Redirect\r\n") || !strings.Contains(got, "\r\nLocation: "+r.want+"\r\n") {
			t.Errorf("%s %.40s for %s: answer %.200q", r.method, r.target, r.host, got)
		}
	}

	for _, first := range []string{
		"GET / HTTP/1.1\r\nHost: example.org:8484\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: a.b.local:8484\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: 192.168.0.8:8484\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: 192.168.0.7:80\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: user@evil.local:8484\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: oarfish.local\r\n\r\n",
		"HEAD / HTTP/1.1\r\n\r\n",
		"POST /api/v1/session HTTP/1.1\r\nHost: 192.168.0.7:8484\r\n\r\n",
		"OPTIONS * HTTP/1.1\r\nHost: 192.168.0.7:8484\r\n\r\n",
		// Never finished, and longer than the limit.
		"GET / HTTP/1.1\r\nHost: 192.168.0.7:8484\r\n",
		"GET / HTTP/1.1\r\nHost: 192.168.0.7:8484\r\nX: " + strings.Repeat("a", plainHTTPHeadLimit) + "\r\n\r\n",
	} {
		if got := answer(first); got != plainHTTPAnswer {
			t.Errorf("%.60q: answer %.200q", first, got)
		}
	}

	// Garbage that is neither TLS nor HTTP gets no answer.
	if got := answer("\x00\x01\x02\x03\x04\x05\x06\x07"); got != "" {
		t.Errorf("garbage got an answer: %q", got)
	}
}

// ADR 0012 A11: the certificate of the own authority, and nothing else, is
// served over plain HTTP.
func TestTLSListenerPlainHTTPAuthority(t *testing.T) {
	fl := newFakeListener()
	gate := NewGate(DefaultGateLimits)
	var der []byte
	gate.ServeAuthority(func() []byte { return der })
	ln := TLSListener(fl, testCerts(t).TLSConfig(), gate)
	defer ln.Close()
	answer := func(method, path, host string) string {
		c := fl.from("192.168.0.90")
		defer c.Close()
		go func() { _, _ = c.Write([]byte(method + " " + path + " HTTP/1.1\r\nHost: " + host + "\r\n\r\n")) }()
		_ = c.SetReadDeadline(time.Now().Add(6 * time.Second))
		got, _ := io.ReadAll(c)
		return string(got)
	}
	// Off: redirected like any other path, and https:// then says 404.
	if got := answer("GET", "/ca.crt", "192.168.0.7:8484"); !strings.HasPrefix(got, "HTTP/1.1 307 ") {
		t.Errorf("authority off: %q", got)
	}
	der = []byte("certificate")
	got := answer("GET", "/ca.crt", "oarfish.local:8484")
	if !strings.HasPrefix(got, "HTTP/1.1 200 OK\r\n") || !strings.Contains(got, "Content-Type: "+authorityType+"\r\n") || !strings.HasSuffix(got, "\r\n\r\ncertificate") {
		t.Errorf("GET /ca.crt: %q", got)
	}
	if got := answer("HEAD", "/ca.crt", "192.168.0.7:8484"); !strings.HasPrefix(got, "HTTP/1.1 200 OK\r\n") || !strings.HasSuffix(got, "\r\n\r\n") {
		t.Errorf("HEAD /ca.crt: %q", got)
	}
	if got := answer("GET", "/ca.crt", "example.org:8484"); got != plainHTTPAnswer {
		t.Errorf("foreign host: %q", got)
	}
	if got := answer("POST", "/ca.crt", "192.168.0.7:8484"); got != plainHTTPAnswer {
		t.Errorf("POST /ca.crt: %q", got)
	}
	if got := answer("GET", "/ca.crt/x", "192.168.0.7:8484"); !strings.HasPrefix(got, "HTTP/1.1 307 ") {
		t.Errorf("another path: %q", got)
	}
}

// A complete handshake yields a *tls.Conn, TLS 1.3, HTTP/1.1.
func TestTLSListenerServesTLS13Only(t *testing.T) {
	fl := newFakeListener()
	certs := testCerts(t)
	ln := TLSListener(fl, certs.TLSConfig(), NewGate(DefaultGateLimits))
	defer ln.Close()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			http.Error(w, "no TLS", 500)
			return
		}
		_, _ = io.WriteString(w, "ok")
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	c := fl.from("192.168.0.100")
	tc := tls.Client(c, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"}})
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	if st := tc.ConnectionState(); st.Version != tls.VersionTLS13 || st.NegotiatedProtocol != "http/1.1" {
		t.Fatalf("state %+v", st)
	}
	_, _ = io.WriteString(tc, "GET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	got, _ := io.ReadAll(tc)
	if !strings.HasSuffix(string(got), "ok") {
		t.Fatalf("answer %q", got)
	}

	old := fl.from("192.168.0.101")
	tc12 := tls.Client(old, &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12})
	if err := tc12.Handshake(); err == nil {
		t.Fatal("TLS 1.2 was accepted")
	}
}

// The loopback listener holds at most 32 connections.
func TestLoopbackListenerReserve(t *testing.T) {
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := NewGate(DefaultGateLimits)
	ln := GateLoopback(raw, g)
	defer ln.Close()
	accepted := make(chan net.Conn, 64)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	var clients []net.Conn
	for i := 0; i < 32; i++ {
		c, err := net.Dial("tcp", raw.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		clients = append(clients, c)
		<-accepted
	}
	extra, err := net.Dial("tcp", raw.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if !closedWithin(extra, 2*time.Second) && !errIsReset(extra) {
		t.Fatal("the 33rd loopback connection was not closed")
	}
	for _, c := range clients {
		c.Close()
	}
}

func errIsReset(c net.Conn) bool {
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	_, err := c.Read(make([]byte, 1))
	return err != nil && !strings.Contains(err.Error(), "timeout")
}
