package server

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/lanaddr"
	"github.com/swingstate/oarfish/backend/internal/tlscert"
)

// fakeAddrs is an address source the test changes.
type fakeAddrs struct {
	mu   sync.Mutex
	snap lanaddr.Snapshot
}

func (f *fakeAddrs) Read() lanaddr.Snapshot { f.mu.Lock(); defer f.mu.Unlock(); return f.snap }
func (f *fakeAddrs) set(host string, lan ...string) {
	var addrs []netip.Addr
	for _, a := range lan {
		addrs = append(addrs, netip.MustParseAddr(a))
	}
	f.mu.Lock()
	f.snap = lanaddr.Snapshot{Hostname: host, LAN: addrs, Own: addrs}
	f.mu.Unlock()
}

// binder is a Listen that records what it was asked for and hands out sockets on
// loopback, so that no test binds a real LAN address.
type binder struct {
	mu    sync.Mutex
	asked []string
	real  map[string]string // asked address -> loopback address
}

func (b *binder) Listen(network, address string) (net.Listener, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = append(b.asked, network+" "+address)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	if b.real == nil {
		b.real = map[string]string{}
	}
	b.real[address] = ln.Addr().String()
	return ln, nil
}
func (b *binder) askedList() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.asked...)
}
func (b *binder) at(address string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.real[address]
}

type lanRig struct {
	lan   *LAN
	addrs *fakeAddrs
	bind  *binder
	certs *tlscert.Manager
	gate  *Gate
	auth  *testAuth
}

func newLANRig(t *testing.T, certs CertSource) *lanRig {
	t.Helper()
	a := newTestAuth(t, clock.System())
	l, err := audit.Open(a.stateDir, clock.System(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &lanRig{addrs: &fakeAddrs{}, bind: &binder{}, gate: NewGate(DefaultGateLimits), auth: a}
	var cs CertSource = certs
	if cs == nil {
		r.certs, err = tlscert.Open(tlscert.Config{Dir: t.TempDir() + "/tls", Floor: time.Now().Add(-24 * time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		cs = r.certs
	}
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Oarfish</title>")}}
	var lan *LAN
	h := NewHandler(assets, WithAuth(a.m), WithAudit(l), WithDevice(fakeDevice{id: "generic"}), WithLAN(func() LANStatus { return lan.Status() }))
	lan = NewLAN(LANConfig{Addrs: r.addrs, Certs: cs, Handler: h, Gate: r.gate, Listen: r.bind.Listen})
	r.lan = lan
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = lan.Shutdown(ctx)
	})
	return r
}

// get fetches path over TLS from the listener that was asked for `address`,
// with the Host header a browser would send.
func (r *lanRig) get(t *testing.T, address, host, path string) (*http.Response, string, error) {
	t.Helper()
	real := r.bind.at(address)
	if real == "" {
		return nil, "", fmt.Errorf("no listener for %s", address)
	}
	c, err := tls.Dial("tcp", real, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		return nil, "", err
	}
	defer c.Close()
	req, _ := http.NewRequest("GET", "https://"+host+path, nil)
	req.Host = host
	req.Header.Set("Connection", "close")
	if err := req.Write(c); err != nil {
		return nil, "", err
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	resp, err := http.ReadResponse(bufioReader(c), req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b), nil
}

func TestLANFollowsTheAddresses(t *testing.T) {
	r := newLANRig(t, nil)
	r.addrs.set(lanLabel, "192.168.0.7")
	r.lan.Sync()
	if st := r.lan.Status(); len(st.Addresses) != 1 || st.Addresses[0] != "192.168.0.7" {
		t.Fatalf("status = %+v", st)
	}
	if resp, _, err := r.get(t, "192.168.0.7:8484", "192.168.0.7:8484", "/healthz"); err != nil || resp.StatusCode != 200 {
		t.Fatalf("listener of the first address: %v %v", resp, err)
	}

	// A second address, one IPv6: a listener opens for each new one.
	r.addrs.set(lanLabel, "192.168.0.7", "10.0.0.5", "fd00:db8::7")
	r.lan.Sync()
	if got := strings.Join(r.lan.Status().Addresses, " "); got != "10.0.0.5 192.168.0.7 fd00:db8::7" {
		t.Fatalf("status = %q", got)
	}
	asked := strings.Join(r.bind.askedList(), "|")
	for _, want := range []string{"tcp4 192.168.0.7:8484", "tcp4 10.0.0.5:8484", "tcp6 [fd00:db8::7]:8484"} {
		if !strings.Contains(asked, want) {
			t.Errorf("never asked for %q; asked %q", want, asked)
		}
	}
	// Each listener answers for its own address only.
	if resp, _, _ := r.get(t, "10.0.0.5:8484", "10.0.0.5:8484", "/healthz"); resp == nil || resp.StatusCode != 200 {
		t.Fatal("listener of the second address does not answer")
	}
	if resp, _, _ := r.get(t, "10.0.0.5:8484", "192.168.0.7:8484", "/healthz"); resp == nil || resp.StatusCode != 403 {
		t.Fatalf("an address of another listener was accepted: %v", resp)
	}

	// The first address is gone: its listener closes, the others stay.
	real := r.bind.at("192.168.0.7:8484")
	r.addrs.set(lanLabel, "10.0.0.5", "fd00:db8::7")
	r.lan.Sync()
	if got := strings.Join(r.lan.Status().Addresses, " "); got != "10.0.0.5 fd00:db8::7" {
		t.Fatalf("status after the address left = %q", got)
	}
	if c, err := net.DialTimeout("tcp", real, time.Second); err == nil {
		c.Close()
		t.Fatal("the listener of a gone address still accepts")
	}
	if resp, _, _ := r.get(t, "10.0.0.5:8484", "10.0.0.5:8484", "/healthz"); resp == nil || resp.StatusCode != 200 {
		t.Fatal("a listener of a remaining address was closed")
	}
	// And it comes back with the address.
	r.addrs.set(lanLabel, "192.168.0.7", "10.0.0.5")
	r.lan.Sync()
	if resp, _, err := r.get(t, "192.168.0.7:8484", "192.168.0.7:8484", "/healthz"); err != nil || resp.StatusCode != 200 {
		t.Fatalf("listener did not come back: %v %v", resp, err)
	}
}

// No public, link-local, loopback, unspecified or zoned address is ever bound,
// and there is no wildcard socket (ADR 0012 N1, ORB-SEC-010).
func TestLANNeverBindsAPublicOrWildcardAddress(t *testing.T) {
	r := newLANRig(t, nil)
	// Even if the reader were wrong, the supervisor checks again.
	r.addrs.set(lanLabel, "203.0.113.9", "8.8.8.8", "2001:db8::5", "fe80::1", "169.254.1.1", "127.0.0.1", "::1", "0.0.0.0", "::", "192.168.0.7")
	r.lan.Sync()
	asked := r.bind.askedList()
	if len(asked) != 1 || asked[0] != "tcp4 192.168.0.7:8484" {
		t.Fatalf("bound %q; only the private address may be bound", asked)
	}
	for _, a := range asked {
		host, _, _ := strings.Cut(strings.SplitN(a, " ", 2)[1], ":")
		if host == "" || host == "0.0.0.0" || strings.Contains(a, "[::]") || strings.Contains(a, " :") {
			t.Errorf("wildcard bind %q", a)
		}
	}
	if st := r.lan.Status(); len(st.Addresses) != 1 {
		t.Fatalf("status = %+v", st)
	}
}

// A LAN listener exists only with a loaded certificate (ORB-SEC-011).
type noCert struct{ checks int }

func (n *noCert) Check(tlscert.Names) (bool, error) { n.checks++; return false, io.ErrUnexpectedEOF }
func (*noCert) Loaded() bool                        { return false }
func (*noCert) TLSConfig() *tls.Config              { return &tls.Config{} }
func (*noCert) Fingerprints() (string, string)      { return "", "" }

func TestLANWithoutCertificateOpensNothing(t *testing.T) {
	nc := &noCert{}
	r := newLANRig(t, nc)
	r.addrs.set(lanLabel, "192.168.0.7", "10.0.0.5")
	r.lan.Sync()
	r.lan.Sync()
	if asked := r.bind.askedList(); len(asked) != 0 {
		t.Fatalf("bound %q without a certificate", asked)
	}
	if nc.checks == 0 || len(r.lan.Status().Addresses) != 0 {
		t.Fatalf("checks = %d, status = %+v", nc.checks, r.lan.Status())
	}
	// A direct call of the only socket-making function is refused as well.
	if _, err := r.lan.bind(lanKey{addr: netip.MustParseAddr("192.168.0.7")}, false); err == nil {
		t.Fatal("bind worked without a certificate")
	}
}

// The certificate carries the name and the addresses, and /healthz on
// loopback reports the fingerprint of the certificate that is in use.
func TestLANStatusAndCertificate(t *testing.T) {
	r := newLANRig(t, nil)
	r.addrs.set(lanLabel, "192.168.0.7")
	r.lan.Sync()
	c, err := tls.Dial("tcp", r.bind.at("192.168.0.7:8484"), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	leaf := c.ConnectionState().PeerCertificates[0]
	if len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != lanName || len(leaf.IPAddresses) != 1 || leaf.IPAddresses[0].String() != "192.168.0.7" {
		t.Fatalf("certificate names: %v %v", leaf.DNSNames, leaf.IPAddresses)
	}
	st := r.lan.Status()
	if st.CertSHA256 != tlscert.CertFingerprint(leaf.Raw) {
		t.Errorf("status fingerprint %s differs from the certificate in use", st.CertSHA256)
	}

	// A new address renews the certificate (after the 10-minute rule has no say
	// for a first renewal) and the status follows.
	r.addrs.set(lanLabel, "192.168.0.7", "10.0.0.5")
	r.lan.Sync()
	st2 := r.lan.Status()
	if st2.CertSHA256 == st.CertSHA256 || len(st2.Addresses) != 2 {
		t.Fatalf("the status did not follow the renewal: %+v", st2)
	}
	cert, _ := r.certs.Fingerprints()
	if cert != st2.CertSHA256 {
		t.Error("status and certificate manager disagree")
	}

	// The loopback /healthz carries the same member.
	rec := httpGetRecorder(r.lan.cfg.Handler, "/healthz")
	var h struct {
		LAN LANStatus `json:"lan"`
	}
	if err := json.Unmarshal(rec, &h); err != nil || h.LAN.CertSHA256 != st2.CertSHA256 {
		t.Fatalf("loopback healthz: %s (%v)", rec, err)
	}
}

// The host name is read with every pass and the Host check follows it.
func TestLANFollowsTheHostName(t *testing.T) {
	r := newLANRig(t, nil)
	r.addrs.set("first", "192.168.0.7")
	r.lan.Sync()
	if resp, _, _ := r.get(t, "192.168.0.7:8484", "first.local:8484", "/healthz"); resp == nil || resp.StatusCode != 200 {
		t.Fatal("name refused")
	}
	r.addrs.set("second", "192.168.0.7")
	r.lan.Sync()
	if resp, _, _ := r.get(t, "192.168.0.7:8484", "first.local:8484", "/healthz"); resp == nil || resp.StatusCode != 403 {
		t.Fatal("the old name still works")
	}
	if resp, _, _ := r.get(t, "192.168.0.7:8484", "second.local:8484", "/healthz"); resp == nil || resp.StatusCode != 200 {
		t.Fatal("the new name is refused")
	}
}

// First setup over a LAN listener, end to end: the token is the only way in.
func TestLANSetupEndToEnd(t *testing.T) {
	r := newLANRig(t, nil)
	r.addrs.set(lanLabel, "192.168.0.7")
	r.lan.Sync()
	resp, body, err := r.get(t, "192.168.0.7:8484", lanName+":8484", "/api/v1/session")
	if err != nil || resp.StatusCode != 200 || !strings.Contains(body, "setup_required") {
		t.Fatalf("session status: %v %s %v", resp, body, err)
	}
	resp, _, _ = r.get(t, "192.168.0.7:8484", lanName+":8484", "/api/v1/device")
	if resp.StatusCode != 401 {
		t.Fatalf("device in setup mode: %d", resp.StatusCode)
	}
}

// Plain HTTP on a real LAN listener gets the one fixed line.
func TestLANPlainHTTPOnTheHTTPSPort(t *testing.T) {
	r := newLANRig(t, nil)
	r.addrs.set(lanLabel, "192.168.0.7")
	r.lan.Sync()
	c, err := net.Dial("tcp", r.bind.at("192.168.0.7:8484"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "GET /api/v1/device HTTP/1.1\r\nHost: "+lanName+":8484\r\n\r\n")
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	got, _ := io.ReadAll(c)
	if string(got) != plainHTTPAnswer {
		t.Fatalf("answer %q", got)
	}
}

func TestLANRunStopsWithTheContext(t *testing.T) {
	r := newLANRig(t, nil)
	r.addrs.set(lanLabel, "192.168.0.7")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.lan.Run(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for len(r.lan.Status().Addresses) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(r.lan.Status().Addresses) != 1 {
		t.Fatal("Run did not open the listener")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func bufioReader(r io.Reader) *bufio.Reader { return bufio.NewReader(r) }

func httpGetRecorder(h http.Handler, path string) []byte {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", path, nil)
	req.Host = "127.0.0.1:8484"
	h.ServeHTTP(rec, req)
	return rec.Body.Bytes()
}
