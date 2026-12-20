package lanset

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/settings"
)

type fakeTailnet struct {
	mu          sync.Mutex
	calls       []string
	unavailable error
	failOpen    bool
}

func (f *fakeTailnet) Available() error { return f.unavailable }
func (f *fakeTailnet) Open(grant string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "open "+grant)
	if f.failOpen {
		return errors.New("fake failure")
	}
	return nil
}
func (f *fakeTailnet) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "close")
	return nil
}
func (f *fakeTailnet) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func tailnetRig(t *testing.T, initial settings.Settings) (*rig, *fakeTailnet) {
	t.Helper()
	r := newRig(t, &initial)
	tn := &fakeTailnet{}
	c, err := Open(Config{StateDir: r.dir, Clock: r.clk, Net: r.net, Tailnet: tn, Audit: r.aud.add})
	if err != nil {
		t.Fatal(err)
	}
	r.c = c
	return r, tn
}

var (
	withGrant = Who{User: "alice", CID: "0123456789abcdef", Grant: "g"}
	overTail  = Who{User: "alice", CID: "0123456789abcdef", FromLAN: true, FromTailnet: true}
)

// ADR 0012 A6 T-5: on waits for its confirmation and is taken back after 3
// minutes; the pending record is in the file before the shield goes down.
func TestTailnetOnIsTakenBack(t *testing.T) {
	r, tn := tailnetRig(t, settings.Settings{LAN: true})
	if err := r.c.SetTailnet(withGrant, true); err != nil {
		t.Fatal(err)
	}
	if f := r.file(); !f.Tailnet || f.Pending == nil || f.Pending.Kind != settings.KindTailnetOn {
		t.Fatalf("file %+v", f)
	}
	if got := tn.list(); !slices.Equal(got, []string{"open g"}) {
		t.Errorf("calls %v", got)
	}
	if st := r.c.State(); !st.Tailnet || st.Pending == nil {
		t.Errorf("state %+v", st)
	}
	r.clk.Advance(Window)
	if got := tn.list(); !slices.Equal(got, []string{"open g", "close"}) {
		t.Errorf("calls after the window %v", got)
	}
	f := r.file()
	if f.Tailnet || f.Pending != nil || f.Notice == nil || f.Notice.Kind != settings.KindTailnetOn {
		t.Errorf("file after the window %+v", f)
	}
	if e := r.aud.last(); e.Action != audit.SettingRolledBack || e.Target != audit.TargetSettingsTailnet {
		t.Errorf("audit %+v", e)
	}
}

// Confirmed over the tailnet itself, the change stays; off is applied at once
// and refused over the tailnet.
func TestTailnetConfirmAndOff(t *testing.T) {
	r, tn := tailnetRig(t, settings.Settings{LAN: true})
	if err := r.c.SetTailnet(withGrant, true); err != nil {
		t.Fatal(err)
	}
	if err := r.c.Confirm(overTail); err != nil {
		t.Fatal(err)
	}
	if f := r.file(); !f.Tailnet || f.Pending != nil {
		t.Fatalf("file %+v", f)
	}
	if err := r.c.SetTailnet(overTail, false); !errors.Is(err, ErrPathRequired) {
		t.Errorf("off over the tailnet: %v", err)
	}
	if err := r.c.SetLAN(local, false); !errors.Is(err, ErrTailnetOn) {
		t.Errorf("LAN off while tailnet is on: %v", err)
	}
	if err := r.c.SetTailnet(withGrant, false); err != nil {
		t.Fatal(err)
	}
	if f := r.file(); f.Tailnet || f.Pending != nil || r.c.State().Pending != nil {
		t.Errorf("file %+v", f)
	}
	if got := tn.list(); !slices.Equal(got, []string{"open g", "close"}) {
		t.Errorf("calls %v", got)
	}
	// The file without tailnet is schema 3 again.
	if data := string(settings.Encode(r.file())); data != `{"schema_version":3,"lan":"on","update_notice":"on"}`+"\n" {
		t.Errorf("file %s", data)
	}
}

// The refusals: LAN off, not available, a failing open, the same value.
func TestTailnetRefusals(t *testing.T) {
	r, tn := tailnetRig(t, settings.Settings{})
	if err := r.c.SetTailnet(withGrant, true); !errors.Is(err, ErrLANOff) {
		t.Errorf("with LAN off: %v", err)
	}
	r, tn = tailnetRig(t, settings.Settings{LAN: true})
	tn.unavailable = &UnavailableError{Reason: "not_managed"}
	var ue *UnavailableError
	if err := r.c.SetTailnet(withGrant, true); !errors.As(err, &ue) || ue.Reason != "not_managed" {
		t.Errorf("not available: %v", err)
	}
	tn.unavailable, tn.failOpen = nil, true
	if err := r.c.SetTailnet(withGrant, true); !errors.Is(err, ErrApply) {
		t.Errorf("a failing open: %v", err)
	}
	if f := r.file(); f.Tailnet || f.Pending != nil {
		t.Errorf("file after a failing open %+v", f)
	}
	if got := tn.list(); !slices.Equal(got, []string{"open g", "close"}) {
		t.Errorf("calls %v", got)
	}
	if err := r.c.SetTailnet(withGrant, false); !errors.Is(err, ErrAlreadyInState) {
		t.Errorf("off while off: %v", err)
	}
	// Without the part in the build.
	r = newRig(t, &settings.Settings{LAN: true})
	if err := r.c.SetTailnet(withGrant, true); !errors.As(err, &ue) {
		t.Errorf("without Tailnet: %v", err)
	}
}

// A pending change of tailnet is rolled back at the start, like every other.
func TestTailnetRollbackAtStart(t *testing.T) {
	dir := t.TempDir()
	if err := settings.Save(dir, settings.Settings{LAN: true, Tailnet: true, Pending: &settings.Pending{Kind: settings.KindTailnetOn}}); err != nil {
		t.Fatal(err)
	}
	c, err := Open(Config{StateDir: dir, Net: &fakeNet{}, Tailnet: &fakeTailnet{}})
	if err != nil {
		t.Fatal(err)
	}
	if !c.RolledBackAtStart() || c.State().Tailnet || !c.State().LAN {
		t.Fatalf("state %+v", c.State())
	}
	f, err := settings.Load(dir)
	if err != nil || f.Tailnet || f.Pending != nil || f.Notice == nil || !f.LAN {
		t.Errorf("file %+v %v", f, err)
	}
}

// DropTailnet ends the setting without a person and leaves a notice.
func TestDropTailnet(t *testing.T) {
	r, _ := tailnetRig(t, settings.Settings{LAN: true, Tailnet: true})
	r.c.DropTailnet()
	if f := r.file(); f.Tailnet || f.Notice == nil || f.Notice.Kind != settings.KindTailnetOn {
		t.Errorf("file %+v", f)
	}
	if e := r.aud.last(); e.Action != audit.SettingRolledBack || e.User != audit.NoUser || e.Target != audit.TargetSettingsTailnet {
		t.Errorf("audit %+v", e)
	}
}
