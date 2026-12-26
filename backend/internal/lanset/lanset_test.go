package lanset

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
	"github.com/swingstate/oarfish/backend/internal/settings"
	"github.com/swingstate/oarfish/backend/internal/tlscert"
)

type fakeNet struct {
	ownCA   bool
	mu      sync.Mutex
	calls   []string
	failOn  string
	enabled bool
}

func (n *fakeNet) rec(s string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.calls = append(n.calls, s)
	if n.failOn == s {
		return errors.New("fake failure")
	}
	return nil
}
func (n *fakeNet) Enable() error {
	err := n.rec("enable")
	if err == nil {
		n.enabled = true
	}
	return err
}
func (n *fakeNet) Disable()          { _ = n.rec("disable"); n.enabled = false }
func (n *fakeNet) NewKey() error     { return n.rec("newkey") }
func (n *fakeNet) KeepKey() error    { return n.rec("keepkey") }
func (n *fakeNet) RestoreKey() error { return n.rec("restorekey") }
func (n *fakeNet) OwnCA() bool       { return n.ownCA }
func (n *fakeNet) SetOwnCA(on bool) error {
	if err := n.rec("ownca"); err != nil {
		return err
	}
	n.ownCA = on
	return nil
}
func (n *fakeNet) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.calls)
}

type auditSink struct {
	mu sync.Mutex
	ev []audit.Event
}

func (a *auditSink) add(e audit.Event) { a.mu.Lock(); a.ev = append(a.ev, e); a.mu.Unlock() }
func (a *auditSink) last() audit.Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.ev) == 0 {
		return audit.Event{}
	}
	return a.ev[len(a.ev)-1]
}

type rig struct {
	t   *testing.T
	dir string
	clk *clocktest.Fake
	net *fakeNet
	aud *auditSink
	c   *Controller
}

func newRig(t *testing.T, initial *settings.Settings) *rig {
	t.Helper()
	dir := t.TempDir()
	if initial != nil {
		if err := settings.Save(dir, *initial); err != nil {
			t.Fatal(err)
		}
	}
	r := &rig{t: t, dir: dir, clk: clocktest.New(), net: &fakeNet{}, aud: &auditSink{}}
	r.reopen()
	return r
}

func (r *rig) reopen() {
	c, err := Open(Config{StateDir: r.dir, Clock: r.clk, Net: r.net, Audit: r.aud.add})
	if err != nil {
		r.t.Fatal(err)
	}
	r.c = c
}

func (r *rig) file() settings.Settings {
	r.t.Helper()
	s, err := settings.Load(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

var (
	local = Who{User: "alice", CID: "0123456789abcdef"}
	lan   = Who{User: "alice", CID: "0123456789abcdef", FromLAN: true}
)

func TestPendingIsWrittenBeforeItIsApplied(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: false})
	if err := r.c.SetLAN(local, true); err != nil {
		t.Fatal(err)
	}
	f := r.file()
	if !f.LAN || f.Pending == nil || f.Pending.Kind != settings.KindLANOn || f.Pending.Previous {
		t.Fatalf("file = %+v; want lan on, pending lan_on with previous off", f)
	}
	if !r.net.enabled {
		t.Fatal("the change must be applied")
	}
	st := r.c.State()
	if st.Pending == nil || st.Pending.Remaining != Window {
		t.Fatalf("State = %+v; want pending with %v left", st, Window)
	}
}

func TestConfirmWithinThreeMinutesKeepsIt(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: false})
	_ = r.c.SetLAN(local, true)
	r.clk.Advance(Window - time.Second)
	if err := r.c.Confirm(lan); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Hour)
	f := r.file()
	if !f.LAN || f.Pending != nil || f.Notice != nil {
		t.Fatalf("file = %+v; want lan on, nothing pending", f)
	}
	if !r.net.enabled || r.c.State().Pending != nil {
		t.Fatal("a confirmed change stays")
	}
	if e := r.aud.last(); e.Action != audit.SettingConfirmed || e.Target != audit.TargetSettingsLAN || e.Result != audit.Success {
		t.Fatalf("audit = %+v", e)
	}
}

func TestNoConfirmationAppliesThePreviousValue(t *testing.T) {
	for _, tc := range []struct {
		name    string
		initial bool
		change  func(c *Controller) error
		kind    string
		enabled bool
	}{
		{"lan on", false, func(c *Controller) error { return c.SetLAN(local, true) }, settings.KindLANOn, false},
		{"lan off", true, func(c *Controller) error { return c.SetLAN(local, false) }, settings.KindLANOff, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, &settings.Settings{LAN: tc.initial})
			if err := tc.change(r.c); err != nil {
				t.Fatal(err)
			}
			r.clk.Advance(Window - time.Second)
			if r.c.State().Pending == nil {
				t.Fatal("still waiting one second before the end")
			}
			r.clk.Advance(time.Second)
			f := r.file()
			if f.LAN != tc.initial || f.Pending != nil || f.Notice == nil || f.Notice.Kind != tc.kind {
				t.Fatalf("file = %+v; want lan %v, no pending, a notice of %s", f, tc.initial, tc.kind)
			}
			if r.net.enabled != tc.enabled {
				t.Fatalf("listeners enabled = %v, want %v", r.net.enabled, tc.enabled)
			}
			if e := r.aud.last(); e.Action != audit.SettingRolledBack || e.Result != audit.RolledBack || e.User != "alice" {
				t.Fatalf("audit = %+v", e)
			}
			if st := r.c.State(); st.LAN != tc.initial || st.Pending != nil || st.Notice == nil {
				t.Fatalf("State = %+v", st)
			}
		})
	}
}

func TestOnePendingChangeAtATime(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: false})
	_ = r.c.SetLAN(local, true)
	before := r.net.count()
	if err := r.c.SetLAN(local, false); !errors.Is(err, ErrPending) {
		t.Fatalf("second change = %v; want ErrPending", err)
	}
	if err := r.c.NewCertificate(local); !errors.Is(err, ErrPending) {
		t.Fatalf("new certificate = %v; want ErrPending", err)
	}
	if r.net.count() != before {
		t.Fatal("a refused change must not touch the network")
	}
	if e := r.aud.last(); e.Result != audit.Pending {
		t.Fatalf("audit = %+v", e)
	}
}

func TestLANOffRefusedFromALANSession(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: true})
	if err := r.c.SetLAN(lan, false); !errors.Is(err, ErrPathRequired) {
		t.Fatalf("LAN off from a LAN session = %v; want ErrPathRequired", err)
	}
	if r.net.count() != 0 || !r.file().LAN || r.file().Pending != nil {
		t.Fatal("a refused change must not be written or applied")
	}
	if e := r.aud.last(); e.Action != audit.SettingChanged || e.Result != audit.PathRequired {
		t.Fatalf("audit = %+v", e)
	}
	if err := r.c.SetLAN(local, false); err != nil {
		t.Fatalf("the same change from a loopback session: %v", err)
	}
}

func TestLANOffCannotBeConfirmedOverTheLAN(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: true})
	_ = r.c.SetLAN(local, false)
	if err := r.c.Confirm(lan); !errors.Is(err, ErrPathRequired) {
		t.Fatalf("Confirm over the LAN = %v; want ErrPathRequired", err)
	}
	if r.c.State().Pending == nil {
		t.Fatal("the change must go on waiting")
	}
	if err := r.c.Confirm(local); err != nil {
		t.Fatal(err)
	}
}

func TestAlreadyInStateAndNothingPending(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: true})
	if err := r.c.SetLAN(local, true); !errors.Is(err, ErrAlreadyInState) {
		t.Fatalf("= %v; want ErrAlreadyInState", err)
	}
	if err := r.c.Confirm(local); !errors.Is(err, ErrNothingPending) {
		t.Fatalf("= %v; want ErrNothingPending", err)
	}
	off := newRig(t, nil)
	if err := off.c.NewCertificate(local); !errors.Is(err, ErrLANOff) {
		t.Fatalf("new certificate with LAN off = %v; want ErrLANOff", err)
	}
}

// ---- restart in between -----------------------------------------------------

func TestPendingIsRolledBackAtStartBeforeAnyListener(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   settings.Settings
		want bool
		kind string
	}{
		{"lan on", settings.Settings{LAN: true, Pending: &settings.Pending{Kind: settings.KindLANOn, Previous: false}}, false, settings.KindLANOn},
		{"lan off", settings.Settings{LAN: false, Pending: &settings.Pending{Kind: settings.KindLANOff, Previous: true}}, true, settings.KindLANOff},
		{"certificate", settings.Settings{LAN: true, Pending: &settings.Pending{Kind: settings.KindCertificate, Previous: true}}, true, settings.KindCertificate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, &tc.in)
			if r.net.count() != 0 {
				t.Fatalf("Open called the network: %v; no listener may open before the rollback", r.net.calls)
			}
			if !r.c.RolledBackAtStart() {
				t.Fatal("Open must report the rollback")
			}
			if r.c.State().LAN != tc.want {
				t.Fatalf("State.LAN = %v, want %v", r.c.State().LAN, tc.want)
			}
			f := r.file()
			if f.LAN != tc.want || f.Pending != nil || f.Notice == nil || f.Notice.Kind != tc.kind {
				t.Fatalf("file = %+v; want lan %v, no pending, a notice", f, tc.want)
			}
			if e := r.aud.last(); e.Action != audit.SettingRolledBack || e.Target != Target(tc.kind) {
				t.Fatalf("audit = %+v", e)
			}
			// A second start finds nothing to roll back.
			r.reopen()
			if r.c.RolledBackAtStart() {
				t.Fatal("the rollback must be done once")
			}
		})
	}
}

func TestACrashBetweenChangeAndConfirmationIsRolledBackOnRestart(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: false})
	_ = r.c.SetLAN(local, true)
	// The process dies here. A new one starts on the same state directory.
	r2 := &rig{t: t, dir: r.dir, clk: clocktest.New(), net: &fakeNet{}, aud: &auditSink{}}
	r2.reopen()
	if r2.c.State().LAN || r2.file().LAN {
		t.Fatal("a change that was never confirmed must not survive a restart")
	}
}

func TestCertificateChangeRestoresTheOldKeyFilesAtStart(t *testing.T) {
	dir := t.TempDir()
	tlsDir := filepath.Join(dir, "tls")
	if err := os.MkdirAll(tlsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(n, s string) {
		if err := os.WriteFile(filepath.Join(tlsDir, n), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(tlscert.KeyFile, "new key")
	write(tlscert.CertFile, "new cert")
	write(tlscert.OldKeyFile, "old key")
	write(tlscert.OldCertFile, "old cert")
	if err := settings.Save(dir, settings.Settings{LAN: true, Pending: &settings.Pending{Kind: settings.KindCertificate, Previous: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(Config{StateDir: dir, Clock: clocktest.New(), Net: &fakeNet{}}); err != nil {
		t.Fatal(err)
	}
	got := func(n string) string { b, _ := os.ReadFile(filepath.Join(tlsDir, n)); return string(b) }
	if got(tlscert.KeyFile) != "old key" || got(tlscert.CertFile) != "old cert" {
		t.Fatalf("key %q, cert %q; want the old pair back", got(tlscert.KeyFile), got(tlscert.CertFile))
	}
	if tlscert.HasOldKey(tlsDir) {
		t.Fatal("no old key may remain")
	}
}

func TestStaleOldKeyOfAConfirmedChangeIsDeletedAtStart(t *testing.T) {
	dir := t.TempDir()
	tlsDir := filepath.Join(dir, "tls")
	_ = os.MkdirAll(tlsDir, 0o700)
	_ = os.WriteFile(filepath.Join(tlsDir, tlscert.KeyFile), []byte("new key"), 0o600)
	_ = os.WriteFile(filepath.Join(tlsDir, tlscert.OldKeyFile), []byte("old key"), 0o600)
	_ = settings.Save(dir, settings.Settings{LAN: true})
	if _, err := Open(Config{StateDir: dir, Clock: clocktest.New(), Net: &fakeNet{}}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(tlsDir, tlscert.KeyFile)); string(b) != "new key" {
		t.Fatalf("the confirmed key must stay, got %q", b)
	}
	if tlscert.HasOldKey(tlsDir) {
		t.Fatal("the stale old key must be deleted")
	}
}

// ---- new certificate --------------------------------------------------------

func TestNewCertificateConfirmed(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: true})
	if err := r.c.NewCertificate(lan); err != nil { // allowed from a LAN session
		t.Fatal(err)
	}
	f := r.file()
	if !f.LAN || f.Pending == nil || f.Pending.Kind != settings.KindCertificate {
		t.Fatalf("file = %+v", f)
	}
	if err := r.c.Confirm(lan); err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.net.calls, ",") != "newkey,keepkey" {
		t.Fatalf("calls = %v; want newkey then keepkey", r.net.calls)
	}
	if f := r.file(); f.Pending != nil || f.Notice != nil || !f.LAN {
		t.Fatalf("file = %+v", f)
	}
}

func TestNewCertificateNotConfirmedPutsTheOldOneBack(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: true})
	_ = r.c.NewCertificate(local)
	r.clk.Advance(Window)
	if strings.Join(r.net.calls, ",") != "newkey,restorekey" {
		t.Fatalf("calls = %v; want newkey then restorekey", r.net.calls)
	}
	f := r.file()
	if !f.LAN || f.Pending != nil || f.Notice == nil || f.Notice.Kind != settings.KindCertificate {
		t.Fatalf("file = %+v", f)
	}
}

// ---- failure paths ----------------------------------------------------------

func TestAChangeThatCannotBeAppliedLeavesTheOldValue(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: false})
	r.net.failOn = "enable"
	if err := r.c.SetLAN(local, true); !errors.Is(err, ErrApply) {
		t.Fatalf("= %v; want ErrApply", err)
	}
	if f := r.file(); f.LAN || f.Pending != nil {
		t.Fatalf("file = %+v; the old value must be written back", f)
	}
	if r.c.State().Pending != nil {
		t.Fatal("no timer may run for a change that did not start")
	}
	if e := r.aud.last(); e.Action != audit.SettingChanged || e.Result != audit.Failed {
		t.Fatalf("audit = %+v", e)
	}
	r.net.failOn = "newkey"
	r2 := newRig(t, &settings.Settings{LAN: true})
	r2.net.failOn = "newkey"
	if err := r2.c.NewCertificate(local); !errors.Is(err, ErrApply) {
		t.Fatalf("= %v; want ErrApply", err)
	}
	if f := r2.file(); f.Pending != nil || !f.LAN {
		t.Fatalf("file = %+v", f)
	}
}

func TestADoubtfulFileIsLANOff(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, settings.FileName), []byte(`{"schema_version":2,"lan":"on","bogus":1}`), 0o600)
	c, err := Open(Config{StateDir: dir, Clock: clocktest.New(), Net: &fakeNet{}})
	if err != nil || c.State().LAN || c.LoadError() == nil {
		t.Fatalf("Open = %v, %+v, %v; want LAN off and a load error", err, c.State(), c.LoadError())
	}
}

func TestDismissNotice(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: false})
	_ = r.c.SetLAN(local, true)
	r.clk.Advance(Window)
	if r.c.State().Notice == nil {
		t.Fatal("a notice is expected after the rollback")
	}
	if err := r.c.DismissNotice(); err != nil {
		t.Fatal(err)
	}
	if r.c.State().Notice != nil || r.file().Notice != nil {
		t.Fatal("the notice must be gone")
	}
}

func TestAStaleTimerDoesNothing(t *testing.T) {
	r := newRig(t, &settings.Settings{LAN: false})
	_ = r.c.SetLAN(local, true)
	_ = r.c.Confirm(local)
	_ = r.c.SetLAN(local, false)
	// The first timer was stopped by the confirmation; the second one is alive.
	r.clk.Advance(Window - time.Second)
	if r.c.State().Pending == nil {
		t.Fatal("the second change must still wait")
	}
}

// SET1 (D-C119): the switch of the update notice.
func TestUpdateNoticeSwitch(t *testing.T) {
	r := newRig(t, nil)
	path := filepath.Join(r.dir, settings.FileName)
	who := Who{User: "admin", CID: "0011223344556677"}
	// On is the default: asking for it writes nothing and audits nothing.
	if err := r.c.SetUpdateNotice(who, true); err != nil || !r.c.State().UpdateNotice {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) || r.aud.last().Action != "" {
		t.Fatalf("a write or an audit entry without a change: %v %+v", err, r.aud.last())
	}
	if err := r.c.SetUpdateNotice(who, false); err != nil || r.c.State().UpdateNotice {
		t.Fatal(err)
	}
	if e := r.aud.last(); e.Action != audit.SettingChanged || e.Result != audit.Success {
		t.Errorf("audit %+v", e)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.c.SetUpdateNotice(who, false); err != nil {
		t.Fatal(err)
	}
	// The write is atomic (a rename), so an untouched file is the same file.
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Errorf("the unchanged value was written: %v", err)
	}
}

// Every other write of the file keeps the switch.
func TestUpdateNoticeSurvivesEveryOtherWrite(t *testing.T) {
	r := newRig(t, &settings.Settings{UpdateNoticeOff: true})
	who := Who{User: "admin", CID: "0011223344556677"}
	check := func(step string) {
		t.Helper()
		st, err := settings.Load(r.dir)
		if err != nil || !st.UpdateNoticeOff || r.c.State().UpdateNotice {
			t.Errorf("%s: %+v %v", step, st, err)
		}
	}
	steps := []struct {
		name string
		do   func() error
	}{
		{"lan on", func() error { return r.c.SetLAN(who, true) }},
		{"confirm", func() error { return r.c.Confirm(who) }},
		{"certificate", func() error { return r.c.NewCertificate(who) }},
		{"expiry", func() error { r.clk.Advance(Window); return nil }},
		{"dismiss", func() error { return r.c.DismissNotice() }},
		{"pending lan off", func() error { return r.c.SetLAN(who, false) }},
		{"rollback at start", func() error { r.reopen(); return nil }},
	}
	for _, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		check(s.name)
	}
}

func TestUpdateNoticeKeepsAWaitingChange(t *testing.T) {
	r := newRig(t, nil)
	who := Who{User: "admin", CID: "0011223344556677"}
	if err := r.c.SetLAN(who, true); err != nil {
		t.Fatal(err)
	}
	if err := r.c.SetUpdateNotice(who, false); err != nil {
		t.Fatal(err)
	}
	st, err := settings.Load(r.dir)
	if err != nil || st.Pending == nil || !st.UpdateNoticeOff || r.c.State().Pending == nil {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestADoubtfulFileSwitchesTheUpdateNoticeOff(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settings.FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Open(Config{StateDir: dir, Net: &fakeNet{}})
	if err != nil {
		t.Fatal(err)
	}
	if c.State().UpdateNotice {
		t.Error("the update notice is on with a refused settings file")
	}
}
