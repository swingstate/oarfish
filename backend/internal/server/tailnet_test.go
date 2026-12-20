package server

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/lanset"
)

type tailnetBroker struct {
	mu        sync.Mutex
	down      bool // operations of the component set
	ops       []string
	ledger    []brokerclient.LedgerRow
	status    brokerclient.TailscaleStatus
	statusErr brokerclient.Code
	shields   []string
	shieldErr brokerclient.Code
	gone      bool
}

func newTailnetBroker() *tailnetBroker {
	return &tailnetBroker{
		ops:    []string{"status", brokerclient.OpTailscaleShieldsDown, brokerclient.OpTailscaleShieldsUp},
		ledger: []brokerclient.LedgerRow{{Kind: "package", Ref: "tailscale", State: "managed", Plugin: "tailscale"}},
		status: brokerclient.TailscaleStatus{State: "Running", Addresses: []string{"100.64.0.7", "fd7a:115c:a1e0::7"}},
	}
}

func (b *tailnetBroker) Available() bool { return !b.gone }
func (b *tailnetBroker) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	return brokerclient.Status{Operations: b.ops, PluginSystem: true}, brokerclient.CodeSuccess
}
func (b *tailnetBroker) HostLedger(context.Context, string) ([]brokerclient.LedgerRow, brokerclient.Code) {
	return b.ledger, brokerclient.CodeSuccess
}
func (b *tailnetBroker) TailscaleStatus(context.Context, string) (brokerclient.TailscaleStatus, brokerclient.Code) {
	if b.statusErr != "" {
		return brokerclient.TailscaleStatus{}, b.statusErr
	}
	return b.status, brokerclient.CodeSuccess
}
func (b *tailnetBroker) TailscaleShields(_ context.Context, down bool, grant, _ string) brokerclient.Code {
	b.mu.Lock()
	defer b.mu.Unlock()
	if down {
		b.shields = append(b.shields, "down "+grant)
	} else {
		b.shields = append(b.shields, "up")
	}
	if b.shieldErr != "" {
		return b.shieldErr
	}
	return brokerclient.CodeSuccess
}
func (b *tailnetBroker) calls() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.shields)
}

type tailnetRig struct {
	b       *tailnetBroker
	t       *TailnetAccess
	wanted  bool
	active  bool
	changed int
	lapsed  int
}

func newTailnetRig() *tailnetRig {
	r := &tailnetRig{b: newTailnetBroker(), active: true}
	r.t = NewTailnetAccess(TailnetConfig{
		Broker:       r.b,
		PluginActive: func(context.Context) bool { return r.active },
		Filter:       func(c []netip.Addr) []netip.Addr { return c },
		Wanted:       func() bool { return r.wanted },
		Changed:      func() { r.changed++ },
		Lapse:        func() { r.lapsed++; r.wanted = false },
		NewID:        func() string { return "0123456789abcdef" },
	})
	return r
}

func reasonOf(err error) string {
	var ue *lanset.UnavailableError
	if errors.As(err, &ue) {
		return ue.Reason
	}
	return ""
}

// ADR 0012 A6 T-5, T-7: what the setting needs before it goes on.
func TestTailnetAvailable(t *testing.T) {
	r := newTailnetRig()
	if err := r.t.Available(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		change func(*tailnetRig)
		want   string
	}{
		{func(r *tailnetRig) { r.b.gone = true }, TailnetBrokerUnavailable},
		{func(r *tailnetRig) { r.b.ops = []string{"status"} }, TailnetNeedsComponentSet},
		{func(r *tailnetRig) { r.active = false }, TailnetPluginInactive},
		{func(r *tailnetRig) { r.b.ledger[0].State = "in_use" }, TailnetNotManaged},
		{func(r *tailnetRig) { r.b.ledger = nil }, TailnetNotManaged},
		{func(r *tailnetRig) { r.b.status.State = "Stopped" }, TailnetNotConnected},
		{func(r *tailnetRig) { r.b.status.Offline = true }, TailnetNotConnected},
		{func(r *tailnetRig) { r.b.statusErr = brokerclient.CodeRateLimited }, TailnetNotConnected},
	} {
		r := newTailnetRig()
		c.change(r)
		if got := reasonOf(r.t.Available()); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// Open brings the shield down with the grant and opens the addresses; Close
// closes them and brings the shield up without a grant.
func TestTailnetOpenClose(t *testing.T) {
	r := newTailnetRig()
	if len(r.t.Addresses()) != 0 {
		t.Fatal("addresses before the setting")
	}
	if err := r.t.Available(); err != nil {
		t.Fatal(err)
	}
	if err := r.t.Open("g"); err != nil {
		t.Fatal(err)
	}
	if got := r.t.Addresses(); len(got) != 2 || r.changed != 1 {
		t.Errorf("addresses %v, changed %d", got, r.changed)
	}
	if err := r.t.Close(); err != nil {
		t.Fatal(err)
	}
	if got := r.t.Addresses(); len(got) != 0 || r.changed != 2 {
		t.Errorf("addresses %v, changed %d", got, r.changed)
	}
	if got := r.b.calls(); !slices.Equal(got, []string{"down g", "up"}) {
		t.Errorf("calls %v", got)
	}
	// A failing down opens nothing.
	r = newTailnetRig()
	r.b.shieldErr = brokerclient.CodeAdminRequired
	if err := r.t.Open("g"); err == nil || len(r.t.Addresses()) != 0 {
		t.Errorf("open with a refused down: %v", err)
	}
	// Close of a broker without the operation, or of a daemon Oarfish does
	// not manage, is no error: there is nothing of Oarfish's to bring up.
	for _, code := range []brokerclient.Code{brokerclient.CodeOperationUnknown, brokerclient.CodeHostNotManaged} {
		r := newTailnetRig()
		r.b.shieldErr = code
		if err := r.t.Close(); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
}

// The passes: the first one brings the shield up while the setting is off;
// with the setting on the addresses follow the daemon; a prerequisite that is
// gone ends the setting and brings the shield up.
func TestTailnetSteps(t *testing.T) {
	r := newTailnetRig()
	r.t.step(context.Background(), true)
	if got := r.b.calls(); !slices.Equal(got, []string{"up"}) {
		t.Errorf("first pass with the setting off: %v", got)
	}
	r.t.step(context.Background(), false)
	if got := r.b.calls(); len(got) != 1 {
		t.Errorf("a later pass sent again: %v", got)
	}

	r = newTailnetRig()
	r.wanted = true
	r.t.step(context.Background(), true)
	if got := r.t.Addresses(); len(got) != 2 || len(r.b.calls()) != 0 || r.changed != 1 {
		t.Errorf("first pass with the setting on: %v %v %d", got, r.b.calls(), r.changed)
	}
	r.b.status.Addresses = []string{"100.64.0.8"}
	r.t.step(context.Background(), false)
	if got := r.t.Addresses(); len(got) != 1 || got[0].String() != "100.64.0.8" || r.changed != 2 {
		t.Errorf("addresses did not follow: %v %d", got, r.changed)
	}
	r.active = false
	r.t.step(context.Background(), false)
	if r.lapsed != 1 || len(r.t.Addresses()) != 0 || !slices.Equal(r.b.calls(), []string{"up"}) {
		t.Errorf("plugin gone: lapsed %d, %v, %v", r.lapsed, r.t.Addresses(), r.b.calls())
	}

	// A broker that does not answer for a moment does not end the setting.
	r = newTailnetRig()
	r.wanted = true
	r.b.gone = true
	r.t.step(context.Background(), false)
	if r.lapsed != 0 || !r.wanted {
		t.Error("a broker away ended the setting")
	}

	// A failed try to bring the shield up is repeated at the next pass.
	r = newTailnetRig()
	r.b.shieldErr = brokerclient.CodeBusy
	r.t.step(context.Background(), true)
	r.b.shieldErr = ""
	r.t.step(context.Background(), false)
	r.t.step(context.Background(), false)
	if got := r.b.calls(); !slices.Equal(got, []string{"up", "up"}) {
		t.Errorf("retry: %v", got)
	}
}
