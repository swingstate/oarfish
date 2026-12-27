package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// The own certificate authority (ADR 0012 A9). It exists only while the person
// switched it on: the two files are the state, so settings.json keeps its form
// and an older release goes on with the certificate it finds. The authority may
// vouch for names in .local and for addresses of the home network and the
// tailnet, and for nothing else.
const (
	CAKeyFile  = "ca-key.pem"
	CACertFile = "ca.pem"
	CALifetime = 3650 * 24 * time.Hour
	// CALeafLifetime is the life of a certificate the authority signs. It is
	// renewed without a warning, so it can be short.
	CALeafLifetime = 397 * 24 * time.Hour
	// ReasonIssuer: the authority was switched on or off.
	ReasonIssuer = "issuer"
)

// caDomains and caRanges are the name constraints of the authority.
var (
	caDomains = []string{"local"}
	caRanges  = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "fc00::/7"}
)

type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// loadAuthority gives the authority in dir, or nil when there is none. A pair
// that does not fit together is none: the person switches it on again.
func loadAuthority(dir string) *authority {
	certPath, keyPath := filepath.Join(dir, CACertFile), filepath.Join(dir, CAKeyFile)
	for _, p := range []string{certPath, keyPath} {
		if exists, err := securefile.CheckFile(p); err != nil || !exists {
			return nil
		}
	}
	key, err := loadOrMakeKey(keyPath)
	if err != nil {
		return nil
	}
	data, err := readLimited(certPath)
	if err != nil {
		return nil
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !cert.IsCA {
		return nil
	}
	if pub, ok := cert.PublicKey.(*ecdsa.PublicKey); !ok || !pub.Equal(key.Public()) {
		return nil
	}
	return &authority{cert: cert, key: key}
}

// makeAuthority makes a new key and authority and writes both.
func (m *Manager) makeAuthority(host string) (*authority, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, err
	}
	name := Subject + " CA"
	if host != "" {
		name += " " + host // tells two devices apart in the list of a browser
	}
	var ranges []*net.IPNet
	for _, r := range caRanges {
		p := netip.MustParsePrefix(r)
		ranges = append(ranges, &net.IPNet{IP: p.Addr().AsSlice(), Mask: net.CIDRMask(p.Bits(), p.Addr().BitLen())})
	}
	notBefore := m.base().Add(-Backdate)
	tmpl := &x509.Certificate{
		SerialNumber:                serial,
		Subject:                     pkix.Name{CommonName: name},
		NotBefore:                   notBefore,
		NotAfter:                    notBefore.Add(CALifetime),
		KeyUsage:                    x509.KeyUsageCertSign,
		ExtKeyUsage:                 []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid:       true,
		IsCA:                        true,
		MaxPathLenZero:              true,
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         caDomains,
		PermittedIPRanges:           ranges,
		SignatureAlgorithm:          x509.ECDSAWithSHA256,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	if err := securefile.WriteAtomic(filepath.Join(m.cfg.Dir, CAKeyFile), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})); err != nil {
		return nil, fmt.Errorf("write authority key: %w", err)
	}
	if err := securefile.WriteAtomic(filepath.Join(m.cfg.Dir, CACertFile), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		return nil, fmt.Errorf("write authority: %w", err)
	}
	return &authority{cert: cert, key: key}, nil
}

func removeAuthority(dir string) error {
	var first error
	for _, n := range []string{CAKeyFile, CACertFile} {
		if err := os.Remove(filepath.Join(dir, n)); err != nil && !errors.Is(err, os.ErrNotExist) && first == nil {
			first = err
		}
	}
	return first
}

// SetOwnCA switches the authority on or off and makes the certificate that
// fits at once, outside the 10 minutes: it is a change by the person. Switching
// off deletes the authority's key; switching on again makes a new authority.
func (m *Manager) SetOwnCA(on bool, names Names) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if on == (m.ca != nil) {
		return nil
	}
	current := map[netip.Addr]bool{}
	for a := range m.present {
		current[a] = true
	}
	if on {
		ca, err := m.makeAuthority(names.Host)
		if err == nil {
			m.ca = ca
			err = m.issue(names, current, ReasonIssuer)
		}
		if err != nil {
			m.ca = nil
			_ = removeAuthority(m.cfg.Dir)
			return err
		}
		return nil
	}
	old := m.ca
	m.ca = nil
	if err := m.issue(names, current, ReasonIssuer); err != nil {
		m.ca = old
		return err
	}
	return removeAuthority(m.cfg.Dir)
}

// Authority is the certificate of the own authority in DER form, or nil while
// it is off. It is public data.
func (m *Manager) Authority() []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ca == nil {
		return nil
	}
	return m.ca.cert.Raw
}
