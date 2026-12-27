package tlscert

import (
	"crypto/x509"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// verify checks the certificate in use as a client that trusts only the
// authority would.
func verify(t *testing.T, m *Manager, name string, at time.Time) error {
	t.Helper()
	ca, err := x509.ParseCertificate(m.Authority())
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	leaf, err := x509.ParseCertificate(m.cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	_, err = leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: name, CurrentTime: at,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	return err
}

func TestOwnCASignsTheCertificate(t *testing.T) {
	m, clk, dir := open(t)
	tail := netip.MustParseAddr("100.64.1.2")
	ula := netip.MustParseAddr("fd12:3456::1")
	n := names(a1, a2, tail, ula)
	mustCheck(t, m, n)
	self, _ := m.Fingerprints()

	if err := m.SetOwnCA(true, n); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"oarfish-test.local", a1.String(), a2.String(), tail.String(), ula.String()} {
		if err := verify(t, m, name, clk.Now()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	leaf, _ := readCert(t, dir)
	if got := leaf.NotAfter.Sub(leaf.NotBefore); got != CALeafLifetime {
		t.Errorf("lifetime = %v", got)
	}
	if mustCheck(t, m, n) {
		t.Error("a certificate of the authority was renewed without a reason")
	}

	// A renewal keeps the authority, so the person sees no warning.
	ca := CertFingerprint(m.Authority())
	clk.Add(CALeafLifetime)
	mustCheck(t, m, n)
	if err := verify(t, m, a1.String(), clk.Now()); err != nil {
		t.Errorf("after renewal: %v", err)
	}
	if CertFingerprint(m.Authority()) != ca {
		t.Error("the authority changed")
	}

	// It survives a restart, and switching off removes it.
	again, err := Open(Config{Dir: dir, Now: clk.Now, Floor: build})
	if err != nil || again.Authority() == nil {
		t.Fatalf("after restart: %v", err)
	}
	if mustCheck(t, again, n) {
		t.Error("renewed after a restart")
	}
	if err := again.SetOwnCA(false, n); err != nil {
		t.Fatal(err)
	}
	if again.Authority() != nil {
		t.Error("still on")
	}
	for _, f := range []string{CAKeyFile, CACertFile} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Errorf("%s is still there", f)
		}
	}
	c, _ := readCert(t, dir)
	if c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) != nil || c.Subject.CommonName != Subject {
		t.Error("not self-signed again")
	}
	if fp, _ := again.Fingerprints(); fp == self {
		t.Error("no new certificate was made")
	}
}

// The authority may vouch for the home network only (ADR 0012 A9).
func TestOwnCAIsConstrained(t *testing.T) {
	m, clk, _ := open(t)
	public := netip.MustParseAddr("203.0.113.9")
	if err := m.SetOwnCA(true, names(public)); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	err := m.issue(names(public), map[netip.Addr]bool{public: true}, ReasonNames)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if verify(t, m, public.String(), clk.Now()) == nil {
		t.Error("a public address was accepted")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ca.cert.IsCA || !m.ca.cert.MaxPathLenZero || !m.ca.cert.PermittedDNSDomainsCritical {
		t.Error("the constraints of the authority are missing")
	}
}

// The authority stays through "new certificate" and its way back.
func TestOwnCAKeepsThroughNewKey(t *testing.T) {
	m, clk, _ := open(t)
	n := names(a1)
	mustCheck(t, m, n)
	if err := m.SetOwnCA(true, n); err != nil {
		t.Fatal(err)
	}
	for _, step := range []func() error{func() error { return m.ReplaceKey(n) }, m.RestoreKey} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
		if err := verify(t, m, a1.String(), clk.Now()); err != nil {
			t.Error(err)
		}
	}
}
