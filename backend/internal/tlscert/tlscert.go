// Package tlscert makes and renews the one certificate of the LAN listeners
// (ADR 0012 N3): a self-signed end-entity certificate, ECDSA P-256, made by the
// service with the standard library, the key kept across renewals.
package tlscert

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/securefile"

	"github.com/swingstate/oarfish/backend/internal/lanaddr"
)

// Values of ADR 0012 N3.
const (
	Lifetime       = 800 * 24 * time.Hour
	RenewBefore    = 30 * 24 * time.Hour
	Backdate       = 48 * time.Hour
	MinRenewGap    = 10 * time.Minute
	RememberFor    = 30 * 24 * time.Hour
	MaxRemembered  = 8
	Subject        = "Oarfish"
	KeyFile        = "key.pem"
	CertFile       = "cert.pem"
	RememberedFile = "addresses.json"
	// OldKeyFile and OldCertFile hold the key and certificate that "new
	// certificate" replaced, until the change is confirmed (ADR 0012 N8).
	OldKeyFile  = "key.old.pem"
	OldCertFile = "cert.old.pem"
	maxFile     = 16 << 10
)

// Renewal reasons.
const (
	ReasonNew   = "new"   // no certificate existed
	ReasonNames = "names" // the name or a LAN address was not in it
	ReasonTime  = "time"  // 30 days before the end
	ReasonClock = "clock" // the clock left the validity period
	ReasonKey   = "key"   // the person asked for a new key (N8)
)

// Names are what the certificate has to carry.
type Names struct {
	// Host is the first label of the host name; the certificate gets
	// <Host>.local. Empty means no DNS name.
	Host string
	// Addrs are the current LAN addresses.
	Addrs []netip.Addr
}

// Config configures Open.
type Config struct {
	// Dir is /var/lib/oarfish/tls (created 0700).
	Dir string
	// Now is the device clock; default time.Now.
	Now func() time.Time
	// Floor is the build date of the binary: a clock before it is wrong.
	Floor time.Time
}

// Manager holds the key and the certificate in use.
type Manager struct {
	cfg Config
	key *ecdsa.PrivateKey

	// ca is the own authority, nil while it is off (ADR 0012 A9).
	ca *authority

	mu       sync.Mutex
	cert     *tls.Certificate // nil until one exists
	leaf     *x509.Certificate
	issuedAt time.Time // when this process last renewed it; zero until then
	lastAt   time.Time
	reason   string
	present  map[netip.Addr]bool      // LAN addresses at the last Check
	gone     map[netip.Addr]time.Time // addresses that were LAN addresses and are not now
	// renamed: the person changed the device name; the next renewal for the
	// names is not held back by MinRenewGap (ADR 0012 A7 H-3).
	renamed bool
}

// Open creates the directory, loads or makes the key and loads the certificate
// when one exists and matches the key. A key that exists but cannot be read is
// an error: the LAN listeners then do not start. It makes no certificate; Check does.
func Open(cfg Config) (*Manager, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if err := securefile.EnsureDir(cfg.Dir); err != nil {
		return nil, fmt.Errorf("tls directory: %w", err)
	}
	m := &Manager{cfg: cfg, present: map[netip.Addr]bool{}, gone: map[netip.Addr]time.Time{}}
	key, err := loadOrMakeKey(filepath.Join(cfg.Dir, KeyFile))
	if err != nil {
		return nil, err
	}
	m.key = key
	m.ca = loadAuthority(cfg.Dir)
	if c, leaf, ok := loadCert(filepath.Join(cfg.Dir, CertFile), key); ok {
		m.cert, m.leaf = c, leaf
		// The addresses of the certificate were LAN addresses at some time; the
		// first Check moves those that are not current into the memory.
		for _, ip := range leaf.IPAddresses {
			if a, ok := netip.AddrFromSlice(ip); ok {
				m.present[a.Unmap()] = true
			}
		}
	}
	for a, t := range loadRemembered(filepath.Join(cfg.Dir, RememberedFile)) {
		m.gone[a] = t
	}
	return m, nil
}

func loadOrMakeKey(path string) (*ecdsa.PrivateKey, error) {
	exists, err := securefile.CheckFile(path)
	if err != nil {
		return nil, err
	}
	if exists {
		data, err := readLimited(path)
		if err != nil {
			return nil, err
		}
		block, _ := pem.Decode(data)
		if block == nil || block.Type != "PRIVATE KEY" {
			return nil, errors.New("tls key: not a PKCS#8 PEM file")
		}
		k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, errors.New("tls key: cannot be parsed")
		}
		ek, ok := k.(*ecdsa.PrivateKey)
		if !ok || ek.Curve != elliptic.P256() {
			return nil, errors.New("tls key: not an ECDSA P-256 key")
		}
		return ek, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	if err := securefile.WriteAtomic(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
		return nil, fmt.Errorf("write tls key: %w", err)
	}
	return key, nil
}

func loadCert(path string, key *ecdsa.PrivateKey) (*tls.Certificate, *x509.Certificate, bool) {
	if exists, err := securefile.CheckFile(path); err != nil || !exists {
		return nil, nil, false
	}
	data, err := readLimited(path)
	if err != nil {
		return nil, nil, false
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, nil, false
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, false
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || !pub.Equal(key.Public()) {
		return nil, nil, false // not made with this key: make a new one
	}
	return &tls.Certificate{Certificate: [][]byte{block.Bytes}, PrivateKey: key, Leaf: leaf}, leaf, true
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxFile))
}

// base is the later of the device clock and the build date of the binary
// (N3, clock rule): a clock before the build date is wrong.
func (m *Manager) base() time.Time {
	now := m.cfg.Now()
	if now.Before(m.cfg.Floor) {
		return m.cfg.Floor
	}
	return now
}

// Check makes a new certificate when the rules of N3 ask for one: none exists,
// the name or a current LAN address is not in it, the clock left its validity
// period, or its end is within 30 days. A renewal happens at most once per 10
// minutes (a flapping address must not write the SD card in a loop); the first
// certificate is not delayed, and neither is the one after RenewForName. The new certificate is used for new connections
// at once. Check also keeps the memory of addresses that were LAN addresses.
func (m *Manager) Check(names Names) (renewed bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.cfg.Now()

	current := map[netip.Addr]bool{}
	for _, a := range names.Addrs {
		current[a.Unmap()] = true
	}
	for a := range m.present {
		// A tailnet address is not remembered: it is named only while
		// tailnet access is on (ADR 0012 A6 T-3), and the file keeps private
		// addresses only.
		if _, known := m.gone[a]; !current[a] && !known && !lanaddr.IsTailnet(a) {
			m.gone[a] = now // it was a LAN address until now
		}
	}
	for a := range current {
		delete(m.gone, a)
	}
	m.present = current

	why := m.why(names, current)
	renamed := m.renamed && why == ReasonNames
	if why == "" {
		m.renamed = false
		return false, nil
	}
	if why != ReasonNew && !renamed && !m.issuedAt.IsZero() && now.Sub(m.issuedAt) < MinRenewGap {
		return false, nil
	}
	if err := m.issue(names, current, why); err != nil {
		return false, err
	}
	m.renamed = false
	return true, nil
}

// RenewForName says that the device name was changed by the person or taken
// back: the next Check that finds the names of the certificate out of date
// renews at once, outside the 10 minutes (ADR 0012 A7 H-3). The change of the
// name has its own limits (one pending change, 6 per hour at the root side),
// so this cannot write the certificate in a loop. It makes no certificate
// itself and does nothing for a Check that needs none.
func (m *Manager) RenewForName() {
	m.mu.Lock()
	m.renamed = true
	m.mu.Unlock()
}

// why is the reason for a new certificate, or "" when the one in use is fine.
func (m *Manager) why(names Names, current map[netip.Addr]bool) string {
	if m.leaf == nil {
		return ReasonNew
	}
	if names.Host != "" && !contains(m.leaf.DNSNames, names.Host+".local") {
		return ReasonNames
	}
	have := map[netip.Addr]bool{}
	for _, ip := range m.leaf.IPAddresses {
		if a, ok := netip.AddrFromSlice(ip); ok {
			have[a.Unmap()] = true
		}
	}
	for a := range current {
		if !have[a] {
			return ReasonNames
		}
	}
	if m.ca != nil {
		if m.leaf.CheckSignatureFrom(m.ca.cert) != nil {
			return ReasonIssuer
		}
	} else if !bytes.Equal(m.leaf.RawIssuer, m.leaf.RawSubject) {
		return ReasonIssuer
	}
	b := m.base()
	if b.Before(m.leaf.NotBefore) || b.After(m.leaf.NotAfter) {
		return ReasonClock
	}
	if !b.Before(m.leaf.NotAfter.Add(-RenewBefore)) {
		return ReasonTime
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (m *Manager) issue(names Names, current map[netip.Addr]bool, why string) error {
	now := m.cfg.Now()
	notBefore := m.base().Add(-Backdate)

	// The addresses: every current one, then the remembered ones of the last
	// 30 days, newest first, at most 8 of them.
	var ips []netip.Addr
	for a := range current {
		ips = append(ips, a)
	}
	sort.Slice(ips, func(i, j int) bool { return ips[i].Less(ips[j]) })
	remembered := m.prune(now)
	for _, r := range remembered {
		ips = append(ips, r.addr)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: Subject},
		NotBefore:             notBefore,
		NotAfter:              notBefore.Add(Lifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		SignatureAlgorithm:    x509.ECDSAWithSHA256,
	}
	if names.Host != "" {
		tmpl.DNSNames = []string{names.Host + ".local"}
	}
	for _, a := range ips {
		tmpl.IPAddresses = append(tmpl.IPAddresses, a.AsSlice())
	}
	parent, signer := tmpl, m.key
	if m.ca != nil {
		parent, signer = m.ca.cert, m.ca.key
		tmpl.NotAfter = notBefore.Add(CALeafLifetime)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &m.key.PublicKey, signer)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	if err := securefile.WriteAtomic(filepath.Join(m.cfg.Dir, CertFile), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		return fmt.Errorf("write certificate: %w", err)
	}
	// The memory is written together with the certificate, never alone, so a
	// flapping address costs no extra write (N3, renewal rule).
	if err := saveRemembered(filepath.Join(m.cfg.Dir, RememberedFile), remembered); err != nil {
		return fmt.Errorf("write remembered addresses: %w", err)
	}
	m.cert = &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: m.key, Leaf: leaf}
	m.leaf = leaf
	if why != ReasonNew {
		m.issuedAt = now // the first certificate is not a renewal and starts no wait
	}
	m.lastAt, m.reason = now, why
	return nil
}

type rememberedAddr struct {
	addr   netip.Addr
	goneAt time.Time
}

// prune drops what is older than 30 days and keeps the newest MaxRemembered.
func (m *Manager) prune(now time.Time) []rememberedAddr {
	var list []rememberedAddr
	for a, t := range m.gone {
		if now.Sub(t) > RememberFor {
			delete(m.gone, a)
			continue
		}
		list = append(list, rememberedAddr{a, t})
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].goneAt.Equal(list[j].goneAt) {
			return list[i].goneAt.After(list[j].goneAt)
		}
		return list[i].addr.Less(list[j].addr)
	})
	if len(list) > MaxRemembered {
		for _, r := range list[MaxRemembered:] {
			delete(m.gone, r.addr)
		}
		list = list[:MaxRemembered]
	}
	return list
}

// ---- the memory of gone addresses (tls/addresses.json) ---------------------

type rememberedFile struct {
	SchemaVersion int               `json:"schema_version"`
	Gone          []rememberedEntry `json:"gone"`
}

type rememberedEntry struct {
	Addr   string `json:"addr"`
	GoneAt string `json:"gone_at"` // RFC 3339
}

// DecodeRemembered reads the file form strictly: an unknown key, an unknown
// version, a bad address or date, more than MaxRemembered entries and trailing
// data refuse the whole file.
func DecodeRemembered(data []byte) (map[netip.Addr]time.Time, error) {
	if len(data) > maxFile {
		return nil, errors.New("addresses file too large")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f rememberedFile
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data")
	}
	if f.SchemaVersion != 1 {
		return nil, errors.New("unknown schema version")
	}
	if len(f.Gone) > MaxRemembered {
		return nil, errors.New("too many addresses")
	}
	out := map[netip.Addr]time.Time{}
	for _, e := range f.Gone {
		a, err := netip.ParseAddr(e.Addr)
		if err != nil || a.Zone() != "" || a.Is4In6() || !a.IsPrivate() {
			return nil, errors.New("bad address")
		}
		t, err := time.Parse(time.RFC3339, e.GoneAt)
		if err != nil {
			return nil, errors.New("bad date")
		}
		out[a] = t
	}
	return out, nil
}

func loadRemembered(path string) map[netip.Addr]time.Time {
	if exists, err := securefile.CheckFile(path); err != nil || !exists {
		return nil
	}
	data, err := readLimited(path)
	if err != nil {
		return nil
	}
	m, err := DecodeRemembered(data)
	if err != nil {
		return nil // a doubtful memory is empty; the certificate keeps working
	}
	return m
}

func saveRemembered(path string, list []rememberedAddr) error {
	f := rememberedFile{SchemaVersion: 1, Gone: []rememberedEntry{}}
	for _, r := range list {
		f.Gone = append(f.Gone, rememberedEntry{Addr: r.addr.String(), GoneAt: r.goneAt.UTC().Format(time.RFC3339)})
	}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return securefile.WriteAtomic(path, append(data, '\n'))
}

// ---- what the listeners and the report use ---------------------------------

// ErrNoCertificate is returned while no certificate exists.
var ErrNoCertificate = errors.New("no certificate")

// GetCertificate is tls.Config.GetCertificate: new connections get the
// certificate in use at that moment, so a renewal needs no restart.
func (m *Manager) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cert == nil {
		return nil, ErrNoCertificate
	}
	return m.cert, nil
}

// Loaded reports whether a certificate exists. A LAN listener is opened only
// when it does (ORB-SEC-011).
func (m *Manager) Loaded() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cert != nil
}

// TLSConfig is the configuration of a LAN listener: TLS 1.3 only, HTTP/1.1
// only, the certificate looked up for every handshake.
func (m *Manager) TLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS13,
		NextProtos:     []string{"http/1.1"},
		GetCertificate: m.GetCertificate,
	}
}

// Fingerprints are the two values of N3 for the certificate in use, as 64
// lower-case hex digits: the SHA-256 of the certificate and the SHA-256 of its
// SubjectPublicKeyInfo, which stays the same across renewals. Both are empty
// while no certificate exists.
func (m *Manager) Fingerprints() (cert, key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cert == nil {
		return "", ""
	}
	return CertFingerprint(m.cert.Certificate[0]), KeyFingerprint(m.leaf)
}

// CertFingerprint is the SHA-256 of a DER certificate.
func CertFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// KeyFingerprint is the SHA-256 of the DER SubjectPublicKeyInfo of a certificate.
func KeyFingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// LastRenewal says when and why the certificate in use was made by this process.
func (m *Manager) LastRenewal() (at time.Time, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastAt, m.reason
}

// ---- "new certificate": a new key, the old one kept until confirmed ---------

// Dir is the directory of the key and certificate files.
func (m *Manager) Dir() string { return m.cfg.Dir }

// ReplaceKey makes a new key and a certificate for it, and keeps the old key and
// certificate beside them as key.old.pem and cert.old.pem until KeepKey or
// RestoreKey (ADR 0012 N8). New connections get the new certificate at once.
// An old pair left by an earlier crash is overwritten: the caller allows one
// pending change at a time.
func (m *Manager) ReplaceKey(names Names) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	keyPath := filepath.Join(m.cfg.Dir, KeyFile)
	certPath := filepath.Join(m.cfg.Dir, CertFile)
	oldKey, err := readLimited(keyPath)
	if err != nil {
		return fmt.Errorf("read tls key: %w", err)
	}
	if err := securefile.WriteAtomic(filepath.Join(m.cfg.Dir, OldKeyFile), oldKey); err != nil {
		return fmt.Errorf("keep old key: %w", err)
	}
	if oldCert, err := readLimited(certPath); err == nil {
		if err := securefile.WriteAtomic(filepath.Join(m.cfg.Dir, OldCertFile), oldCert); err != nil {
			return fmt.Errorf("keep old certificate: %w", err)
		}
	} else {
		_ = os.Remove(filepath.Join(m.cfg.Dir, OldCertFile))
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	oldPriv := m.key
	if err := securefile.WriteAtomic(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
		return fmt.Errorf("write tls key: %w", err)
	}
	m.key = key
	current := map[netip.Addr]bool{}
	for a := range m.present {
		current[a] = true
	}
	if err := m.issue(names, current, ReasonKey); err != nil {
		// Back to the old pair, so that a failed change leaves nothing half done.
		m.key = oldPriv
		_ = m.restoreFilesLocked()
		return err
	}
	return nil
}

// KeepKey deletes the old pair: the change was confirmed.
func (m *Manager) KeepKey() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return removeOld(m.cfg.Dir)
}

// RestoreKey puts the old pair back and uses it again: the change was not
// confirmed. New connections get the old certificate at once.
func (m *Manager) RestoreKey() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.restoreFilesLocked(); err != nil {
		return err
	}
	key, err := loadOrMakeKey(filepath.Join(m.cfg.Dir, KeyFile))
	if err != nil {
		return err
	}
	m.key = key
	m.cert, m.leaf = nil, nil
	if c, leaf, ok := loadCert(filepath.Join(m.cfg.Dir, CertFile), key); ok {
		m.cert, m.leaf = c, leaf
	}
	return nil
}

func (m *Manager) restoreFilesLocked() error {
	_, err := RestoreKeyFiles(m.cfg.Dir)
	return err
}

// RestoreKeyFiles puts the old key and certificate back over the new ones when
// a change of the key was not confirmed. It works on files only, so the service
// calls it at every start before the key is loaded, and a pending change of the
// key cannot survive a restart. It reports whether an old key existed. An old
// key without an old certificate removes the certificate of the new key; the
// next check makes one.
func RestoreKeyFiles(dir string) (restored bool, err error) {
	oldKey := filepath.Join(dir, OldKeyFile)
	if exists, err := securefile.CheckFile(oldKey); err != nil || !exists {
		return false, err
	}
	if err := os.Rename(oldKey, filepath.Join(dir, KeyFile)); err != nil {
		return false, fmt.Errorf("restore tls key: %w", err)
	}
	oldCert := filepath.Join(dir, OldCertFile)
	if exists, err := securefile.CheckFile(oldCert); err == nil && exists {
		if err := os.Rename(oldCert, filepath.Join(dir, CertFile)); err != nil {
			return true, fmt.Errorf("restore tls certificate: %w", err)
		}
	} else {
		_ = os.Remove(filepath.Join(dir, CertFile))
	}
	return true, nil
}

func removeOld(dir string) error {
	var first error
	for _, n := range []string{OldKeyFile, OldCertFile} {
		if err := os.Remove(filepath.Join(dir, n)); err != nil && !errors.Is(err, os.ErrNotExist) && first == nil {
			first = err
		}
	}
	return first
}

// DropOldKey deletes an old pair left by a change that was confirmed.
func DropOldKey(dir string) error { return removeOld(dir) }

// HasOldKey reports whether an unconfirmed change of the key left an old pair.
func HasOldKey(dir string) bool {
	exists, err := securefile.CheckFile(filepath.Join(dir, OldKeyFile))
	return err == nil && exists
}
