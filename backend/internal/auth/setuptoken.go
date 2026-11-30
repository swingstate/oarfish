package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// setupTokenBytes is 128 bits (ADR 0009, E5).
const setupTokenBytes = 16

// SetupToken is the one-time secret that proves access to the device during
// first start. It exists only while there is no account. Its value is in this
// struct and in the 0600 file; it is never logged.
type SetupToken struct {
	path  string
	value string // lower-case hex
}

// SetupTokenPath is the token file below a state directory.
func SetupTokenPath(stateDir string) string { return filepath.Join(stateDir, SetupTokenName) }

// NewSetupToken returns the setup token of this device. The token is kept
// until the setup is done (ADR 0012 N4, amending ADR 0009 E5): a valid token
// file is read and reused, so a restart or a reboot between the installer and
// the first visit does not invalidate the link. A missing, unreadable or
// malformed file gets a fresh token.
func NewSetupToken(stateDir string) (*SetupToken, error) {
	path := SetupTokenPath(stateDir)
	exists, err := securefile.CheckFile(path)
	if err != nil {
		return nil, err
	}
	if exists {
		if data, err := os.ReadFile(path); err == nil {
			if v := strings.TrimSpace(string(data)); validTokenValue(v) {
				return &SetupToken{path: path, value: v}, nil
			}
		}
	}
	removeStaleTemps(stateDir, SetupTokenName)
	raw := make([]byte, setupTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	t := &SetupToken{path: path, value: hex.EncodeToString(raw)}
	if err := securefile.WriteAtomic(path, []byte(t.value+"\n")); err != nil {
		return nil, err
	}
	return t, nil
}

// validTokenValue is the form NewSetupToken writes: 32 lower-case hex digits.
func validTokenValue(v string) bool {
	if len(v) != 2*setupTokenBytes {
		return false
	}
	for _, c := range v {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// RemoveSetupToken deletes a stale token file (an account exists).
func RemoveSetupToken(stateDir string) error {
	path := SetupTokenPath(stateDir)
	if _, err := securefile.CheckFile(path); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Matches compares a candidate in constant time. Surrounding white space and
// upper-case hex digits are accepted, since the value is copied by hand.
func (t *SetupToken) Matches(candidate string) bool {
	c := strings.ToLower(strings.TrimSpace(candidate))
	return subtle.ConstantTimeCompare([]byte(c), []byte(t.value)) == 1
}

// Remove deletes the token file after a successful setup.
func (t *SetupToken) Remove() error {
	if err := os.Remove(t.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return securefile.SyncDir(filepath.Dir(t.path))
}
