package lanset

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/settings"
)

// fakeNames is the root side: it holds a name and the one from before.
type fakeNames struct {
	mu         sync.Mutex
	calls      []string
	name, kept string
	failSet    error
	failRevert bool
	failConf   bool
	// atSet reads the settings file while Set runs.
	atSet func()
}

func (f *fakeNames) Set(grant, cid, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "set "+grant)
	if f.atSet != nil {
		f.atSet()
	}
	if f.failSet != nil {
		return f.failSet
	}
	f.kept, f.name = f.name, name
	return nil
}

func (f *fakeNames) Revert(string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "revert")
	if f.failRevert {
		return errors.New("fake failure")
	}
	if f.kept != "" {
		f.name, f.kept = f.kept, ""
	}
	return nil
}

func (f *fakeNames) Confirm(string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "confirm")
	if f.failConf {
		return errors.New("fake failure")
	}
	f.kept = ""
	return nil
}

func (f *fakeNames) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeNames) now() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.name
}

const (
	nameBefore = "oarfish-test"
	nameNew    = "oarfish-test-a"
)

func nameRig(t *testing.T, initial settings.Settings) (*rig, *fakeNames) {
	t.Helper()
	r := newRig(t, &initial)
	n := &fakeNames{name: nameBefore}
	nameReopen(r, n)
	return r, n
}

func nameReopen(r *rig, n Names) {
	r.t.Helper()
	cfg := Config{StateDir: r.dir, Clock: r.clk, Net: r.net, Audit: r.aud.add}
	if n != nil {
		cfg.Names = n
	}
	c, err := Open(cfg)
	if err != nil {
		r.t.Fatal(err)
	}
	r.c = c
}

// rawFile is the settings file as it is on the medium.
func rawFile(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, settings.FileName))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// noNameAnywhere: neither name is in the settings file or in an audit event.
func noNameAnywhere(t *testing.T, r *rig) {
	t.Helper()
	if raw := rawFile(t, r.dir); strings.Contains(raw, "oarfish-test") {
		t.Errorf("the settings file carries a name: %s", raw)
	}
	r.aud.mu.Lock()
	defer r.aud.mu.Unlock()
	for _, e := range r.aud.ev {
		if strings.Contains(string(e.Target)+e.User+e.CorrelationID+string(e.Result)+string(e.Action), "oarfish-test") {
			t.Errorf("an audit event carries a name: %+v", e)
		}
	}
}

// ADR 0012 A7 H-2: the record is in the file before the root side is asked,
// the change waits 3 minutes, and a confirmation over any path keeps it.
func TestHostnameConfirmedOverAnyPath(t *testing.T) {
	for _, who := range []Who{withGrant, {User: "alice", CID: withGrant.CID, Grant: "g", FromLAN: true}, overTail} {
		r, n := nameRig(t, settings.Settings{LAN: true})
		n.atSet = func() {
			if f := r.file(); f.Pending == nil || f.Pending.Kind != settings.KindHostname || !f.Pending.Previous || !f.LAN {
				t.Errorf("the file while the root side works: %+v", f)
			}
		}
		if err := r.c.SetHostname(withGrant, nameNew); err != nil {
			t.Fatal(err)
		}
		if st := r.c.State(); st.Pending == nil || st.Pending.Kind != settings.KindHostname || st.Pending.Remaining != Window || !st.LAN {
			t.Fatalf("State = %+v", st)
		}
		if e := r.aud.last(); e.Action != audit.SettingChanged || e.Target != audit.TargetSettingsHostname || e.Result != audit.Success {
			t.Fatalf("audit = %+v", e)
		}
		r.clk.Advance(Window - time.Second)
		if err := r.c.Confirm(who); err != nil {
			t.Fatalf("confirm %+v: %v", who, err)
		}
		r.clk.Advance(time.Hour)
		if got := n.list(); !slices.Equal(got, []string{"set g", "confirm"}) || n.now() != nameNew {
			t.Fatalf("calls %v, name is the new one: %v", got, n.now() == nameNew)
		}
		f := r.file()
		if f.Pending != nil || f.Notice != nil || !f.LAN {
			t.Fatalf("file = %+v", f)
		}
		// Nothing of the change is left: the file is the one an earlier
		// release reads.
		if raw := rawFile(t, r.dir); !strings.HasPrefix(raw, `{"schema_version":3,`) {
			t.Errorf("file afterwards: %s", raw)
		}
		if e := r.aud.last(); e.Action != audit.SettingConfirmed || e.Target != audit.TargetSettingsHostname || e.Result != audit.Success {
			t.Fatalf("audit = %+v", e)
		}
		if r.net.count() != 0 {
			t.Error("a change of the name acted on the listeners or the key")
		}
		noNameAnywhere(t, r)
	}
}

// Without a confirmation the name from before comes back and a notice stays.
func TestHostnameNotConfirmedIsTakenBack(t *testing.T) {
	r, n := nameRig(t, settings.Settings{})
	if err := r.c.SetHostname(withGrant, nameNew); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(Window - time.Second)
	if n.now() != nameNew || r.c.State().Pending == nil {
		t.Fatal("taken back before the 3 minutes")
	}
	r.clk.Advance(time.Second)
	if got := n.list(); !slices.Equal(got, []string{"set g", "revert"}) || n.now() != nameBefore {
		t.Fatalf("calls %v", got)
	}
	f := r.file()
	if f.Pending != nil || f.Notice == nil || f.Notice.Kind != settings.KindHostname || f.LAN {
		t.Fatalf("file = %+v", f)
	}
	if e := r.aud.last(); e.Action != audit.SettingRolledBack || e.Target != audit.TargetSettingsHostname || e.Result != audit.RolledBack || e.User != "alice" {
		t.Fatalf("audit = %+v", e)
	}
	if err := r.c.Confirm(withGrant); !errors.Is(err, ErrNothingPending) {
		t.Fatalf("confirm afterwards: %v", err)
	}
	noNameAnywhere(t, r)
	if err := r.c.DismissNotice(); err != nil || r.file().Notice != nil {
		t.Fatal("the notice stays")
	}
}

// A root side that cannot bring the name back: the new name stays, and the
// notice and the audit entry say so.
func TestHostnameThatCannotBeTakenBackSaysSo(t *testing.T) {
	r, n := nameRig(t, settings.Settings{LAN: true})
	_ = r.c.SetHostname(withGrant, nameNew)
	n.failRevert = true
	r.clk.Advance(Window)
	f := r.file()
	if f.Pending != nil || f.Notice == nil || f.Notice.Kind != settings.KindHostnameKept || !f.LAN {
		t.Fatalf("file = %+v", f)
	}
	if e := r.aud.last(); e.Action != audit.SettingRolledBack || e.Target != audit.TargetSettingsHostname || e.Result != audit.RollbackFailed {
		t.Fatalf("audit = %+v", e)
	}
	if n.now() != nameNew {
		t.Fatal("the fake changed the name")
	}
	// The next change is possible.
	n.failRevert = false
	if err := r.c.SetHostname(withGrant, "oarfish-test-b"); err != nil {
		t.Fatal(err)
	}
}

// A restart, a crash or a reboot while the change waits: the name is taken
// back at the start, before the caller opens a listener.
func TestHostnamePendingIsTakenBackAtStart(t *testing.T) {
	r, n := nameRig(t, settings.Settings{LAN: true})
	_ = r.c.SetHostname(withGrant, nameNew)
	nameReopen(r, n)
	if got := n.list(); !slices.Equal(got, []string{"set g", "revert"}) || n.now() != nameBefore {
		t.Fatalf("calls %v", got)
	}
	if !r.c.RolledBackAtStart() || r.net.count() != 0 {
		t.Fatal("the start must take the change back and open nothing")
	}
	st := r.c.State()
	if st.Pending != nil || st.Notice == nil || st.Notice.Kind != settings.KindHostname || !st.LAN {
		t.Fatalf("State = %+v", st)
	}
	if e := r.aud.last(); e.Action != audit.SettingRolledBack || e.Target != audit.TargetSettingsHostname || e.Result != audit.RolledBack || e.User != audit.NoUser {
		t.Fatalf("audit = %+v", e)
	}
	// The old timer of the first controller does nothing to the new one.
	r.clk.Advance(Window)
	if got := n.list(); len(got) != 3 || got[2] != "revert" {
		// The first controller still runs its own timer in this test; the
		// root side answers a second revert without a name from before.
		t.Fatalf("calls %v", got)
	}
	if n.now() != nameBefore {
		t.Fatal("the name changed again")
	}
	noNameAnywhere(t, r)
}

// At the start with a root side that lost the operations (a rollback of the
// component set), or with none at all: the notice says that the name stays.
func TestHostnamePendingAtStartWithoutTheOperations(t *testing.T) {
	for name, next := range map[string]Names{"fails": &fakeNames{name: nameNew, failRevert: true}, "absent": nil} {
		r, n := nameRig(t, settings.Settings{LAN: true})
		_ = r.c.SetHostname(withGrant, nameNew)
		_ = n
		nameReopen(r, next)
		st := r.c.State()
		if st.Pending != nil || st.Notice == nil || st.Notice.Kind != settings.KindHostnameKept || !st.LAN {
			t.Fatalf("%s: State = %+v", name, st)
		}
		if e := r.aud.last(); e.Target != audit.TargetSettingsHostname || e.Result != audit.RollbackFailed {
			t.Fatalf("%s: audit = %+v", name, e)
		}
		if f := r.file(); f.Pending != nil || f.Notice == nil {
			t.Fatalf("%s: file = %+v", name, f)
		}
	}
}

// What is refused, and what a refusal leaves behind: nothing.
func TestHostnameRefusals(t *testing.T) {
	// Another change waits.
	r, n := nameRig(t, settings.Settings{})
	_ = r.c.SetLAN(local, true)
	if err := r.c.SetHostname(withGrant, nameNew); !errors.Is(err, ErrPending) || len(n.list()) != 0 {
		t.Fatalf("while lan waits: %v", err)
	}
	_ = r.c.Confirm(local)
	_ = r.c.SetHostname(withGrant, nameNew)
	if err := r.c.SetHostname(withGrant, "oarfish-test-b"); !errors.Is(err, ErrPending) {
		t.Fatalf("a second name: %v", err)
	}
	if err := r.c.SetLAN(local, false); !errors.Is(err, ErrPending) {
		t.Fatalf("lan while a name waits: %v", err)
	}
	if err := r.c.NewCertificate(local); !errors.Is(err, ErrPending) {
		t.Fatalf("a certificate while a name waits: %v", err)
	}

	// A build without the function.
	r = newRig(t, &settings.Settings{})
	var ne *NameError
	if err := r.c.SetHostname(withGrant, nameNew); !errors.As(err, &ne) || ne.Code != NameUnavailable {
		t.Fatalf("without the function: %v", err)
	}
	if e := r.aud.last(); e.Target != audit.TargetSettingsHostname || e.Result != audit.Unavailable {
		t.Fatalf("audit = %+v", e)
	}

	// The root side refuses: each code has its result, the file is as before
	// and no timer runs.
	for code, result := range map[string]audit.Result{
		"already_in_state": audit.AlreadyInState, "rate_limited": audit.RateLimited, "admin_required": audit.AdminRequired,
		NameUnavailable: audit.Unavailable, "hostname_failed": audit.Failed, "busy": audit.Failed,
	} {
		r, n := nameRig(t, settings.Settings{LAN: true})
		before := rawFile(t, r.dir)
		n.failSet = &NameError{Code: code, RetryAfter: 7}
		err := r.c.SetHostname(withGrant, nameNew)
		if !errors.As(err, &ne) || ne.Code != code || ne.RetryAfter != 7 {
			t.Fatalf("%s: %v", code, err)
		}
		if strings.Contains(err.Error(), "oarfish-test") {
			t.Errorf("%s: the error text carries a name", code)
		}
		if e := r.aud.last(); e.Action != audit.SettingChanged || e.Target != audit.TargetSettingsHostname || e.Result != result {
			t.Fatalf("%s: audit = %+v", code, e)
		}
		if rawFile(t, r.dir) != before || r.c.State().Pending != nil {
			t.Fatalf("%s: something was left behind", code)
		}
		r.clk.Advance(Window)
		if got := n.list(); !slices.Equal(got, []string{"set g"}) {
			t.Fatalf("%s: calls %v", code, got)
		}
	}
}

// A confirmation that the root side does not hear is still a confirmation.
func TestHostnameConfirmStandsWhenTheRootSideFails(t *testing.T) {
	r, n := nameRig(t, settings.Settings{LAN: true})
	_ = r.c.SetHostname(withGrant, nameNew)
	n.failConf = true
	if err := r.c.Confirm(withGrant); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(Window)
	if got := n.list(); !slices.Equal(got, []string{"set g", "confirm"}) || n.now() != nameNew {
		t.Fatalf("calls %v", got)
	}
	if f := r.file(); f.Pending != nil || f.Notice != nil {
		t.Fatalf("file = %+v", f)
	}
}

// The tailnet setting and the update notice keep their value through a
// change of the name and its rollback.
func TestHostnameKeepsTheOtherSettings(t *testing.T) {
	r, _ := nameRig(t, settings.Settings{LAN: true, Tailnet: true, UpdateNoticeOff: true})
	_ = r.c.SetHostname(withGrant, nameNew)
	if f := r.file(); !f.LAN || !f.Tailnet || !f.UpdateNoticeOff {
		t.Fatalf("while it waits: %+v", f)
	}
	r.clk.Advance(Window)
	if f := r.file(); !f.LAN || !f.Tailnet || !f.UpdateNoticeOff || f.Notice == nil {
		t.Fatalf("afterwards: %+v", f)
	}
}
