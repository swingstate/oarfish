package server

import (
	"context"
	"errors"
	"sync"

	"github.com/swingstate/oarfish/backend/internal/tlscert"
)

// KeyManager is the certificate manager as the runtime uses it.
type KeyManager interface {
	CertSource
	RenewForName()
	ReplaceKey(tlscert.Names) error
	SetOwnCA(on bool, names tlscert.Names) error
	Authority() []byte
	KeepKey() error
	RestoreKey() error
}

var _ KeyManager = (*tlscert.Manager)(nil)

// LANRuntime switches the LAN listeners on and off while the service runs (ADR
// 0012 N8). It builds a supervisor on Enable and closes it on Disable; the
// certificate manager is opened once, at the first Enable, so a service with
// LAN off has no key. It is what the commit-confirmed change acts on.
type LANRuntime struct {
	// Open makes the certificate manager and the supervisor around it.
	Open func(KeyManager) (*LAN, error)
	// OpenKeys opens the certificate manager.
	OpenKeys func() (KeyManager, error)
	// Context ends the supervisor with the service.
	Context context.Context

	mu     sync.Mutex
	keys   KeyManager
	lan    *LAN
	cancel context.CancelFunc
}

// Enable opens the LAN listeners; it does nothing when they are open.
func (rt *LANRuntime) Enable() error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.lan != nil {
		return nil
	}
	if rt.keys == nil {
		k, err := rt.OpenKeys()
		if err != nil {
			return err
		}
		rt.keys = k
	}
	l, err := rt.Open(rt.keys)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(rt.Context)
	rt.lan, rt.cancel = l, cancel
	l.Sync() // listeners exist when Enable returns
	go l.Run(ctx)
	return nil
}

// Disable closes the listeners and every connection they hold.
func (rt *LANRuntime) Disable() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.stopLocked()
}

func (rt *LANRuntime) stopLocked() {
	if rt.lan == nil {
		return
	}
	rt.cancel()
	rt.lan.Close()
	rt.lan, rt.cancel = nil, nil
}

// Sync makes the listeners follow at once, for example after the tailnet
// addresses changed (ADR 0012 A6). Nothing while LAN access is off.
func (rt *LANRuntime) Sync() {
	rt.mu.Lock()
	l := rt.lan
	rt.mu.Unlock()
	if l != nil {
		l.Sync()
	}
}

// Renamed makes the Host check and the certificate follow a new device name
// at once (ADR 0012 A7 H-3, H-4). No connection is closed: the key stays.
// Nothing while LAN access is off; the name is read when it goes on.
func (rt *LANRuntime) Renamed() {
	rt.mu.Lock()
	l, keys := rt.lan, rt.keys
	rt.mu.Unlock()
	if keys != nil {
		keys.RenewForName()
	}
	if l != nil {
		l.Sync()
	}
}

// TailnetAddresses are the tailnet addresses with an open listener.
func (rt *LANRuntime) TailnetAddresses() []string {
	rt.mu.Lock()
	l := rt.lan
	rt.mu.Unlock()
	if l == nil {
		return []string{}
	}
	return l.TailnetAddresses()
}

// Status is the `lan` member of /healthz.
func (rt *LANRuntime) Status() LANStatus {
	rt.mu.Lock()
	l := rt.lan
	rt.mu.Unlock()
	if l == nil {
		return NoLAN()
	}
	return l.Status()
}

// Info is what the settings page shows: the open addresses and the two
// fingerprints of the certificate in use. Empty while LAN access is off.
func (rt *LANRuntime) Info() LANInfo {
	rt.mu.Lock()
	l, keys := rt.lan, rt.keys
	rt.mu.Unlock()
	if l == nil || keys == nil {
		return LANInfo{}
	}
	info := LANInfo{Addresses: l.Status().Addresses}
	info.CertSHA256, info.KeySHA256 = keys.Fingerprints()
	if der := keys.Authority(); der != nil {
		info.CASHA256 = tlscert.CertFingerprint(der)
	}
	return info
}

// NewKey makes a new key and certificate and ends every connection, so that
// none goes on with the old certificate.
func (rt *LANRuntime) NewKey() error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.lan == nil || rt.keys == nil {
		return errors.New("LAN access is off")
	}
	rt.lan.Close()
	err := rt.keys.ReplaceKey(rt.lan.Names())
	// Closed again: the supervisor's own pass may have opened a listener between
	// the first Close and the new key.
	rt.lan.Close()
	rt.lan.Sync()
	return err
}

// KeepKey deletes the old pair.
func (rt *LANRuntime) KeepKey() error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.keys == nil {
		return nil
	}
	return rt.keys.KeepKey()
}

// RestoreKey puts the old pair back and ends every connection.
func (rt *LANRuntime) RestoreKey() error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.keys == nil {
		return nil
	}
	if rt.lan != nil {
		rt.lan.Close()
	}
	err := rt.keys.RestoreKey()
	if rt.lan != nil {
		rt.lan.Close()
		rt.lan.Sync()
	}
	return err
}

// Shutdown closes the listeners gracefully at the end of the service.
func (rt *LANRuntime) Shutdown(ctx context.Context) error {
	rt.mu.Lock()
	l := rt.lan
	if l != nil {
		rt.cancel()
		rt.lan, rt.cancel = nil, nil
	}
	rt.mu.Unlock()
	if l == nil {
		return nil
	}
	return l.Shutdown(ctx)
}

// OwnCA says whether the own certificate authority is on (ADR 0012 A9).
func (rt *LANRuntime) OwnCA() bool { return rt.Authority() != nil }

// Authority is the certificate of the own authority (DER), or nil while it is
// off or LAN access is off.
func (rt *LANRuntime) Authority() []byte {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.lan == nil || rt.keys == nil {
		return nil
	}
	return rt.keys.Authority()
}

// SetOwnCA switches the authority. New connections get the new certificate;
// open ones stay, so the page can show what to do next.
func (rt *LANRuntime) SetOwnCA(on bool) error {
	rt.mu.Lock()
	l, keys := rt.lan, rt.keys
	rt.mu.Unlock()
	if l == nil || keys == nil {
		return errors.New("LAN access is off")
	}
	return keys.SetOwnCA(on, l.Names())
}
