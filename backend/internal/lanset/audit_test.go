package lanset

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
	"github.com/swingstate/oarfish/backend/internal/settings"
)

// realAudit is the audit log of the service: Record drops an event with an
// invalid field and counts it, so nothing here repeats the rules.
type realAudit struct {
	t   *testing.T
	dir string
	log *audit.Log
}

func newRealAudit(t *testing.T) *realAudit {
	t.Helper()
	dir := t.TempDir()
	l, err := audit.Open(dir, clocktest.New(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return &realAudit{t: t, dir: dir, log: l}
}

type line struct {
	Action        audit.Action `json:"action"`
	Target        audit.Target `json:"target"`
	Result        audit.Result `json:"result"`
	CorrelationID string       `json:"correlation_id"`
}

// lines closes the log, fails on a dropped event and returns what was written.
func (a *realAudit) lines() []line {
	a.t.Helper()
	a.log.Close()
	if st := a.log.Stats(); st.Dropped != 0 || st.Failures != 0 {
		a.t.Errorf("audit stats = %+v; want nothing dropped and no failure", st)
	}
	b, err := os.ReadFile(filepath.Join(a.dir, audit.DirName, audit.FileName))
	if err != nil && !os.IsNotExist(err) {
		a.t.Fatal(err)
	}
	var out []line
	for _, raw := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		if len(raw) == 0 {
			continue
		}
		var l line
		if err := json.Unmarshal(raw, &l); err != nil {
			a.t.Fatal(err)
		}
		out = append(out, l)
	}
	return out
}

func openWith(t *testing.T, dir string, clk *clocktest.Fake, net *fakeNet, a *realAudit) *Controller {
	t.Helper()
	c, err := Open(Config{StateDir: dir, Clock: clk, Net: net, Audit: a.log.Record})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTheRollbackAtStartIsAudited(t *testing.T) {
	dir := t.TempDir()
	if err := settings.Save(dir, settings.Settings{LAN: true, Pending: &settings.Pending{Kind: settings.KindLANOn}}); err != nil {
		t.Fatal(err)
	}
	a := newRealAudit(t)
	openWith(t, dir, clocktest.New(), &fakeNet{}, a)
	got := a.lines()
	if len(got) != 1 || got[0].Action != audit.SettingRolledBack || got[0].Target != audit.TargetSettingsLAN ||
		got[0].Result != audit.RolledBack {
		t.Fatalf("audit file = %+v; want one setting_rolled_back on settings/lan", got)
	}
}

// Every event the package can emit passes the validation of the audit package.
func TestEveryEventIsAccepted(t *testing.T) {
	a := newRealAudit(t)
	var want []string
	expect := func(action audit.Action, target audit.Target, r audit.Result) {
		want = append(want, string(action)+" "+string(target)+" "+string(r))
	}
	start := func(s settings.Settings) (*Controller, string, *clocktest.Fake, *fakeNet) {
		dir := t.TempDir()
		if err := settings.Save(dir, s); err != nil {
			t.Fatal(err)
		}
		clk, net := clocktest.New(), &fakeNet{}
		return openWith(t, dir, clk, net, a), dir, clk, net
	}
	// readOnly makes every write of the settings fail until it is undone.
	readOnly := func(dir string) func() {
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		return func() { _ = os.Chmod(dir, 0o700) }
	}

	// The rollback at start, for each kind.
	for _, s := range []settings.Settings{
		{LAN: true, Pending: &settings.Pending{Kind: settings.KindLANOn, PreviousLAN: false}},
		{LAN: false, Pending: &settings.Pending{Kind: settings.KindLANOff, PreviousLAN: true}},
		{LAN: true, Pending: &settings.Pending{Kind: settings.KindCertificate, PreviousLAN: true}},
	} {
		if c, _, _, _ := start(s); !c.RolledBackAtStart() {
			t.Fatalf("%s: nothing was rolled back at start", s.Pending.Kind)
		}
		expect(audit.SettingRolledBack, Target(s.Pending.Kind), audit.RolledBack)
	}

	// The rollback by the timer, for each kind.
	for _, tc := range []struct {
		lan    bool
		change func(*Controller) error
		target audit.Target
	}{
		{false, func(c *Controller) error { return c.SetLAN(local, true) }, audit.TargetSettingsLAN},
		{true, func(c *Controller) error { return c.SetLAN(local, false) }, audit.TargetSettingsLAN},
		{true, func(c *Controller) error { return c.NewCertificate(local) }, audit.TargetSettingsCertificate},
	} {
		c, _, clk, _ := start(settings.Settings{LAN: tc.lan})
		_ = tc.change(c)
		expect(audit.SettingChanged, tc.target, audit.Success)
		clk.Advance(Window)
		expect(audit.SettingRolledBack, tc.target, audit.RolledBack)
	}

	// SetLAN, NewCertificate and Confirm: the refusals and the success.
	c, dir, _, _ := start(settings.Settings{LAN: true})
	_ = c.SetLAN(local, true)
	expect(audit.SettingChanged, audit.TargetSettingsLAN, audit.AlreadyInState)
	_ = c.SetLAN(lan, false)
	expect(audit.SettingChanged, audit.TargetSettingsLAN, audit.PathRequired)
	undo := readOnly(dir)
	_ = c.SetLAN(local, false)
	expect(audit.SettingChanged, audit.TargetSettingsLAN, audit.Failed)
	_ = c.NewCertificate(local)
	expect(audit.SettingChanged, audit.TargetSettingsCertificate, audit.Failed)
	undo()
	_ = c.SetLAN(local, false)
	expect(audit.SettingChanged, audit.TargetSettingsLAN, audit.Success)
	_ = c.SetLAN(local, true)
	expect(audit.SettingChanged, audit.TargetSettingsLAN, audit.Pending)
	_ = c.NewCertificate(local)
	expect(audit.SettingChanged, audit.TargetSettingsCertificate, audit.Pending)
	_ = c.Confirm(lan)
	expect(audit.SettingConfirmed, audit.TargetSettingsLAN, audit.PathRequired)
	undo = readOnly(dir)
	_ = c.Confirm(local)
	expect(audit.SettingConfirmed, audit.TargetSettingsLAN, audit.Failed)
	undo()
	_ = c.Confirm(local)
	expect(audit.SettingConfirmed, audit.TargetSettingsLAN, audit.Success)
	_ = c.NewCertificate(local)
	expect(audit.SettingChanged, audit.TargetSettingsCertificate, audit.AlreadyInState)

	// A change that cannot be applied.
	c, _, _, net := start(settings.Settings{})
	net.failOn = "enable"
	_ = c.SetLAN(local, true)
	expect(audit.SettingChanged, audit.TargetSettingsLAN, audit.Failed)
	c, _, _, net = start(settings.Settings{LAN: true})
	net.failOn = "newkey"
	_ = c.NewCertificate(local)
	expect(audit.SettingChanged, audit.TargetSettingsCertificate, audit.Failed)

	// The update notice, which is no commit-confirmed change.
	c, _, _, _ = start(settings.Settings{})
	_ = c.SetUpdateNotice(local, false)
	expect(audit.SettingChanged, audit.TargetSettingsUpdateNotice, audit.Success)

	var got []string
	for _, l := range a.lines() {
		got = append(got, string(l.Action)+" "+string(l.Target)+" "+string(l.Result))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("audit file:\n%q\nwant:\n%q", got, want)
	}
}
