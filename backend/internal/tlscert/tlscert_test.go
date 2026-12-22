package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// A fake clock and documentation addresses; nothing here is a real device.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}
func (c *fakeClock) Set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

var (
	build = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	start = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a1    = netip.MustParseAddr("192.168.0.7")
	a2    = netip.MustParseAddr("10.0.0.5")
)

func open(t *testing.T) (*Manager, *fakeClock, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tls")
	clk := &fakeClock{t: start}
	m, err := Open(Config{Dir: dir, Now: clk.Now, Floor: build})
	if err != nil {
		t.Fatal(err)
	}
	return m, clk, dir
}

func names(addrs ...netip.Addr) Names { return Names{Host: "oarfish-test", Addrs: addrs} }

func mustCheck(t *testing.T, m *Manager, n Names) bool {
	t.Helper()
	renewed, err := m.Check(n)
	if err != nil {
		t.Fatal(err)
	}
	return renewed
}

func readCert(t *testing.T, dir string) (*x509.Certificate, []byte) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, CertFile))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c, block.Bytes
}

func TestFirstCertificateFields(t *testing.T) {
	m, _, dir := open(t)
	if m.Loaded() {
		t.Fatal("a certificate exists before the first Check")
	}
	if !mustCheck(t, m, names(a1, a2)) {
		t.Fatal("the first Check made no certificate")
	}
	c, _ := readCert(t, dir)
	if c.Subject.CommonName != "Oarfish" || len(c.Subject.Organization) != 0 || c.Subject.String() != "CN=Oarfish" {
		t.Errorf("subject = %q, want the fixed CN=Oarfish", c.Subject)
	}
	if c.IsCA || !c.BasicConstraintsValid {
		t.Error("must be CA:FALSE with basic constraints")
	}
	if len(c.ExtKeyUsage) != 1 || c.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth || c.KeyUsage != x509.KeyUsageDigitalSignature {
		t.Errorf("usage = %v / %v", c.ExtKeyUsage, c.KeyUsage)
	}
	if c.SignatureAlgorithm != x509.ECDSAWithSHA256 {
		t.Errorf("signature = %v", c.SignatureAlgorithm)
	}
	if pub, ok := c.PublicKey.(*ecdsa.PublicKey); !ok || pub.Curve != elliptic.P256() {
		t.Error("key is not ECDSA P-256")
	}
	if want := start.Add(-48 * time.Hour); !c.NotBefore.Equal(want) {
		t.Errorf("notBefore = %v, want base minus 48 h = %v", c.NotBefore, want)
	}
	if got := c.NotAfter.Sub(c.NotBefore); got != 800*24*time.Hour {
		t.Errorf("lifetime = %v, want 800 days", got)
	}
	if len(c.DNSNames) != 1 || c.DNSNames[0] != "oarfish-test.local" {
		t.Errorf("DNS names = %v", c.DNSNames)
	}
	if len(c.IPAddresses) != 2 {
		t.Errorf("IP addresses = %v", c.IPAddresses)
	}
	if len(c.EmailAddresses)+len(c.URIs) != 0 {
		t.Error("no other names are allowed")
	}
}

func TestFilesAndModes(t *testing.T) {
	m, _, dir := open(t)
	mustCheck(t, m, names(a1))
	for path, want := range map[string]os.FileMode{
		dir:                                0o700,
		filepath.Join(dir, KeyFile):        0o600,
		filepath.Join(dir, CertFile):       0o600,
		filepath.Join(dir, RememberedFile): 0o600,
	} {
		fi, err := os.Stat(path)
		if err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v; want %v", filepath.Base(path), fi.Mode().Perm(), err, want)
		}
	}
	key, _ := os.ReadFile(filepath.Join(dir, KeyFile))
	if !strings.HasPrefix(string(key), "-----BEGIN PRIVATE KEY-----") {
		t.Error("key.pem is not PKCS#8 PEM")
	}
}

// Both fingerprints are recomputed here from the files, without the package's helpers.
func TestFingerprintsAgainstRecomputation(t *testing.T) {
	m, _, dir := open(t)
	if c, k := m.Fingerprints(); c != "" || k != "" {
		t.Fatal("fingerprints before a certificate exists")
	}
	mustCheck(t, m, names(a1))
	c, der := readCert(t, dir)
	sum := sha256.Sum256(der)
	wantCert := hex.EncodeToString(sum[:])
	spki, err := x509.MarshalPKIXPublicKey(c.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	sum = sha256.Sum256(spki)
	wantKey := hex.EncodeToString(sum[:])
	gotCert, gotKey := m.Fingerprints()
	if gotCert != wantCert || gotKey != wantKey {
		t.Errorf("fingerprints = %s / %s; recomputed %s / %s", gotCert, gotKey, wantCert, wantKey)
	}
	if len(gotCert) != 64 || len(gotKey) != 64 || gotCert == gotKey {
		t.Error("two different 64-digit values expected")
	}
}

func TestKeyKeptAcrossRenewals(t *testing.T) {
	m, clk, dir := open(t)
	mustCheck(t, m, names(a1))
	keyBefore, _ := os.ReadFile(filepath.Join(dir, KeyFile))
	certFP, keyFP := m.Fingerprints()

	clk.Add(11 * time.Minute)
	if !mustCheck(t, m, names(a1, a2)) {
		t.Fatal("a new address must renew")
	}
	certFP2, keyFP2 := m.Fingerprints()
	keyAfter, _ := os.ReadFile(filepath.Join(dir, KeyFile))
	if string(keyBefore) != string(keyAfter) || keyFP != keyFP2 {
		t.Error("the key changed at a renewal")
	}
	if certFP == certFP2 {
		t.Error("the certificate did not change at a renewal")
	}

	// A restart keeps the key and, when nothing changed, the certificate.
	clk2 := &fakeClock{t: clk.Now()}
	m2, err := Open(Config{Dir: dir, Now: clk2.Now, Floor: build})
	if err != nil {
		t.Fatal(err)
	}
	if mustCheck(t, m2, names(a1, a2)) {
		t.Error("a restart with the same names made a new certificate")
	}
	if c3, k3 := m2.Fingerprints(); c3 != certFP2 || k3 != keyFP {
		t.Error("the restart did not keep the certificate and the key")
	}
}

func TestRenewalTriggers(t *testing.T) {
	m, clk, dir := open(t)
	mustCheck(t, m, names(a1))
	c0, _ := readCert(t, dir)

	// Nothing changed: no renewal, no write.
	clk.Add(time.Hour)
	if mustCheck(t, m, names(a1)) {
		t.Fatal("renewed without a reason")
	}
	// A name that is missing.
	if !mustCheck(t, m, Names{Host: "other-name", Addrs: []netip.Addr{a1}}) {
		t.Fatal("a missing host name must renew")
	}
	// An address that is gone is no reason by itself.
	clk.Add(time.Hour)
	if mustCheck(t, m, Names{Host: "other-name"}) {
		t.Fatal("a gone address must not renew")
	}
	// A new address is.
	if !mustCheck(t, m, Names{Host: "other-name", Addrs: []netip.Addr{a2}}) {
		t.Fatal("a missing address must renew")
	}
	c1, _ := readCert(t, dir)
	if !c1.NotBefore.After(c0.NotBefore) {
		t.Error("the new certificate is not newer")
	}
}

func TestRenewalByTime(t *testing.T) {
	m, clk, dir := open(t)
	mustCheck(t, m, names(a1))
	c, _ := readCert(t, dir)
	clk.Set(c.NotAfter.Add(-RenewBefore).Add(-time.Hour))
	if mustCheck(t, m, names(a1)) {
		t.Fatal("renewed more than 30 days before the end")
	}
	clk.Set(c.NotAfter.Add(-RenewBefore).Add(time.Minute))
	if !mustCheck(t, m, names(a1)) {
		t.Fatal("not renewed 30 days before the end")
	}
	if _, why := m.LastRenewal(); why != ReasonTime {
		t.Errorf("reason = %q", why)
	}
}

func TestRenewalLimitedToOnePerTenMinutes(t *testing.T) {
	m, clk, dir := open(t)
	mustCheck(t, m, names(a1))
	clk.Add(time.Minute)
	if !mustCheck(t, m, names(a1, a2)) {
		t.Fatal("first renewal refused")
	}
	// A flapping address: every change within 10 minutes waits.
	for i := 0; i < 5; i++ {
		clk.Add(time.Minute)
		if mustCheck(t, m, names(a1, netip.MustParseAddr("172.16.0.9"))) {
			t.Fatal("a second renewal inside 10 minutes")
		}
	}
	st, _ := os.Stat(filepath.Join(dir, CertFile))
	mt := st.ModTime()
	clk.Add(10 * time.Minute)
	if !mustCheck(t, m, names(a1, netip.MustParseAddr("172.16.0.9"))) {
		t.Fatal("the renewal after 10 minutes was not made")
	}
	if st2, _ := os.Stat(filepath.Join(dir, CertFile)); st2.ModTime().Before(mt) {
		t.Error("certificate file not rewritten")
	}
}

// The clock after a jump: the base is the later of the clock and the build date.
func TestClockRule(t *testing.T) {
	m, clk, dir := open(t)

	// A device clock before the build date: the base is the build date.
	clk.Set(time.Date(1970, 1, 2, 0, 0, 0, 0, time.UTC))
	mustCheck(t, m, names(a1))
	c, _ := readCert(t, dir)
	if want := build.Add(-48 * time.Hour); !c.NotBefore.Equal(want) {
		t.Fatalf("notBefore = %v, want build date minus 48 h = %v", c.NotBefore, want)
	}
	// The wrong clock must not make a new certificate every 10 minutes.
	for i := 0; i < 3; i++ {
		clk.Add(11 * time.Minute)
		if mustCheck(t, m, names(a1)) {
			t.Fatal("a clock before the build date made a new certificate")
		}
	}
	// NTP sets the real time: still inside, no renewal.
	clk.Set(start)
	if mustCheck(t, m, names(a1)) {
		t.Fatal("the first synchronisation renewed although the period holds")
	}

	// A clock that was far ahead and comes back: outside the period.
	m2, clk2, dir2 := open(t)
	clk2.Set(start.Add(3 * 365 * 24 * time.Hour))
	mustCheck(t, m2, names(a1))
	clk2.Set(start)
	if !mustCheck(t, m2, names(a1)) {
		t.Fatal("a clock that left the validity period did not renew")
	}
	if _, why := m2.LastRenewal(); why != ReasonClock {
		t.Errorf("reason = %q, want clock", why)
	}
	if c2, _ := readCert(t, dir2); !c2.NotBefore.Before(start) {
		t.Error("new certificate is not backdated from the corrected clock")
	}
	// And forward: the end passed.
	clk2.Add(900 * 24 * time.Hour)
	if !mustCheck(t, m2, names(a1)) {
		t.Fatal("an expired certificate did not renew")
	}
}

func TestRememberedAddresses(t *testing.T) {
	m, clk, dir := open(t)
	mustCheck(t, m, names(a1, a2))
	// a2 goes away; the next renewal (for a new name) still carries it.
	clk.Add(time.Hour)
	mustCheck(t, m, names(a1))
	clk.Add(time.Hour)
	if !mustCheck(t, m, Names{Host: "renamed", Addrs: []netip.Addr{a1}}) {
		t.Fatal("no renewal")
	}
	c, _ := readCert(t, dir)
	if !hasIP(c, a1) || !hasIP(c, a2) {
		t.Fatalf("IPs = %v; the address of the last 30 days is missing", c.IPAddresses)
	}
	data, _ := os.ReadFile(filepath.Join(dir, RememberedFile))
	if !strings.Contains(string(data), a2.String()) || strings.Contains(string(data), a1.String()) {
		t.Errorf("addresses.json = %s", data)
	}

	// After 30 days it is dropped at the next renewal.
	clk.Add(31 * 24 * time.Hour)
	if !mustCheck(t, m, Names{Host: "renamed-again", Addrs: []netip.Addr{a1}}) {
		t.Fatal("no renewal")
	}
	if c, _ = readCert(t, dir); hasIP(c, a2) {
		t.Error("an address older than 30 days is still in the certificate")
	}
}

func TestAtMostEightRememberedAddresses(t *testing.T) {
	m, clk, dir := open(t)
	var all []netip.Addr
	for i := 1; i <= 12; i++ {
		all = append(all, netip.AddrFrom4([4]byte{10, 0, 1, byte(i)}))
	}
	mustCheck(t, m, names(all...))
	for i := 0; i < 12; i++ { // they leave one by one, the later ones last
		clk.Add(time.Minute)
		mustCheck(t, m, names(all[i+1:]...))
	}
	clk.Add(time.Hour)
	if !mustCheck(t, m, Names{Host: "x", Addrs: []netip.Addr{a1}}) {
		t.Fatal("no renewal")
	}
	c, _ := readCert(t, dir)
	if len(c.IPAddresses) != 1+MaxRemembered {
		t.Fatalf("%d addresses, want the current one and %d remembered", len(c.IPAddresses), MaxRemembered)
	}
	if hasIP(c, all[0]) || !hasIP(c, all[11]) {
		t.Error("the newest must be kept and the oldest dropped")
	}
}

func hasIP(c *x509.Certificate, a netip.Addr) bool {
	for _, ip := range c.IPAddresses {
		if x, ok := netip.AddrFromSlice(ip); ok && x.Unmap() == a {
			return true
		}
	}
	return false
}

func TestNoHostNameMeansNoDNSName(t *testing.T) {
	m, _, dir := open(t)
	mustCheck(t, m, Names{Addrs: []netip.Addr{a1}})
	if c, _ := readCert(t, dir); len(c.DNSNames) != 0 {
		t.Errorf("DNS names = %v", c.DNSNames)
	}
}

func TestOpenRefusesABrokenKey(t *testing.T) {
	_, _, dir := open(t)
	if err := os.WriteFile(filepath.Join(dir, KeyFile), []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(Config{Dir: dir, Floor: build}); err == nil {
		t.Fatal("a broken key must stop the LAN side")
	}
}

func TestCertificateOfAnotherKeyIsReplaced(t *testing.T) {
	m, _, dir := open(t)
	mustCheck(t, m, names(a1))
	_, keyFP := m.Fingerprints()
	// The key is replaced by another one; the old certificate must not be used with it.
	os.Remove(filepath.Join(dir, KeyFile))
	m2, err := Open(Config{Dir: dir, Floor: build, Now: func() time.Time { return start }})
	if err != nil {
		t.Fatal(err)
	}
	if m2.Loaded() {
		t.Fatal("a certificate that does not match the key was loaded")
	}
	mustCheck(t, m2, names(a1))
	if _, k2 := m2.Fingerprints(); k2 == keyFP {
		t.Error("the key did not change")
	}
}

// TLS 1.3 only, HTTP/1.1 only, the certificate chosen at handshake time.
func TestTLSConfigHandshake(t *testing.T) {
	m, clk, _ := open(t)
	mustCheck(t, m, names(netip.MustParseAddr("127.0.0.1")))
	ln, err := tls.Listen("tcp", "127.0.0.1:0", m.TLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	dial := func(min, max uint16, protos ...string) (*tls.ConnectionState, error) {
		c, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true, MinVersion: min, MaxVersion: max, NextProtos: protos})
		if err != nil {
			return nil, err
		}
		defer c.Close()
		st := c.ConnectionState()
		return &st, nil
	}
	st, err := dial(tls.VersionTLS12, tls.VersionTLS13, "h2", "http/1.1")
	if err != nil || st.Version != tls.VersionTLS13 || st.NegotiatedProtocol != "http/1.1" {
		t.Fatalf("TLS 1.3 / http/1.1 expected: %+v, %v", st, err)
	}
	if _, err := dial(tls.VersionTLS12, tls.VersionTLS12); err == nil {
		t.Fatal("TLS 1.2 was accepted")
	}
	// A renewal reaches new connections without a restart.
	fp1 := peerFP(t, ln.Addr().String())
	clk.Add(11 * time.Minute)
	mustCheck(t, m, names(netip.MustParseAddr("127.0.0.1"), a1))
	if fp2 := peerFP(t, ln.Addr().String()); fp1 == fp2 {
		t.Error("new connections still get the old certificate")
	}
}

func peerFP(t *testing.T, addr string) string {
	t.Helper()
	c, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return CertFingerprint(c.ConnectionState().PeerCertificates[0].Raw)
}

func TestDecodeRemembered(t *testing.T) {
	good := `{"schema_version":1,"gone":[{"addr":"192.168.0.7","gone_at":"2026-11-30T00:00:00Z"}]}`
	if m, err := DecodeRemembered([]byte(good)); err != nil || len(m) != 1 {
		t.Fatalf("%v %v", m, err)
	}
	for name, in := range map[string]string{
		"unknown key":    `{"schema_version":1,"gone":[],"x":1}`,
		"version":        `{"schema_version":2,"gone":[]}`,
		"public address": `{"schema_version":1,"gone":[{"addr":"203.0.113.1","gone_at":"2026-11-30T00:00:00Z"}]}`,
		"bad date":       `{"schema_version":1,"gone":[{"addr":"192.168.0.7","gone_at":"yesterday"}]}`,
		"zone":           `{"schema_version":1,"gone":[{"addr":"fd00::1%eth0","gone_at":"2026-11-30T00:00:00Z"}]}`,
		"trailing":       good + `{}`,
		"empty":          ``,
	} {
		if _, err := DecodeRemembered([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func FuzzDecodeRemembered(f *testing.F) {
	f.Add([]byte(`{"schema_version":1,"gone":[{"addr":"192.168.0.7","gone_at":"2026-11-30T00:00:00Z"}]}`))
	f.Add([]byte(`{"schema_version":1,"gone":[]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := DecodeRemembered(data)
		if err != nil {
			return
		}
		if len(m) > MaxRemembered {
			t.Fatalf("%d entries", len(m))
		}
		for a := range m {
			if !a.IsPrivate() || a.Zone() != "" {
				t.Fatalf("address %s", a)
			}
		}
	})
}

func TestReplaceKeyKeepsOldBesideNew(t *testing.T) {
	m, _, dir := open(t)
	names := Names{Host: "pi", Addrs: []netip.Addr{a1}}
	if _, err := m.Check(names); err != nil {
		t.Fatal(err)
	}
	oldCert, oldKey := m.Fingerprints()
	oldKeyPEM, _ := os.ReadFile(filepath.Join(dir, KeyFile))
	if err := m.ReplaceKey(names); err != nil {
		t.Fatal(err)
	}
	newCert, newKey := m.Fingerprints()
	if newCert == oldCert || newKey == oldKey {
		t.Fatal("a new key must change both fingerprints")
	}
	for _, n := range []string{KeyFile, CertFile, OldKeyFile, OldCertFile} {
		fi, err := os.Stat(filepath.Join(dir, n))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v, %v; want a 0600 file", n, fi, err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(dir, OldKeyFile)); string(got) != string(oldKeyPEM) {
		t.Fatal("the old key must be kept byte for byte")
	}
	if !HasOldKey(dir) {
		t.Fatal("HasOldKey must say yes while the change is open")
	}
}

func TestKeepKeyDeletesTheOldPair(t *testing.T) {
	m, _, dir := open(t)
	names := Names{Host: "pi", Addrs: []netip.Addr{a1}}
	_, _ = m.Check(names)
	if err := m.ReplaceKey(names); err != nil {
		t.Fatal(err)
	}
	c, k := m.Fingerprints()
	if err := m.KeepKey(); err != nil {
		t.Fatal(err)
	}
	if HasOldKey(dir) {
		t.Fatal("the old key must be gone after the confirmation")
	}
	if _, err := os.Stat(filepath.Join(dir, OldCertFile)); !os.IsNotExist(err) {
		t.Fatalf("the old certificate must be gone: %v", err)
	}
	if c2, k2 := m.Fingerprints(); c2 != c || k2 != k {
		t.Fatal("confirming must keep the new pair in use")
	}
}

func TestRestoreKeyPutsTheOldPairBack(t *testing.T) {
	m, _, dir := open(t)
	names := Names{Host: "pi", Addrs: []netip.Addr{a1}}
	_, _ = m.Check(names)
	oldCert, oldKey := m.Fingerprints()
	if err := m.ReplaceKey(names); err != nil {
		t.Fatal(err)
	}
	if err := m.RestoreKey(); err != nil {
		t.Fatal(err)
	}
	if c, k := m.Fingerprints(); c != oldCert || k != oldKey {
		t.Fatal("the old pair must be in use again")
	}
	if HasOldKey(dir) {
		t.Fatal("no old pair may remain")
	}
	// A new Manager on the same files sees the old pair, too.
	m2, err := Open(Config{Dir: dir, Floor: build, Now: m.cfg.Now})
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := m2.Fingerprints(); c != oldCert {
		t.Fatal("the restored files must hold the old certificate")
	}
}

func TestRestoreKeyFilesAtStart(t *testing.T) {
	m, _, dir := open(t)
	names := Names{Host: "pi", Addrs: []netip.Addr{a1}}
	_, _ = m.Check(names)
	oldCert, _ := m.Fingerprints()
	if err := m.ReplaceKey(names); err != nil {
		t.Fatal(err)
	}
	// A crash: the process is gone, the files stay. The next start restores
	// them before it loads the key.
	if ok, err := RestoreKeyFiles(dir); err != nil || !ok {
		t.Fatalf("RestoreKeyFiles = %v, %v", ok, err)
	}
	m2, err := Open(Config{Dir: dir, Floor: build, Now: m.cfg.Now})
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := m2.Fingerprints(); c != oldCert {
		t.Fatal("the old certificate must be back")
	}
	if ok, _ := RestoreKeyFiles(dir); ok {
		t.Fatal("nothing to restore the second time")
	}
}

func TestReplaceKeyWithoutOldCertificateRestoresToNoCertificate(t *testing.T) {
	m, _, dir := open(t)
	// A key exists (Open made it), no certificate yet.
	if err := m.ReplaceKey(Names{Host: "pi", Addrs: []netip.Addr{a1}}); err != nil {
		t.Fatal(err)
	}
	if err := m.RestoreKey(); err != nil {
		t.Fatal(err)
	}
	if m.Loaded() {
		t.Fatal("no certificate existed before; none may exist after the restore")
	}
	if _, err := os.Stat(filepath.Join(dir, CertFile)); !os.IsNotExist(err) {
		t.Fatalf("cert.pem must be gone: %v", err)
	}
}

// ADR 0012 A7 H-3: a new device name by the person, and its rollback within 3
// minutes, renew at once; the 10 minutes still hold for everything else, and
// the key stays.
func TestRenewalForANewNameIsNotDelayed(t *testing.T) {
	m, clk, dir := open(t)
	renamed := func(host string, addrs ...netip.Addr) Names { return Names{Host: host, Addrs: addrs} }
	mustCheck(t, m, names(a1))
	_, key := m.Fingerprints()
	clk.Add(time.Minute)
	if !mustCheck(t, m, names(a1, a2)) {
		t.Fatal("first renewal refused")
	}
	// Without the call a new name waits like every other change.
	clk.Add(time.Second)
	if mustCheck(t, m, renamed("oarfish-test-a", a1, a2)) {
		t.Fatal("a name that changed by itself must wait")
	}
	// The person's change, and its rollback 3 minutes later.
	m.RenewForName()
	if !mustCheck(t, m, renamed("oarfish-test-a", a1, a2)) {
		t.Fatal("the renewal for the new name was held back")
	}
	if c, _ := readCert(t, dir); len(c.DNSNames) != 1 || c.DNSNames[0] != "oarfish-test-a.local" {
		t.Fatalf("names %v", c.DNSNames)
	}
	clk.Add(3 * time.Minute)
	m.RenewForName()
	if !mustCheck(t, m, names(a1, a2)) {
		t.Fatal("the renewal for the name from before was held back")
	}
	if c, _ := readCert(t, dir); len(c.DNSNames) != 1 || c.DNSNames[0] != "oarfish-test.local" {
		t.Fatalf("names %v", c.DNSNames)
	}
	if _, k := m.Fingerprints(); k != key {
		t.Error("the key changed")
	}
	if _, why := m.LastRenewal(); why != ReasonNames {
		t.Errorf("reason %q", why)
	}
	// The call is used up: an address that flaps afterwards waits again.
	clk.Add(time.Minute)
	if mustCheck(t, m, names(a1, a2, netip.MustParseAddr("172.16.0.9"))) {
		t.Fatal("an address change inside 10 minutes")
	}
	// A call with nothing to renew is used up too.
	clk.Add(10 * time.Minute)
	mustCheck(t, m, names(a1, a2, netip.MustParseAddr("172.16.0.9")))
	m.RenewForName()
	if mustCheck(t, m, names(a1, a2, netip.MustParseAddr("172.16.0.9"))) {
		t.Fatal("a renewal without a reason")
	}
	clk.Add(time.Minute)
	if mustCheck(t, m, renamed("oarfish-test-b", a1, a2)) {
		t.Fatal("the call was not used up")
	}
}
