package server

import (
	"crypto/tls"
	"net/netip"
	"slices"
	"sync"
	"testing"
)

// fakeTailnet is the tailnet address source of a test.
type fakeTailnet struct {
	mu    sync.Mutex
	addrs []netip.Addr
}

func (f *fakeTailnet) get() []netip.Addr { f.mu.Lock(); defer f.mu.Unlock(); return f.addrs }
func (f *fakeTailnet) set(addrs ...string) {
	var out []netip.Addr
	for _, a := range addrs {
		out = append(out, netip.MustParseAddr(a))
	}
	f.mu.Lock()
	f.addrs = out
	f.mu.Unlock()
}

// ADR 0012 A6 T-1 to T-3, T-8: a tailnet address gets a listener of its own,
// the certificate names it, /healthz does not list it, and it closes when the
// source has none. A LAN address or one outside the ranges is never a tailnet
// listener.
func TestLANTailnetListener(t *testing.T) {
	r := newLANRig(t, nil)
	tn := &fakeTailnet{}
	r.lan.cfg.Tailnet = tn.get
	r.addrs.set(lanLabel, "192.168.0.7")
	tn.set("100.64.0.7", "192.168.0.7", "203.0.113.9")
	r.lan.Sync()
	if asked := r.bind.askedList(); !slices.Contains(asked, "tcp4 100.64.0.7:8484") || slices.Contains(asked, "tcp4 203.0.113.9:8484") || len(asked) != 2 {
		t.Fatalf("bound %q", asked)
	}
	if st := r.lan.Status(); len(st.Addresses) != 1 || st.Addresses[0] != "192.168.0.7" {
		t.Errorf("healthz lists %v", st.Addresses)
	}
	if got := r.lan.TailnetAddresses(); len(got) != 1 || got[0] != "100.64.0.7" {
		t.Errorf("tailnet addresses %v", got)
	}
	c, err := tls.Dial("tcp", r.bind.at("100.64.0.7:8484"), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	leaf := c.ConnectionState().PeerCertificates[0]
	c.Close()
	var names []string
	for _, ip := range leaf.IPAddresses {
		names = append(names, ip.String())
	}
	if !slices.Contains(names, "100.64.0.7") || !slices.Contains(names, "192.168.0.7") || len(names) != 2 {
		t.Errorf("certificate addresses %v", names)
	}
	if n := r.lan.Names(); len(n.Addrs) != 2 {
		t.Errorf("names %v", n.Addrs)
	}
	resp, _, err := r.get(t, "100.64.0.7:8484", "100.64.0.7:8484", "/healthz")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("over the tailnet address: %v %v", resp, err)
	}
	tn.set()
	r.lan.Sync()
	if got := r.lan.TailnetAddresses(); len(got) != 0 {
		t.Errorf("still open: %v", got)
	}
	if _, err := tls.Dial("tcp", r.bind.at("100.64.0.7:8484"), &tls.Config{InsecureSkipVerify: true}); err == nil {
		t.Error("the closed listener still answers")
	}
}

// A tailnet listener takes a source from a tailnet range only, a LAN listener
// a private one only; an own address counts against the reserve on both
// (ADR 0012 A6 T-2, T-4).
func TestGateTailnetSource(t *testing.T) {
	g := NewGate(DefaultGateLimits)
	g.SetOwn([]netip.Addr{netip.MustParseAddr("100.64.0.7")})
	for _, c := range []struct {
		src     string
		tailnet bool
		ok      bool
	}{
		{"100.64.0.9", true, true},
		{"fd7a:115c:a1e0::9", true, true},
		{"192.168.0.9", true, false},
		{"203.0.113.9", true, false},
		{"100.64.0.9", false, false},
		{"192.168.0.9", false, true},
		{"100.64.0.7", true, true}, // own
		{"127.0.0.1", true, true},  // own
	} {
		release, _, ok := g.admitLAN(netip.MustParseAddr(c.src), c.tailnet)
		if ok != c.ok {
			t.Errorf("%s tailnet=%v: %v", c.src, c.tailnet, ok)
		}
		if ok {
			release()
		}
	}
}
