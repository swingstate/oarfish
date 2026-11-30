package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// The device cookie (ADR 0012 N6, TR1c-2). It proves only "this browser signed
// in here before" and grants nothing but the lane L1. Its value is a random
// 128-bit id, a dot, and the HMAC-SHA-256 of the id under a key that only the
// service has (auth/device-key). A password change replaces the key and so
// voids every device cookie.
const (
	DeviceKeyName = "device-key"
	// DeviceMaxAge is the lifetime of the cookie, renewed at every sign-in.
	DeviceMaxAge = 180 * 24 * time.Hour

	deviceIDBytes  = 16
	deviceKeyBytes = 32
	deviceMACHex   = 2 * sha256.Size
	deviceIDHex    = 2 * deviceIDBytes
)

// ParseDeviceCookie splits a cookie value into its id (hex) and MAC. It checks
// the form only: exactly 32 and 64 lower-case hex digits around one dot.
func ParseDeviceCookie(v string) (id string, mac []byte, ok bool) {
	if len(v) != deviceIDHex+1+deviceMACHex || v[deviceIDHex] != '.' {
		return "", nil, false
	}
	id = v[:deviceIDHex]
	if !lowerHex(id) || !lowerHex(v[deviceIDHex+1:]) {
		return "", nil, false
	}
	mac, err := hex.DecodeString(v[deviceIDHex+1:])
	if err != nil {
		return "", nil, false
	}
	return id, mac, true
}

func lowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// parseDeviceKey reads the key file: 64 lower-case hex digits and an optional
// line feed.
func parseDeviceKey(data []byte) ([]byte, bool) {
	if n := len(data); n == 2*deviceKeyBytes+1 && data[n-1] == '\n' {
		data = data[:n-1]
	}
	if len(data) != 2*deviceKeyBytes || !lowerHex(string(data)) {
		return nil, false
	}
	key, err := hex.DecodeString(string(data))
	return key, err == nil
}

type deviceKey struct {
	path string
	mu   sync.RWMutex
	key  []byte
}

// openDeviceKey reads auth/device-key. A missing, malformed or badly protected
// file gets a new key (which voids the cookies; it grants nothing else). The
// file is written atomically, 0600, owned by the service user.
func openDeviceKey(authDir string) (*deviceKey, error) {
	d := &deviceKey{path: filepath.Join(authDir, DeviceKeyName)}
	removeStaleTemps(authDir, DeviceKeyName)
	if ok, err := securefile.CheckFile(d.path); err == nil && ok {
		if data, err := os.ReadFile(d.path); err == nil {
			if key, ok := parseDeviceKey(data); ok {
				d.key = key
				return d, nil
			}
		}
	}
	return d, d.replace()
}

// replace makes and stores a new key.
func (d *deviceKey) replace() error {
	key := make([]byte, deviceKeyBytes)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	if err := securefile.WriteAtomic(d.path, []byte(hex.EncodeToString(key)+"\n")); err != nil {
		return err
	}
	d.mu.Lock()
	d.key = key
	d.mu.Unlock()
	return nil
}

func (d *deviceKey) mac(id string) []byte {
	d.mu.RLock()
	defer d.mu.RUnlock()
	h := hmac.New(sha256.New, d.key)
	h.Write([]byte(id))
	return h.Sum(nil)
}

// verify returns the id of a cookie value whose MAC is right. A forged,
// truncated or malformed value is no cookie.
func (d *deviceKey) verify(v string) (string, bool) {
	id, mac, ok := ParseDeviceCookie(v)
	if !ok || !hmac.Equal(mac, d.mac(id)) {
		return "", false
	}
	return id, true
}

// DeviceID returns the id of a verified device cookie value.
func (m *Manager) DeviceID(value string) (string, bool) { return m.device.verify(value) }

// IssueDevice returns the value of a device cookie for the browser that just
// signed in. A cookie it already has keeps its id; any other browser gets a
// new one.
func (m *Manager) IssueDevice(prev string) (string, error) {
	id, ok := m.device.verify(prev)
	if !ok {
		raw := make([]byte, deviceIDBytes)
		if _, err := rand.Read(raw); err != nil {
			return "", err
		}
		id = hex.EncodeToString(raw)
	}
	return id + "." + hex.EncodeToString(m.device.mac(id)), nil
}
