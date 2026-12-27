package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// Trusted browsers (ADR 0024 T12): after a code, a browser may be trusted for
// TrustTime. It then signs in with the password alone. The cookie is a random
// token; only its SHA-256 is stored, with the factor it belongs to, so that a
// new factor or a new password voids every trust. The file is separate from
// mfa.json: a release without this step ignores it and asks for the code.
// Everything here is guarded by Manager.mfaMu.
const (
	MFATrustFileName   = "mfa-trusted.json"
	trustSchema        = 1
	maxTrustFileLen    = 8 << 10
	maxTrustedBrowsers = 10
	// TrustTime runs from the day the browser was trusted; use does not extend it.
	TrustTime = 30 * 24 * time.Hour
)

type trustEntry struct {
	ID      string    `json:"id"`
	SHA256  string    `json:"sha256"`
	Factor  string    `json:"factor"`
	Client  string    `json:"client"`
	Created time.Time `json:"created_at"`
}

type trustFile struct {
	SchemaVersion int          `json:"schema_version"`
	Browsers      []trustEntry `json:"browsers"`
}

// TrustedBrowser is one entry as the account page shows it.
type TrustedBrowser struct {
	ID      string
	Client  string
	Created time.Time
	Expires time.Time
	Current bool // the browser that asks
}

func trustPath(stateDir string) string { return filepath.Join(stateDir, AuthDirName, MFATrustFileName) }

// readTrust loads the file. A missing or unusable file trusts nobody: the
// worst that happens is that a code is asked.
func readTrust(path string) []trustEntry {
	if ok, err := securefile.CheckFile(path); err != nil || !ok {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxTrustFileLen+1))
	if err != nil || len(data) > maxTrustFileLen {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var v trustFile
	if dec.Decode(&v) != nil || v.SchemaVersion != trustSchema || len(v.Browsers) > maxTrustedBrowsers {
		return nil
	}
	return v.Browsers
}

func (st *mfaState) saveTrust(list []trustEntry) error {
	path := filepath.Join(filepath.Dir(st.path), MFATrustFileName)
	data, err := json.MarshalIndent(trustFile{SchemaVersion: trustSchema, Browsers: list}, "", "  ")
	if err != nil {
		return err
	}
	if err := securefile.WriteAtomic(path, append(data, '\n')); err != nil {
		return err
	}
	st.trusted = list
	return nil
}

func (st *mfaState) removeTrust() error {
	err := os.Remove(filepath.Join(filepath.Dir(st.path), MFATrustFileName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	st.trusted = nil
	return nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// factorOf names the pair of secret and password a trust belongs to.
func (m *Manager) factorOf(passwordHash string) string {
	if m.mfa.file == nil {
		return ""
	}
	return tokenHash(m.mfa.file.Secret + "\n" + passwordHash)
}

// live is the entries that still count for this account.
func (m *Manager) live(passwordHash string) []trustEntry {
	factor, now := m.factorOf(passwordHash), m.clock.Now()
	var out []trustEntry
	for _, e := range m.mfa.trusted {
		if factor != "" && e.Factor == factor && now.Before(e.Created.Add(TrustTime)) {
			out = append(out, e)
		}
	}
	return out
}

func (m *Manager) passwordHash() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.account == nil {
		return ""
	}
	return m.account.PasswordHash
}

// TrustBrowser trusts the browser that just gave a code and returns the value
// of its cookie. client is the browser and system, for the list.
func (m *Manager) TrustBrowser(client string) (string, error) {
	token, err := randomToken(tokenBytes)
	if err != nil {
		return "", err
	}
	id, err := randomToken(12)
	if err != nil {
		return "", err
	}
	hash := m.passwordHash()
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	if m.mfa.file == nil {
		return "", ErrMFAOff
	}
	list := m.live(hash)
	if len(list) >= maxTrustedBrowsers {
		list = list[len(list)-maxTrustedBrowsers+1:] // the oldest goes
	}
	list = append(list, trustEntry{ID: id, SHA256: tokenHash(token), Factor: m.factorOf(hash), Client: client,
		Created: m.clock.Now().UTC().Truncate(time.Second)})
	if err := m.mfa.saveTrust(list); err != nil {
		return "", ErrUnavailable
	}
	return token, nil
}

// trusts says whether token is the cookie of a trusted browser.
func (m *Manager) trusts(token, passwordHash string) bool {
	if token == "" {
		return false
	}
	h := tokenHash(token)
	for _, e := range m.live(passwordHash) {
		if e.SHA256 == h {
			return true
		}
	}
	return false
}

// TrustedBrowsers lists the trusted browsers, the newest first. token is the
// cookie of the browser that asks, to mark it.
func (m *Manager) TrustedBrowsers(token string) []TrustedBrowser {
	hash := m.passwordHash()
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	list := m.live(hash)
	out := make([]TrustedBrowser, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		e := list[i]
		out = append(out, TrustedBrowser{ID: e.ID, Client: e.Client, Created: e.Created, Expires: e.Created.Add(TrustTime),
			Current: token != "" && e.SHA256 == tokenHash(token)})
	}
	return out
}

// Untrust removes one trusted browser, or all of them when id is "". It says
// whether anything was removed.
func (m *Manager) Untrust(id string) (bool, error) {
	hash := m.passwordHash()
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	list := m.live(hash)
	var keep []trustEntry
	for _, e := range list {
		if id != "" && e.ID != id {
			keep = append(keep, e)
		}
	}
	if len(keep) == len(list) {
		return false, nil
	}
	if err := m.mfa.saveTrust(keep); err != nil {
		return false, ErrUnavailable
	}
	return true, nil
}
