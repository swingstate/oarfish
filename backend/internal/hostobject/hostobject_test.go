package hostobject

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
)

type fakeBroker struct {
	gone        bool
	rows        []brokerclient.LedgerRow
	ledgerCode  brokerclient.Code
	statusCode  brokerclient.Code
	useCode     brokerclient.Code
	ledgerReads int
	statusReads int
	state       string
	uses        []string
}

func (f *fakeBroker) Available() bool { return !f.gone }

func (f *fakeBroker) HostLedger(context.Context, string) ([]brokerclient.LedgerRow, brokerclient.Code) {
	f.ledgerReads++
	return f.rows, f.ledgerCode
}

func (f *fakeBroker) TailscaleStatus(context.Context, string) (brokerclient.TailscaleStatus, brokerclient.Code) {
	f.statusReads++
	state := f.state
	if state == "" {
		state = "Running"
	}
	return brokerclient.TailscaleStatus{State: state}, f.statusCode
}

func (f *fakeBroker) TailscaleUse(_ context.Context, preflight, grant, _ string) brokerclient.Answer {
	f.uses = append(f.uses, preflight+" "+grant)
	if f.useCode == brokerclient.CodeSuccess {
		f.rows = []brokerclient.LedgerRow{{Kind: "package", Ref: "tailscale", State: "in_use", Plugin: "tailscale"}}
	}
	return brokerclient.Answer{Code: f.useCode}
}

type fixedInventory struct{ inv host.Inventory }

func (f fixedInventory) Inventory(context.Context) host.Inventory { return f.inv }

// installed is an inventory with a Tailscale package, its unit and interface.
func installed(present bool) fixedInventory {
	inv := host.Inventory{}
	for _, k := range []host.Kind{host.KindPackage, host.KindUnit, host.KindInterface} {
		r := host.KindResult{Kind: k, Status: host.StatusOK}
		if present {
			switch k {
			case host.KindPackage:
				r.Facts = []host.Fact{{Ref: "tailscale", State: host.StateInstalled, Install: host.InstallPackage, Version: "1.104.6"}}
			case host.KindUnit:
				r.Facts = []host.Fact{{Ref: "tailscaled.service", State: host.StatePresent, Active: "active"}}
			case host.KindInterface:
				r.Facts = []host.Fact{{Ref: "tailscale0", State: host.StatePresent}}
			}
		}
		inv.Kinds = append(inv.Kinds, r)
	}
	return fixedInventory{inv}
}

type rig struct {
	*Source
	b       *fakeBroker
	now     time.Time
	changed []string
}

func newRig(inv Inventory) *rig {
	r := &rig{b: &fakeBroker{ledgerCode: brokerclient.CodeSuccess, statusCode: brokerclient.CodeSuccess, useCode: brokerclient.CodeSuccess},
		now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	r.Source = New(Config{Broker: r.b, Inventory: inv, Table: host.Product, NewCID: func() string { return "0123456789abcdef" },
		Changed: func(ref string) { r.changed = append(r.changed, ref) }, Now: func() time.Time { return r.now }})
	return r
}

func (r *rig) object(t *testing.T) host.Object {
	t.Helper()
	o, ok := r.Object(context.Background(), "tailscale")
	if !ok {
		t.Fatal("no object")
	}
	return o
}

func TestObjectFromInventoryAndLedger(t *testing.T) {
	r := newRig(installed(true))
	o := r.object(t)
	if o.State != "foreign" || !o.Confirmable || o.Version != "1.104.6" || o.Unit != "active" || o.Interface != "tailscale0" {
		t.Fatalf("%+v", o)
	}
	if _, ok := r.Object(context.Background(), "demo-fake"); ok {
		t.Error("an object outside the table")
	}
	r.b.rows = []brokerclient.LedgerRow{{Kind: "package", Ref: "tailscale", State: "managed"}}
	if o := r.object(t); o.State != "foreign" || r.b.ledgerReads != 1 {
		t.Fatalf("the ledger was not kept: %+v, %d reads", o, r.b.ledgerReads)
	}
	r.now = r.now.Add(keep)
	if o := r.object(t); o.State != "managed" || r.b.ledgerReads != 2 {
		t.Fatalf("%+v, %d reads", o, r.b.ledgerReads)
	}
}

// Without the ledger nothing is said about what Oarfish may do with it.
func TestObjectWithoutTheLedgerIsUnknown(t *testing.T) {
	for _, set := range []func(*fakeBroker){
		func(b *fakeBroker) { b.gone = true },
		func(b *fakeBroker) { b.ledgerCode = brokerclient.CodeHostUnknown },
	} {
		r := newRig(installed(true))
		set(r.b)
		if o := r.object(t); o.State != "unknown" || o.Confirmable {
			t.Errorf("%+v", o)
		}
		if code := r.Use(context.Background(), "tailscale", host.PreflightID("package", "tailscale", "foreign"), "g", "c"); code != brokerclient.CodeHostUnknown {
			t.Errorf("use: %s", code)
		}
	}
}

func TestUseChecksTheFactsAgain(t *testing.T) {
	foreign := host.PreflightID("package", "tailscale", "foreign")
	r := newRig(installed(true))
	use := func(ref, preflight string) brokerclient.Code {
		return r.Use(context.Background(), ref, preflight, "grant", "0123456789abcdef")
	}
	if c := use("tailscale", host.PreflightID("package", "tailscale", "absent")); c != brokerclient.CodeHostChanged || len(r.b.uses) != 0 {
		t.Fatalf("%s %v", c, r.b.uses)
	}
	if c := use("docker", foreign); c != brokerclient.CodeBadRequest {
		t.Fatalf("%s", c)
	}
	r.b.useCode = brokerclient.CodeAdminRequired
	if c := use("tailscale", foreign); c != brokerclient.CodeAdminRequired || len(r.changed) != 0 {
		t.Fatalf("%s %v", c, r.changed)
	}
	r.b.useCode = brokerclient.CodeSuccess
	if c := use("tailscale", foreign); c != brokerclient.CodeSuccess || len(r.changed) != 1 {
		t.Fatalf("%s %v", c, r.changed)
	}
	// the ledger is read again at once
	if o := r.object(t); o.State != "in_use" || o.Confirmable {
		t.Fatalf("%+v", o)
	}
	if c := use("tailscale", foreign); c != brokerclient.CodeAlreadyInState || len(r.b.uses) != 2 {
		t.Fatalf("%s %v", c, r.b.uses)
	}

	gone := newRig(installed(false))
	if c := gone.Use(context.Background(), "tailscale", foreign, "g", "c"); c != brokerclient.CodeHostChanged || len(gone.b.uses) != 0 {
		t.Fatalf("absent: %s", c)
	}
}

// One read serves every asker for a few seconds, a refusal too.
func TestStatusIsKeptShortly(t *testing.T) {
	r := newRig(installed(true))
	r.b.statusCode = brokerclient.CodeTailscaleDaemonUnreachable
	for range 3 {
		if _, c := r.Status(context.Background()); c != brokerclient.CodeTailscaleDaemonUnreachable {
			t.Fatal(c)
		}
	}
	if r.b.statusReads != 1 {
		t.Fatalf("%d reads", r.b.statusReads)
	}
	r.now = r.now.Add(keep)
	r.b.statusCode = brokerclient.CodeSuccess
	if st, c := r.Status(context.Background()); c != brokerclient.CodeSuccess || st.State != "Running" || r.b.statusReads != 2 {
		t.Fatalf("%+v %s %d", st, c, r.b.statusReads)
	}
	r.b.gone, r.now = true, r.now.Add(keep)
	if _, c := r.Status(context.Background()); c != brokerclient.CodeUnavailable {
		t.Fatal(c)
	}
}

type fakePackages struct {
	gone      bool
	code      brokerclient.Code
	operation brokerclient.Operation
	started   []string
}

func (f *fakePackages) Available() bool { return !f.gone }

func (f *fakePackages) EnginePackage(_ context.Context, engine string, action brokerclient.PackageAction, plan, preflight, grant, _ string) brokerclient.Code {
	f.started = append(f.started, fmt.Sprintf("engine %s %s %q %q %s", engine, action, plan, preflight, grant))
	return f.code
}

func (f *fakePackages) TailscalePackage(_ context.Context, action brokerclient.PackageAction, plan, preflight, grant, _ string) brokerclient.Code {
	f.started = append(f.started, fmt.Sprintf("%s %q %q %s", action, plan, preflight, grant))
	return f.code
}

func (f *fakePackages) OperationStatus(context.Context, string, string) (brokerclient.Operation, brokerclient.Code) {
	return f.operation, brokerclient.CodeSuccess
}

// A plan and an installation need an absent object, a removal a managed one;
// an installation and a removal need the facts the page showed. Nothing else
// reaches the broker.
func TestPackageChecksTheState(t *testing.T) {
	managed := []brokerclient.LedgerRow{{Kind: "package", Ref: "tailscale", State: "managed", Plugin: "tailscale"}}
	plan, install, remove := brokerclient.PackagePlanAction, brokerclient.PackageInstallAction, brokerclient.PackageRemoveAction
	cases := []struct {
		name    string
		present bool
		rows    []brokerclient.LedgerRow
		ledger  brokerclient.Code
		action  brokerclient.PackageAction
		stale   bool
		want    brokerclient.Code
	}{
		{"plan", false, nil, brokerclient.CodeSuccess, plan, false, brokerclient.CodeAccepted},
		{"plan needs no facts", false, nil, brokerclient.CodeSuccess, plan, true, brokerclient.CodeAccepted},
		{"install", false, nil, brokerclient.CodeSuccess, install, false, brokerclient.CodeAccepted},
		{"install, other facts", false, nil, brokerclient.CodeSuccess, install, true, brokerclient.CodeHostChanged},
		{"remove", true, managed, brokerclient.CodeSuccess, remove, false, brokerclient.CodeAccepted},
		{"remove, other facts", true, managed, brokerclient.CodeSuccess, remove, true, brokerclient.CodeHostChanged},
		{"install over a foreign one", true, nil, brokerclient.CodeSuccess, install, false, brokerclient.CodeHostForeignPresent},
		{"remove a foreign one", true, nil, brokerclient.CodeSuccess, remove, false, brokerclient.CodeHostNotManaged},
		{"install what is managed", true, managed, brokerclient.CodeSuccess, install, false, brokerclient.CodeAlreadyInState},
		{"no ledger", false, nil, brokerclient.CodeUnavailable, install, false, brokerclient.CodeHostUnknown},
	}
	for _, c := range cases {
		r := newRig(installed(c.present))
		r.b.rows, r.b.ledgerCode = c.rows, c.ledger
		pk := &fakePackages{code: brokerclient.CodeAccepted}
		r.cfg.Packages = pk
		preflight := r.object(t).Preflight
		if c.stale {
			preflight = strings.Repeat("0", 64)
		}
		got := r.Package(context.Background(), "tailscale", c.action, "p", preflight, "g", "0123456789abcdef")
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		if reached := len(pk.started) == 1; reached != (c.want == brokerclient.CodeAccepted) {
			t.Errorf("%s: started %v", c.name, pk.started)
		}
		if c.name == "plan needs no facts" && pk.started[0] != `plan "p" "" g` {
			t.Errorf("a plan sends no facts: %v", pk.started)
		}
	}
	r := newRig(installed(false))
	if got := r.Package(context.Background(), "nginx", plan, "", "", "g", "c"); got != brokerclient.CodeBadRequest {
		t.Errorf("unknown ref: %s", got)
	}
	if got := r.Package(context.Background(), "tailscale", plan, "", "", "g", "c"); got != brokerclient.CodeUnavailable {
		t.Errorf("without the broker's package operations: %s", got)
	}
}

// Only the end of an operation drops what was read and says that something
// changed.
func TestOperationEndDropsWhatWasRead(t *testing.T) {
	r := newRig(installed(false))
	pk := &fakePackages{operation: brokerclient.Operation{Name: "tailscale.install"}}
	r.cfg.Packages = pk
	refreshed := 0
	r.cfg.Refresh = func() { refreshed++ }
	r.object(t)
	read := func() {
		if _, code := r.Operation(context.Background(), "tailscale", "o", "c"); code != brokerclient.CodeSuccess {
			t.Fatal(code)
		}
		r.object(t)
	}
	read()
	if r.b.ledgerReads != 1 || len(r.changed) != 0 || refreshed != 0 {
		t.Fatalf("a running one: %d reads, %v", r.b.ledgerReads, r.changed)
	}
	pk.operation.Done = true
	read()
	if r.b.ledgerReads != 2 || len(r.changed) != 1 || refreshed != 1 {
		t.Fatalf("an ended one: %d reads, %v", r.b.ledgerReads, r.changed)
	}
}

type fakeControl struct {
	code brokerclient.Code
	got  []string
}

func (f *fakeControl) Available() bool { return true }

func (f *fakeControl) TailscaleControl(_ context.Context, a brokerclient.TailscaleAction, grant, _ string) brokerclient.Code {
	f.got = append(f.got, string(a)+" "+grant)
	return f.code
}

// Sign-in and sign-out only for what Oarfish set up, connect and disconnect for
// what it uses too. A change drops what was read of the daemon.
func TestControlChecksTheState(t *testing.T) {
	row := func(state string) []brokerclient.LedgerRow {
		return []brokerclient.LedgerRow{{Kind: "package", Ref: "tailscale", State: state, Plugin: "tailscale"}}
	}
	login, up, down, logout := brokerclient.TailscaleLogin, brokerclient.TailscaleUp, brokerclient.TailscaleDown, brokerclient.TailscaleLogout
	for state, want := range map[string]map[brokerclient.TailscaleAction]brokerclient.Code{
		"": {login: brokerclient.CodeHostNotManaged, up: brokerclient.CodeHostUseNotConfirmed,
			down: brokerclient.CodeHostUseNotConfirmed, logout: brokerclient.CodeHostNotManaged},
		"in_use": {login: brokerclient.CodeHostNotManaged, up: brokerclient.CodeSuccess,
			down: brokerclient.CodeSuccess, logout: brokerclient.CodeHostNotManaged},
		"managed": {login: brokerclient.CodeSuccess, up: brokerclient.CodeSuccess,
			down: brokerclient.CodeSuccess, logout: brokerclient.CodeSuccess},
	} {
		for action, code := range want {
			r := newRig(installed(true))
			if state != "" {
				r.b.rows = row(state)
			}
			c := &fakeControl{code: brokerclient.CodeSuccess}
			r.cfg.Control = c
			r.Status(context.Background())
			got := r.Control(context.Background(), "tailscale", action, "g", "0123456789abcdef")
			if got != code || (len(c.got) == 1) != (code == brokerclient.CodeSuccess) {
				t.Errorf("%q %s: %s %v", state, action, got, c.got)
			}
			r.Status(context.Background())
			if r.b.statusReads != 2 {
				t.Errorf("%q %s: the state read before was used again", state, action)
			}
		}
	}
}

// A change of the state word drops what the plugin's page kept.
func TestStatusReportsAChangeOfState(t *testing.T) {
	r := newRig(installed(true))
	read := func(state string) {
		r.b.state = state
		r.Status(context.Background())
		r.now = r.now.Add(keep)
	}
	read("NeedsLogin")
	read("NeedsLogin")
	if len(r.changed) != 0 {
		t.Fatalf("%v", r.changed)
	}
	read("Running")
	r.b.statusCode = brokerclient.CodeTailscaleCLIFailed
	read("Stopped")
	r.b.statusCode = brokerclient.CodeSuccess
	read("Running")
	if len(r.changed) != 1 || r.changed[0] != "tailscale" {
		t.Fatalf("%v", r.changed)
	}
}

func (f *fakeBroker) TailscaleAdopt(_ context.Context, preflight, grant, _ string) brokerclient.Answer {
	f.uses = append(f.uses, "adopt "+preflight+" "+grant)
	return brokerclient.Answer{Code: f.useCode}
}

// The engine Podman takes the same package operations through the engine call
// of the client, never a purge, and never the call of Tailscale.
func TestPackageOfTheEngine(t *testing.T) {
	podman := func(present bool) fixedInventory {
		inv := host.Inventory{}
		for _, k := range []host.Kind{host.KindPackage, host.KindUnit, host.KindInterface, host.KindContainerEngine} {
			r := host.KindResult{Kind: k, Status: host.StatusOK}
			if present && k == host.KindPackage {
				r.Facts = []host.Fact{{Ref: "podman", State: host.StateInstalled, Install: host.InstallPackage, Version: "5.4.2"}}
			}
			inv.Kinds = append(inv.Kinds, r)
		}
		return fixedInventory{inv}
	}
	managed := []brokerclient.LedgerRow{{Kind: "package", Ref: "podman", State: "managed", Plugin: "containers"}}
	cases := []struct {
		name    string
		present bool
		rows    []brokerclient.LedgerRow
		action  brokerclient.PackageAction
		want    brokerclient.Code
		started string
	}{
		{"plan", false, nil, brokerclient.PackagePlanAction, brokerclient.CodeAccepted, `engine podman plan "p" "" g`},
		{"install", false, nil, brokerclient.PackageInstallAction, brokerclient.CodeAccepted, `engine podman install "p"`},
		{"remove", true, managed, brokerclient.PackageRemoveAction, brokerclient.CodeAccepted, `engine podman remove "p"`},
		{"purge", true, managed, brokerclient.PackagePurgeAction, brokerclient.CodeBadRequest, ""},
		{"install over a foreign one", true, nil, brokerclient.PackageInstallAction, brokerclient.CodeHostForeignPresent, ""},
		{"remove a foreign one", true, nil, brokerclient.PackageRemoveAction, brokerclient.CodeHostNotManaged, ""},
	}
	for _, c := range cases {
		r := newRig(podman(c.present))
		r.b.rows = c.rows
		pk := &fakePackages{code: brokerclient.CodeAccepted}
		r.cfg.Packages = pk
		o, ok := r.Object(context.Background(), "podman")
		if !ok {
			t.Fatal("no object")
		}
		if got := r.Package(context.Background(), "podman", c.action, "p", o.Preflight, "g", "0123456789abcdef"); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		if (len(pk.started) == 1) != (c.want == brokerclient.CodeAccepted) || len(pk.started) == 1 && !strings.HasPrefix(pk.started[0], c.started) {
			t.Errorf("%s: started %q", c.name, pk.started)
		}
	}
}
