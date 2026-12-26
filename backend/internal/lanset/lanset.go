// Package lanset changes the LAN setting with a commit-confirmed change (ADR
// 0012 N8). The service keeps the timer. A change is written to settings.json
// together with the previous value and a pending record, applied, and taken back
// after 3 minutes on the monotonic clock unless a signed-in session with the
// administration mode confirms it over a path that exists after the change. At
// every start a pending record is rolled back before any listener opens, so a
// crash, a restart or a reboot cannot make a change permanent. No root process
// is involved: the service opens its own sockets.
package lanset

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/settings"
	"github.com/swingstate/oarfish/backend/internal/tlscert"
)

// Window is how long a change waits for its confirmation (N8).
const Window = 3 * time.Minute

// Network is what a change acts on: the LAN listeners of the running service.
type Network interface {
	// Enable opens the LAN listeners (idempotent); Disable closes them and the
	// connections they hold.
	Enable() error
	Disable()
	// NewKey replaces the key and the certificate and keeps the old pair beside
	// them; no connection may go on with the old certificate. KeepKey deletes the
	// old pair, RestoreKey brings it back and ends the connections again.
	NewKey() error
	KeepKey() error
	RestoreKey() error
	// OwnCA and SetOwnCA are the own certificate authority (ADR 0012 A9).
	OwnCA() bool
	SetOwnCA(on bool) error
}

// Tailnet is what a change of the tailnet setting acts on (ADR 0012 A6 T-5 to
// T-7): the daemon's shield and the tailnet listeners. Available says why the
// setting cannot be switched on now, or nil. Open brings the shield down with
// the grant of the person's administration mode and lets the listeners open;
// Close closes the listeners and brings the shield up, and needs no grant.
type Tailnet interface {
	Available() error
	Open(grant string) error
	Close() error
}

// Names is what a change of the device name acts on (ADR 0012 A7 H-2): the
// three operations of the root side (ADR 0014 A9) and, after each, the name the
// service uses and its certificate. Set sends the new name with the grant of
// the person's administration mode; an error means that the name was not
// changed. Revert brings the name from before back and needs no grant; an
// error means that the new name stays. Confirm lets the root side forget the
// name from before.
type Names interface {
	Set(grant, cid, name string) error
	Revert(cid string) error
	Confirm(cid string) error
}

// NameError is why the device name was not changed; Code is a fixed word that
// the server maps to a typed answer, RetryAfter is set with a limit.
type NameError struct {
	Code       string
	RetryAfter int
}

func (e *NameError) Error() string { return "the device name was not changed: " + e.Code }

// NameUnavailable is the code of a NameError when the function is not there:
// no broker, or one without the operations.
const NameUnavailable = "hostname_unavailable"

// Config configures a Controller.
type Config struct {
	StateDir string
	Clock    clock.Clock
	Net      Network
	// Tailnet is nil in a build without it; then the setting is never on.
	Tailnet Tailnet
	// Names is nil in a build without the change of the device name.
	Names Names
	Audit func(audit.Event)
	Log   func(msg string, args ...any)
}

// Who is the request behind a call.
type Who struct {
	User string
	CID  string
	// FromLAN says that the request arrived over a LAN listener (a tailnet
	// listener is one too); FromTailnet that it arrived over a tailnet
	// listener.
	FromLAN     bool
	FromTailnet bool
	// Grant is the grant of the administration mode of the session, for a
	// change that the broker checks itself (tailnet on).
	Grant string
}

// The refusals. The server maps each to a typed answer.
var (
	ErrPending        = errors.New("another change waits for its confirmation")
	ErrNothingPending = errors.New("no change waits for a confirmation")
	ErrPathRequired   = errors.New("this change needs a session that did not arrive over the LAN")
	ErrAlreadyInState = errors.New("the setting already has this value")
	ErrLANOff         = errors.New("LAN access is off")
	ErrStorage        = errors.New("the setting could not be written")
	ErrApply          = errors.New("the change could not be applied")
	// ErrTailnetOn: LAN access cannot go off while tailnet access is on.
	ErrTailnetOn = errors.New("tailnet access is on")
)

// UnavailableError says why tailnet access cannot be switched on now; Reason
// is a fixed word for the page.
type UnavailableError struct{ Reason string }

func (e *UnavailableError) Error() string { return "tailnet access is not available: " + e.Reason }

// PendingView is a change that waits.
type PendingView struct {
	Kind      string
	Remaining time.Duration
}

// State is what the API shows.
type State struct {
	LAN     bool
	Pending *PendingView
	Notice  *settings.Notice
	// UpdateNotice says that the update notice is on (D-C119).
	UpdateNotice bool
	// Tailnet says that access through the tailnet is on (ADR 0012 A6 T-5).
	Tailnet bool
}

// Controller holds the setting and the one pending change.
type Controller struct {
	cfg Config

	mu       sync.Mutex
	cur      settings.Settings
	next     uint64 // id of the next timer, so that a stale timer does nothing
	live     *live
	tlsDir   string
	loadErr  error
	rollback bool // a pending change was rolled back by Open
}

type live struct {
	id       uint64
	kind     string
	previous bool
	user     string
	cid      string
	deadline time.Time
	timer    clock.Timer
}

// Open reads the settings and rolls a pending change back. It opens no listener
// and calls nothing on the Network: the caller opens listeners afterwards, from
// State().LAN. A file that cannot be read is LAN off, and the error says why in
// the log.
func Open(cfg Config) (*Controller, error) {
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	if cfg.Audit == nil {
		cfg.Audit = func(audit.Event) {}
	}
	c := &Controller{cfg: cfg, tlsDir: filepath.Join(cfg.StateDir, "tls")}
	st, err := settings.Load(cfg.StateDir)
	if err != nil {
		c.loadErr = err
		cfg.Log("the settings file is not usable; LAN access stays off", "error", err.Error())
		// A doubtful file switches no network side on, and that includes the
		// automatic request of the update notice.
		c.cur.UpdateNoticeOff = true
		return c, nil
	}
	c.cur = st
	if p := st.Pending; p != nil {
		c.rollBackAtStart(p)
	} else if tlscert.HasOldKey(c.tlsDir) {
		// A confirmation wrote the setting and stopped before it deleted the old
		// key: the change was confirmed.
		_ = tlscert.DropOldKey(c.tlsDir)
	}
	return c, nil
}

// LoadError is why the settings file was not used, or nil.
func (c *Controller) LoadError() error { return c.loadErr }

// RolledBackAtStart says that Open took a pending change back.
func (c *Controller) RolledBackAtStart() bool { return c.rollback }

func (c *Controller) rollBackAtStart(p *settings.Pending) {
	c.rollback = true
	cid := newCorrelationID()
	kind := p.Kind
	switch p.Kind {
	case settings.KindCertificate:
		if _, err := tlscert.RestoreKeyFiles(c.tlsDir); err != nil {
			c.cfg.Log("the old certificate could not be put back", "error", err.Error())
		}
	case settings.KindHostname:
		// Before any listener opens (ADR 0012 A7 H-2 item 5). A root side
		// that cannot do it leaves the new name, and the notice says so.
		if !c.revertName(cid) {
			kind = settings.KindHostnameKept
		}
	}
	next := c.cur
	next.Pending, next.Notice = nil, &settings.Notice{Kind: kind, At: c.cfg.Clock.Now()}
	if settings.IsTailnetKind(p.Kind) {
		next.Tailnet = p.Previous
	} else {
		next.LAN = p.Previous
	}
	if err := settings.Save(c.cfg.StateDir, next); err != nil {
		// The record stays and the next start rolls back again. This run uses the
		// previous value either way.
		c.cfg.Log("the rollback could not be written", "error", err.Error())
	}
	c.cur = next
	result := audit.RolledBack
	if kind == settings.KindHostnameKept {
		result = audit.RollbackFailed
	}
	c.cfg.Audit(audit.Event{User: audit.NoUser, Action: audit.SettingRolledBack, Target: Target(p.Kind), Result: result, CorrelationID: cid})
}

// revertName asks the root side for the name from before. False: the new name
// stays.
func (c *Controller) revertName(cid string) bool {
	if c.cfg.Names == nil {
		c.cfg.Log("the device name could not be taken back: the function is not there")
		return false
	}
	if err := c.cfg.Names.Revert(cid); err != nil {
		c.cfg.Log("the device name could not be taken back", "error", err.Error())
		return false
	}
	return true
}

// Target is the audit target of a change of this kind.
func Target(kind string) audit.Target {
	switch kind {
	case settings.KindLANOn, settings.KindLANOff:
		return audit.TargetSettingsLAN
	case settings.KindCertificate:
		return audit.TargetSettingsCertificate
	case settings.KindTailnetOn:
		return audit.TargetSettingsTailnet
	case settings.KindHostname, settings.KindHostnameKept:
		return audit.TargetSettingsHostname
	}
	return audit.TargetSettings
}

// newCorrelationID is 16 random hexadecimal digits for the rollback at start,
// which no request started.
func newCorrelationID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0000000000000000"
	}
	return hex.EncodeToString(b[:])
}

// State is the setting now.
func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := State{LAN: c.cur.LAN, Notice: c.cur.Notice, UpdateNotice: !c.cur.UpdateNoticeOff, Tailnet: c.cur.Tailnet}
	if l := c.live; l != nil {
		rem := l.deadline.Sub(c.cfg.Clock.Now())
		if rem < 0 {
			rem = 0
		}
		st.Pending = &PendingView{Kind: l.kind, Remaining: rem}
	}
	return st
}

func (c *Controller) record(w Who, a audit.Action, t audit.Target, r audit.Result) {
	c.cfg.Audit(audit.Event{User: w.User, Action: a, Target: t, Result: r, CorrelationID: w.CID})
}

// SetLAN switches LAN access on or off. The change waits for its confirmation.
func (c *Controller) SetLAN(w Who, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.live != nil {
		c.record(w, audit.SettingChanged, audit.TargetSettingsLAN, audit.Pending)
		return ErrPending
	}
	if c.cur.LAN == on {
		c.record(w, audit.SettingChanged, audit.TargetSettingsLAN, audit.AlreadyInState)
		return ErrAlreadyInState
	}
	if !on && w.FromLAN {
		// From a LAN session the confirmation could never arrive (N8).
		c.record(w, audit.SettingChanged, audit.TargetSettingsLAN, audit.PathRequired)
		return ErrPathRequired
	}
	if !on && c.cur.Tailnet {
		// The tailnet listeners live with the LAN ones; switching LAN off would
		// leave the shield down with nothing of Oarfish behind it.
		c.record(w, audit.SettingChanged, audit.TargetSettingsLAN, audit.AlreadyInState)
		return ErrTailnetOn
	}
	kind := settings.KindLANOn
	if !on {
		kind = settings.KindLANOff
	}
	prev := c.cur
	next := prev
	next.LAN, next.Pending = on, &settings.Pending{Kind: kind, Previous: prev.LAN}
	if err := settings.Save(c.cfg.StateDir, next); err != nil {
		c.record(w, audit.SettingChanged, audit.TargetSettingsLAN, audit.Failed)
		return ErrStorage
	}
	if on {
		if err := c.cfg.Net.Enable(); err != nil {
			c.cfg.Log("LAN access could not be switched on", "error", err.Error())
			c.cfg.Net.Disable()
			c.restoreFile(prev)
			c.record(w, audit.SettingChanged, audit.TargetSettingsLAN, audit.Failed)
			return ErrApply
		}
	} else {
		c.cfg.Net.Disable()
	}
	c.cur = next
	c.start(w, kind, prev.LAN)
	c.record(w, audit.SettingChanged, audit.TargetSettingsLAN, audit.Success)
	return nil
}

// NewCertificate replaces the key and the certificate. The old pair stays beside
// the new one until the confirmation.
func (c *Controller) NewCertificate(w Who) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.live != nil {
		c.record(w, audit.SettingChanged, audit.TargetSettingsCertificate, audit.Pending)
		return ErrPending
	}
	if !c.cur.LAN {
		c.record(w, audit.SettingChanged, audit.TargetSettingsCertificate, audit.AlreadyInState)
		return ErrLANOff
	}
	prev := c.cur
	next := prev
	next.LAN, next.Pending = true, &settings.Pending{Kind: settings.KindCertificate, Previous: true}
	if err := settings.Save(c.cfg.StateDir, next); err != nil {
		c.record(w, audit.SettingChanged, audit.TargetSettingsCertificate, audit.Failed)
		return ErrStorage
	}
	if err := c.cfg.Net.NewKey(); err != nil {
		c.cfg.Log("the new certificate could not be made", "error", err.Error())
		c.restoreFile(prev)
		c.record(w, audit.SettingChanged, audit.TargetSettingsCertificate, audit.Failed)
		return ErrApply
	}
	c.cur = next
	c.start(w, settings.KindCertificate, true)
	c.record(w, audit.SettingChanged, audit.TargetSettingsCertificate, audit.Success)
	return nil
}

// SetOwnCA switches the own certificate authority (ADR 0012 A9). It waits for
// no confirmation: whatever the browser thinks of the certificate, the person
// can pass its warning and switch back, so nobody is locked out.
func (c *Controller) SetOwnCA(w Who, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := audit.TargetSettingsCertificate
	if c.live != nil {
		c.record(w, audit.SettingChanged, t, audit.Pending)
		return ErrPending
	}
	if !c.cur.LAN {
		c.record(w, audit.SettingChanged, t, audit.AlreadyInState)
		return ErrLANOff
	}
	if c.cfg.Net.OwnCA() == on {
		c.record(w, audit.SettingChanged, t, audit.AlreadyInState)
		return ErrAlreadyInState
	}
	if err := c.cfg.Net.SetOwnCA(on); err != nil {
		c.cfg.Log("the certificate authority could not be switched", "error", err.Error())
		c.record(w, audit.SettingChanged, t, audit.Failed)
		return ErrApply
	}
	c.record(w, audit.SettingChanged, t, audit.Success)
	return nil
}

// restoreFile writes the value from before a change that did not start.
func (c *Controller) restoreFile(prev settings.Settings) {
	prev.Pending = nil
	if err := settings.Save(c.cfg.StateDir, prev); err != nil {
		c.cfg.Log("the setting could not be written back", "error", err.Error())
	}
}

// start arms the timer. Callers hold c.mu.
func (c *Controller) start(w Who, kind string, previous bool) {
	c.next++
	l := &live{id: c.next, kind: kind, previous: previous, user: w.User, cid: w.CID, deadline: c.cfg.Clock.Now().Add(Window)}
	id := l.id
	l.timer = c.cfg.Clock.AfterFunc(Window, func() { c.expire(id) })
	c.live = l
}

// Confirm keeps the change. It must come from a signed-in session with the
// administration mode (the caller checks both) over a path that exists after
// the change: after LAN off that is not a LAN listener.
func (c *Controller) Confirm(w Who) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.live
	if l == nil {
		return ErrNothingPending
	}
	if l.kind == settings.KindLANOff && w.FromLAN {
		c.record(w, audit.SettingConfirmed, Target(l.kind), audit.PathRequired)
		return ErrPathRequired
	}
	kept := c.cur
	kept.Pending, kept.Notice = nil, nil
	if err := settings.Save(c.cfg.StateDir, kept); err != nil {
		c.record(w, audit.SettingConfirmed, Target(l.kind), audit.Failed)
		return ErrStorage
	}
	l.timer.Stop()
	c.live = nil
	c.cur = kept
	switch l.kind {
	case settings.KindCertificate:
		if err := c.cfg.Net.KeepKey(); err != nil {
			c.cfg.Log("the old certificate could not be deleted", "error", err.Error())
		}
	case settings.KindHostname:
		// The change is confirmed with the settings file. A root side that
		// still keeps the name from before is told again with the next change.
		if err := c.cfg.Names.Confirm(w.CID); err != nil {
			c.cfg.Log("the root side still keeps the device name from before", "error", err.Error())
		}
	}
	c.record(w, audit.SettingConfirmed, Target(l.kind), audit.Success)
	return nil
}

// expire takes the change back when its 3 minutes are over.
func (c *Controller) expire(id uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.live
	if l == nil || l.id != id {
		return
	}
	notice, result := l.kind, audit.RolledBack
	switch l.kind {
	case settings.KindLANOn:
		c.cfg.Net.Disable()
	case settings.KindLANOff:
		if err := c.cfg.Net.Enable(); err != nil {
			c.cfg.Log("LAN access could not be switched on again", "error", err.Error())
		}
	case settings.KindCertificate:
		if err := c.cfg.Net.RestoreKey(); err != nil {
			c.cfg.Log("the old certificate could not be put back", "error", err.Error())
		}
	case settings.KindTailnetOn:
		if err := c.cfg.Tailnet.Close(); err != nil {
			c.cfg.Log("the shield of the tailnet could not be brought up", "error", err.Error())
		}
	case settings.KindHostname:
		if !c.revertName(l.cid) {
			notice, result = settings.KindHostnameKept, audit.RollbackFailed
		}
	}
	next := c.cur
	next.Pending, next.Notice = nil, &settings.Notice{Kind: notice, At: c.cfg.Clock.Now()}
	if settings.IsTailnetKind(l.kind) {
		next.Tailnet = l.previous
	} else {
		next.LAN = l.previous
	}
	if err := settings.Save(c.cfg.StateDir, next); err != nil {
		// The pending record stays; the next start rolls back again.
		c.cfg.Log("the rollback could not be written", "error", err.Error())
	}
	c.cur = next
	c.live = nil
	c.record(Who{User: l.user, CID: l.cid}, audit.SettingRolledBack, Target(l.kind), result)
}

// SetHostname changes the device name (ADR 0012 A7 H-2). The change waits for
// its confirmation, which may come over any path. The caller has checked the
// name against the rule and the administration mode of the session; the root
// side checks both again. The name is given to the root side and is never
// written to the settings file, the audit log or a log line.
func (c *Controller) SetHostname(w Who, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := audit.TargetSettingsHostname
	if c.live != nil {
		c.record(w, audit.SettingChanged, t, audit.Pending)
		return ErrPending
	}
	if c.cfg.Names == nil {
		c.record(w, audit.SettingChanged, t, audit.Unavailable)
		return &NameError{Code: NameUnavailable}
	}
	prev := c.cur
	next := prev
	next.Pending = &settings.Pending{Kind: settings.KindHostname, Previous: prev.LAN}
	if err := settings.Save(c.cfg.StateDir, next); err != nil {
		c.record(w, audit.SettingChanged, t, audit.Failed)
		return ErrStorage
	}
	if err := c.cfg.Names.Set(w.Grant, w.CID, name); err != nil {
		c.restoreFile(prev)
		result := audit.Failed
		var ne *NameError
		if errors.As(err, &ne) {
			switch ne.Code {
			case "already_in_state":
				result = audit.AlreadyInState
			case "rate_limited":
				result = audit.RateLimited
			case "admin_required":
				result = audit.AdminRequired
			case NameUnavailable:
				result = audit.Unavailable
			}
		}
		c.record(w, audit.SettingChanged, t, result)
		return err
	}
	c.cur = next
	c.start(w, settings.KindHostname, prev.LAN)
	c.record(w, audit.SettingChanged, t, audit.Success)
	return nil
}

// SetTailnet switches access through the tailnet on or off (ADR 0012 A6
// T-5). On needs LAN access on and a Tailscale that Oarfish manages, and waits
// for its confirmation; it may be confirmed over any path. Off is applied at
// once and is refused over the tailnet: the person would cut the session that
// asks.
func (c *Controller) SetTailnet(w Who, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := audit.TargetSettingsTailnet
	if c.live != nil {
		c.record(w, audit.SettingChanged, t, audit.Pending)
		return ErrPending
	}
	if c.cur.Tailnet == on {
		c.record(w, audit.SettingChanged, t, audit.AlreadyInState)
		return ErrAlreadyInState
	}
	if c.cfg.Tailnet == nil {
		c.record(w, audit.SettingChanged, t, audit.Failed)
		return &UnavailableError{Reason: "not_built"}
	}
	if !on {
		if w.FromTailnet {
			c.record(w, audit.SettingChanged, t, audit.PathRequired)
			return ErrPathRequired
		}
		next := c.cur
		next.Tailnet = false
		if err := settings.Save(c.cfg.StateDir, next); err != nil {
			c.record(w, audit.SettingChanged, t, audit.Failed)
			return ErrStorage
		}
		c.cur = next
		if err := c.cfg.Tailnet.Close(); err != nil {
			// The setting is off; the service brings the shield up again at
			// its next check.
			c.cfg.Log("the shield of the tailnet could not be brought up", "error", err.Error())
		}
		c.record(w, audit.SettingChanged, t, audit.Success)
		return nil
	}
	if !c.cur.LAN {
		c.record(w, audit.SettingChanged, t, audit.Failed)
		return ErrLANOff
	}
	if err := c.cfg.Tailnet.Available(); err != nil {
		c.record(w, audit.SettingChanged, t, audit.Failed)
		return err
	}
	prev := c.cur
	next := prev
	next.Tailnet, next.Pending = true, &settings.Pending{Kind: settings.KindTailnetOn, Previous: false}
	if err := settings.Save(c.cfg.StateDir, next); err != nil {
		c.record(w, audit.SettingChanged, t, audit.Failed)
		return ErrStorage
	}
	if err := c.cfg.Tailnet.Open(w.Grant); err != nil {
		c.cfg.Log("tailnet access could not be switched on", "error", err.Error())
		_ = c.cfg.Tailnet.Close()
		c.restoreFile(prev)
		c.record(w, audit.SettingChanged, t, audit.Failed)
		return ErrApply
	}
	c.cur = next
	c.start(w, settings.KindTailnetOn, false)
	c.record(w, audit.SettingChanged, t, audit.Success)
	return nil
}

// DropTailnet switches tailnet access off without a person, when it can no
// longer hold (ADR 0012 A6 T-5): the notice says that it was taken back. A
// change that waits is left to its own timer.
func (c *Controller) DropTailnet() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.cur.Tailnet || c.live != nil {
		return
	}
	next := c.cur
	next.Tailnet, next.Notice = false, &settings.Notice{Kind: settings.KindTailnetOn, At: c.cfg.Clock.Now()}
	if err := settings.Save(c.cfg.StateDir, next); err != nil {
		c.cfg.Log("tailnet access could not be switched off", "error", err.Error())
		return
	}
	c.cur = next
	c.cfg.Audit(audit.Event{User: audit.NoUser, Action: audit.SettingRolledBack, Target: audit.TargetSettingsTailnet, Result: audit.RolledBack, CorrelationID: newCorrelationID()})
}

// DismissNotice removes the notice of a change that was taken back.
func (c *Controller) DismissNotice() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur.Notice == nil {
		return nil
	}
	next := c.cur
	next.Notice = nil
	if c.live == nil {
		if err := settings.Save(c.cfg.StateDir, next); err != nil {
			return ErrStorage
		}
	}
	c.cur.Notice = nil
	return nil
}

// SetUpdateNotice switches the update notice on or off (D-C119). It is not a
// commit-confirmed change. The value it already has writes nothing (the medium
// is an SD card). A change that waits keeps its record in the file.
func (c *Controller) SetUpdateNotice(w Who, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur.UpdateNoticeOff == !on {
		return nil
	}
	next := c.cur
	next.UpdateNoticeOff = !on
	if err := settings.Save(c.cfg.StateDir, next); err != nil {
		c.record(w, audit.SettingChanged, audit.TargetSettingsUpdateNotice, audit.Failed)
		return ErrStorage
	}
	c.cur = next
	c.record(w, audit.SettingChanged, audit.TargetSettingsUpdateNotice, audit.Success)
	return nil
}
