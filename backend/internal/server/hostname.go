package server

import (
	"context"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/hostname"
	"github.com/swingstate/oarfish/backend/internal/lanset"
	"github.com/swingstate/oarfish/backend/internal/updater"
)

// The device name (ADR 0012 A7, ADR 0014 A9, ONB2). The person changes it on
// the page; the root side sets it with the system's own program; this part
// sends the three operations and lets the service follow:
//
//   - the service has its own copy of the kernel's name, which does not follow
//     a change, so after every operation it takes the static name the system
//     has just written (H-1). Nothing is restarted, sessions stay;
//   - the Host check and the certificate follow at once (H-3, H-4);
//   - the name is given to the broker and to nobody else: no log line, no
//     audit entry and no error text of this part carries one.

// The reasons why the name cannot be changed here. The page has a text for
// each and shows the name without the button.
const (
	HostnameBrokerUnavailable = "broker_unavailable"
	HostnameNeedsComponentSet = "needs_component_set"
	HostnameNotSupported      = "not_supported"
)

// HostnameProgram is the system's program the root side uses. The service
// only looks whether it exists.
const HostnameProgram = "/usr/bin/hostnamectl"

// The two signs the dialog uses, by a stat only: a responder for
// <name>.local runs (ADR 0012 A7 H-5), and a Tailscale daemon runs (H-7).
const (
	responderSocket = "/run/avahi-daemon/socket"
	tailscaleSocket = "/run/tailscale/tailscaled.sock"
)

// HostnameConfig configures DeviceName.
type HostnameConfig struct {
	Broker brokerclient.HostnameAPI
	// Current holds the name the service uses after an operation; StaticPath
	// is the file it is taken from (hostname.StaticPath).
	Current    *hostname.Current
	StaticPath string
	// Kernel is the name from the start of the service, for the page, until
	// Current holds one.
	Kernel func() string
	// Changed is called after the name the service uses changed, so that the
	// Host check and the certificate follow (LANRuntime.Renamed). May be nil.
	Changed func()
	// Exists says that a path exists; default a stat. Tests replace it.
	Exists func(path string) bool
	// Timeout bounds one operation; default brokerclient.HostnameDeadline.
	Timeout time.Duration
	NewID   func() string
	Log     func(msg string, args ...any)
}

// DeviceName is the lanset.Names of the service.
type DeviceName struct {
	cfg HostnameConfig

	mu       sync.Mutex
	reason   string
	reasonAt time.Time
}

var _ lanset.Names = (*DeviceName)(nil)

// NewDeviceName returns the part.
func NewDeviceName(cfg HostnameConfig) *DeviceName {
	if cfg.StaticPath == "" {
		cfg.StaticPath = hostname.StaticPath
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = brokerclient.HostnameDeadline
	}
	if cfg.Exists == nil {
		cfg.Exists = func(path string) bool { _, err := os.Lstat(path); return err == nil }
	}
	if cfg.Changed == nil {
		cfg.Changed = func() {}
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	return &DeviceName{cfg: cfg}
}

// Name is the device name the service uses now.
func (d *DeviceName) Name() string {
	if name, ok := d.cfg.Current.Name(); ok {
		return name
	}
	if d.cfg.Kernel == nil {
		return ""
	}
	return d.cfg.Kernel()
}

// Reason is why the name cannot be changed here, or "": the broker answers
// and names the three operations (ORB-GEN-004), and the system has the
// program. It is kept for 15 s, so that a page does not ask the broker with
// every load.
func (d *DeviceName) Reason(ctx context.Context) string {
	d.mu.Lock()
	if !d.reasonAt.IsZero() && time.Since(d.reasonAt) < 15*time.Second {
		r := d.reason
		d.mu.Unlock()
		return r
	}
	d.mu.Unlock()
	r := d.check(ctx)
	d.mu.Lock()
	d.reason, d.reasonAt = r, time.Now()
	d.mu.Unlock()
	return r
}

func (d *DeviceName) check(ctx context.Context) string {
	b := d.cfg.Broker
	if b == nil || !b.Available() {
		return HostnameBrokerUnavailable
	}
	st, code := b.Status(ctx, d.cfg.NewID())
	if code != brokerclient.CodeSuccess {
		return HostnameBrokerUnavailable
	}
	for _, op := range []string{brokerclient.OpHostnameSet, brokerclient.OpHostnameRevert, brokerclient.OpHostnameConfirm} {
		if !slices.Contains(st.Operations, op) {
			return HostnameNeedsComponentSet
		}
	}
	if !d.cfg.Exists(HostnameProgram) {
		return HostnameNotSupported
	}
	return ""
}

// Responder says that the system's responder for <name>.local runs; Tailscale
// that a Tailscale daemon runs.
func (d *DeviceName) Responder() bool { return d.cfg.Exists(responderSocket) }
func (d *DeviceName) Tailscale() bool { return d.cfg.Exists(tailscaleSocket) }

// follow takes the static name and lets the listeners follow.
func (d *DeviceName) follow() {
	if err := d.cfg.Current.Take(d.cfg.StaticPath); err != nil {
		// The error of the read names the file, never a name.
		d.cfg.Log("the device name could not be read after the change")
	}
	d.cfg.Changed()
}

func (d *DeviceName) available() bool { return d.cfg.Broker != nil && d.cfg.Broker.Available() }

// Set sends system.hostname_set. A root side that still keeps a name from an
// earlier change, which the service no longer waits for, is told to forget it
// first, once. After an answer that does not say whether the name was set,
// the name from before is asked back, and the service follows what the system
// holds either way.
func (d *DeviceName) Set(grant, cid, name string) error {
	if !d.available() {
		return &lanset.NameError{Code: lanset.NameUnavailable}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*d.cfg.Timeout)
	defer cancel()
	code, retry := d.cfg.Broker.HostnameSet(ctx, name, grant, cid)
	if code == brokerclient.CodeHostnamePending {
		if c := d.cfg.Broker.HostnameConfirm(ctx, d.cfg.NewID()); c == brokerclient.CodeSuccess || c == brokerclient.CodeAlreadyInState {
			code, retry = d.cfg.Broker.HostnameSet(ctx, name, grant, cid)
		}
	}
	switch code {
	case brokerclient.CodeSuccess:
		d.follow()
		return nil
	case brokerclient.CodeOperationUnknown, brokerclient.CodeHostnameUnsupported:
		return &lanset.NameError{Code: lanset.NameUnavailable}
	case brokerclient.CodeHostnameInvalid, brokerclient.CodeBadRequest, brokerclient.CodeAlreadyInState, brokerclient.CodeAdminRequired,
		brokerclient.CodeBusy, brokerclient.CodeHostnamePending:
		// Refused before anything changed.
		return &lanset.NameError{Code: string(code)}
	case brokerclient.CodeRateLimited:
		return &lanset.NameError{Code: string(code), RetryAfter: retry}
	}
	// The worker failed or its end is not known.
	d.cfg.Log("the device name could not be changed", "code", string(code))
	if c := d.cfg.Broker.HostnameRevert(ctx, d.cfg.NewID()); c != brokerclient.CodeSuccess && c != brokerclient.CodeAlreadyInState {
		d.cfg.Log("the device name from before could not be asked back", "code", string(c))
	}
	d.follow()
	return &lanset.NameError{Code: "hostname_failed"}
}

// Revert sends system.hostname_revert. A root side that keeps no name from
// before has nothing to bring back: the name is the one from before. cid is the
// ID of the change, which the audit log keeps. The root side takes an ID for
// one worker operation only and refuses it a second time, so the call gets its
// own, and the log line ties the two together.
func (d *DeviceName) Revert(cid string) error {
	if !d.available() {
		return &lanset.NameError{Code: lanset.NameUnavailable}
	}
	ctx, cancel := context.WithTimeout(context.Background(), d.cfg.Timeout)
	defer cancel()
	own := d.cfg.NewID()
	d.cfg.Log("the device name from before is asked back", "change", cid, "cid", own)
	code := d.cfg.Broker.HostnameRevert(ctx, own)
	d.follow()
	if code != brokerclient.CodeSuccess && code != brokerclient.CodeAlreadyInState {
		return &lanset.NameError{Code: string(code)}
	}
	return nil
}

// Confirm sends system.hostname_confirm.
func (d *DeviceName) Confirm(cid string) error {
	if !d.available() {
		return &lanset.NameError{Code: lanset.NameUnavailable}
	}
	ctx, cancel := context.WithTimeout(context.Background(), d.cfg.Timeout)
	defer cancel()
	if code := d.cfg.Broker.HostnameConfirm(ctx, cid); code != brokerclient.CodeSuccess && code != brokerclient.CodeAlreadyInState {
		return &lanset.NameError{Code: string(code)}
	}
	return nil
}

// HostnameUpdates is what the route needs of the updater: no rename while an
// update runs (ADR 0014 A9).
type HostnameUpdates interface {
	Activity(ctx context.Context) updater.Activity
}

// WithHostname enables the change of the device name on the settings routes.
// Without it the settings answer carries no hostname member and the operation
// is refused.
func WithHostname(d *DeviceName, updates HostnameUpdates) Option {
	return func(cfg *config) { cfg.deviceName, cfg.nameUpdates = d, updates }
}

// hostnameView is the hostname member of the settings answer.
type hostnameView struct {
	Name string `json:"name"`
	// Reason is why the name cannot be changed here, "" when it can.
	Reason string `json:"reason"`
	// Local: a responder for <name>.local runs. Tailscale: a Tailscale
	// daemon runs, so the name in the tailnet follows.
	Local     bool `json:"local"`
	Tailscale bool `json:"tailscale"`
}

func (a *settingsAPI) hostnameView(r *http.Request) *hostnameView {
	d := a.cfg.deviceName
	if d == nil {
		return nil
	}
	return &hostnameView{Name: d.Name(), Reason: d.Reason(r.Context()), Local: d.Responder(), Tailscale: d.Tailscale()}
}

// updateRunning says that an update is active now.
func (a *settingsAPI) updateRunning(r *http.Request) bool {
	if a.cfg.nameUpdates == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), updateCheckTimeout)
	defer cancel()
	return a.cfg.nameUpdates.Activity(ctx).Running
}
