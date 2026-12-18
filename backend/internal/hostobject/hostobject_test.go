package hostobject

import (
	"context"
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
	uses        []string
}

func (f *fakeBroker) Available() bool { return !f.gone }

func (f *fakeBroker) HostLedger(context.Context, string) ([]brokerclient.LedgerRow, brokerclient.Code) {
	f.ledgerReads++
	return f.rows, f.ledgerCode
}

func (f *fakeBroker) TailscaleStatus(context.Context, string) (brokerclient.TailscaleStatus, brokerclient.Code) {
	f.statusReads++
	return brokerclient.TailscaleStatus{State: "Running"}, f.statusCode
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
	if _, ok := r.Object(context.Background(), "docker"); ok {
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
