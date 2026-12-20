package server

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/lanset"
)

// Access through the tailnet (ADR 0012 A6, G9.4). The setting tailnet_access
// is the person's; this part keeps the daemon's shield and the tailnet
// listeners in step with it:
//
//   - the shield goes down only with the grant of the person who switches the
//     setting on (tailscale.shields_down); it goes up without one whenever the
//     setting is off, the change was not confirmed, the plugin is not active
//     or Oarfish does not manage the daemon (tailscale.shields_up);
//   - a tailnet listener opens only while the setting is on, on an address
//     that the daemon names and the device holds (lanaddr Tailnet);
//   - nothing here runs as root, and a broker without the two operations (a
//     component set before G9.4) makes the setting unavailable.
//
// The addresses come from the broker's tailscale.status, the source the
// plugin's provider reads too, so no plugin process needs to run.

// TailnetBroker is what tailnet access needs of the broker.
type TailnetBroker interface {
	Available() bool
	Status(ctx context.Context, cid string) (brokerclient.Status, brokerclient.Code)
	HostLedger(ctx context.Context, cid string) ([]brokerclient.LedgerRow, brokerclient.Code)
	TailscaleStatus(ctx context.Context, cid string) (brokerclient.TailscaleStatus, brokerclient.Code)
	TailscaleShields(ctx context.Context, down bool, grant, cid string) brokerclient.Code
}

var _ TailnetBroker = (*brokerclient.Client)(nil)

// TailnetInterval is how often the addresses are asked for and the shield is
// kept in step (ADR 0012 A6 T-1, T-7).
const TailnetInterval = 5 * time.Minute

// The reasons why the setting cannot be switched on. The page has a text for
// each.
const (
	TailnetBrokerUnavailable = "broker_unavailable"
	TailnetNeedsComponentSet = "needs_component_set"
	TailnetPluginInactive    = "plugin_inactive"
	TailnetNotManaged        = "not_managed"
	TailnetNotConnected      = "not_connected"
)

// TailnetConfig configures TailnetAccess.
type TailnetConfig struct {
	Broker TailnetBroker
	// PluginActive says that the plugin tailscale is active.
	PluginActive func(context.Context) bool
	// Filter keeps of the daemon's addresses those that are tailnet addresses
	// of the device now (lanaddr.Reader.Tailnet).
	Filter func([]netip.Addr) []netip.Addr
	// Wanted says that the setting is on.
	Wanted func() bool
	// Changed is called after the addresses changed, so that the listeners
	// follow at once (LANRuntime.Sync). May be nil.
	Changed func()
	// Lapse switches the setting off when it can no longer hold: the plugin is
	// not active, Oarfish no longer manages the daemon, or the component set
	// lost the operations (lanset Controller.DropTailnet). May be nil.
	Lapse func()
	// Interval is TailnetInterval by default; Timeout bounds one pass.
	Interval time.Duration
	Timeout  time.Duration
	NewID    func() string
	Log      func(msg string, args ...any)
}

// TailnetAccess keeps the shield and the tailnet listeners in step with the
// setting. It is the lanset.Tailnet of the service.
type TailnetAccess struct {
	cfg TailnetConfig

	mu    sync.Mutex
	open  bool
	cands []netip.Addr
	// reason is the cheap check of the last pass or call, for the page.
	reason   string
	reasonAt time.Time
	// retryUp: the last try to bring the shield up failed.
	retryUp bool
}

var _ lanset.Tailnet = (*TailnetAccess)(nil)

// NewTailnetAccess returns the part; Run keeps it in step.
func NewTailnetAccess(cfg TailnetConfig) *TailnetAccess {
	if cfg.Interval <= 0 {
		cfg.Interval = TailnetInterval
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	if cfg.Changed == nil {
		cfg.Changed = func() {}
	}
	return &TailnetAccess{cfg: cfg}
}

// prerequisites is the check without the daemon: the broker has the two
// operations, the plugin is active, the ledger holds a daemon Oarfish manages.
// It runs no worker.
func (t *TailnetAccess) prerequisites(ctx context.Context) string {
	b := t.cfg.Broker
	if b == nil || !b.Available() {
		return TailnetBrokerUnavailable
	}
	st, code := b.Status(ctx, t.cfg.NewID())
	if code != brokerclient.CodeSuccess {
		return TailnetBrokerUnavailable
	}
	if !slices.Contains(st.Operations, brokerclient.OpTailscaleShieldsDown) || !slices.Contains(st.Operations, brokerclient.OpTailscaleShieldsUp) {
		return TailnetNeedsComponentSet
	}
	if t.cfg.PluginActive == nil || !t.cfg.PluginActive(ctx) {
		return TailnetPluginInactive
	}
	if !t.managed(ctx) {
		return TailnetNotManaged
	}
	return ""
}

func (t *TailnetAccess) managed(ctx context.Context) bool {
	rows, code := t.cfg.Broker.HostLedger(ctx, t.cfg.NewID())
	if code != brokerclient.CodeSuccess {
		return false
	}
	return slices.ContainsFunc(rows, func(r brokerclient.LedgerRow) bool {
		return r.Kind == "package" && r.Ref == "tailscale" && r.State == "managed"
	})
}

// addresses asks the daemon for its addresses; none unless it is connected.
func (t *TailnetAccess) addresses(ctx context.Context) ([]netip.Addr, bool) {
	st, code := t.cfg.Broker.TailscaleStatus(ctx, t.cfg.NewID())
	if code != brokerclient.CodeSuccess || st.State != "Running" || st.Offline {
		return nil, false
	}
	var out []netip.Addr
	for _, s := range st.Addresses {
		if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, a)
		}
	}
	return out, len(out) > 0
}

// Reason is why the setting cannot be switched on now, without asking the
// daemon, or "". It is kept for 15 s, so that the settings page does not ask
// the broker with every load.
func (t *TailnetAccess) Reason(ctx context.Context) string {
	t.mu.Lock()
	if !t.reasonAt.IsZero() && time.Since(t.reasonAt) < 15*time.Second {
		r := t.reason
		t.mu.Unlock()
		return r
	}
	t.mu.Unlock()
	r := t.prerequisites(ctx)
	t.mu.Lock()
	t.reason, t.reasonAt = r, time.Now()
	t.mu.Unlock()
	return r
}

// Available is the full check before the setting goes on: the prerequisites
// and a daemon that is connected. It keeps the addresses it read.
func (t *TailnetAccess) Available() error {
	ctx, cancel := context.WithTimeout(context.Background(), t.cfg.Timeout)
	defer cancel()
	if r := t.prerequisites(ctx); r != "" {
		return &lanset.UnavailableError{Reason: r}
	}
	addrs, ok := t.addresses(ctx)
	if !ok {
		return &lanset.UnavailableError{Reason: TailnetNotConnected}
	}
	t.mu.Lock()
	t.cands = addrs
	t.mu.Unlock()
	return nil
}

var errShields = errors.New("the shield could not be changed")

// Open brings the shield down with the person's grant and lets the
// listeners open.
func (t *TailnetAccess) Open(grant string) error {
	ctx, cancel := context.WithTimeout(context.Background(), t.cfg.Timeout)
	defer cancel()
	if code := t.cfg.Broker.TailscaleShields(ctx, true, grant, t.cfg.NewID()); code != brokerclient.CodeSuccess {
		t.cfg.Log("the shield of the tailnet could not be brought down", "code", string(code))
		return errShields
	}
	t.mu.Lock()
	t.open = true
	t.mu.Unlock()
	t.cfg.Changed()
	return nil
}

// Close closes the listeners first and then brings the shield up. A broker
// without the operation, or a daemon Oarfish does not manage, has no shield
// of Oarfish's to bring up.
func (t *TailnetAccess) Close() error {
	t.mu.Lock()
	t.open, t.cands = false, nil
	t.mu.Unlock()
	t.cfg.Changed()
	ctx, cancel := context.WithTimeout(context.Background(), t.cfg.Timeout)
	defer cancel()
	err := t.shieldsUp(ctx)
	t.mu.Lock()
	t.retryUp = err != nil
	t.mu.Unlock()
	return err
}

func (t *TailnetAccess) shieldsUp(ctx context.Context) error {
	if t.cfg.Broker == nil || !t.cfg.Broker.Available() {
		return errShields
	}
	switch code := t.cfg.Broker.TailscaleShields(ctx, false, "", t.cfg.NewID()); code {
	case brokerclient.CodeSuccess, brokerclient.CodeOperationUnknown, brokerclient.CodeHostNotManaged, brokerclient.CodeHostUseNotConfirmed:
		return nil
	default:
		t.cfg.Log("the shield of the tailnet could not be brought up", "code", string(code))
		return errShields
	}
}

// Addresses are the tailnet addresses on which a listener may open now: none
// while the setting is not in force.
func (t *TailnetAccess) Addresses() []netip.Addr {
	t.mu.Lock()
	open, cands := t.open, slices.Clone(t.cands)
	t.mu.Unlock()
	if !open || len(cands) == 0 || t.cfg.Filter == nil {
		return nil
	}
	return t.cfg.Filter(cands)
}

// Run keeps the part in step until ctx ends: once at once, then every
// Interval.
func (t *TailnetAccess) Run(ctx context.Context) {
	t.step(ctx, true)
	tick := time.NewTicker(t.cfg.Interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			t.step(ctx, false)
		}
	}
}

// step is one pass. With the setting on and the prerequisites met, the
// addresses are read again and the listeners may open; the shield stays as
// the broker keeps it (down since the person's change). Otherwise the
// listeners close and the shield is brought up: at the first pass always,
// later when something was open, and again after a failure.
func (t *TailnetAccess) step(ctx context.Context, first bool) {
	ctx, cancel := context.WithTimeout(ctx, t.cfg.Timeout)
	defer cancel()
	reason := ""
	if t.cfg.Wanted() {
		reason = t.prerequisites(ctx)
	}
	t.mu.Lock()
	t.reason, t.reasonAt = reason, time.Now()
	t.mu.Unlock()
	if t.cfg.Wanted() && reason != "" && reason != TailnetBrokerUnavailable && t.cfg.Lapse != nil {
		// A broker that does not answer for a moment does not end the setting;
		// the other reasons do, so that the setting never says on while the
		// shield is up.
		t.cfg.Lapse()
	}
	if t.cfg.Wanted() && reason == "" {
		addrs, _ := t.addresses(ctx)
		t.mu.Lock()
		changed := !t.open || !slices.Equal(addrs, t.cands)
		t.open, t.cands = true, addrs
		t.mu.Unlock()
		if changed {
			t.cfg.Changed()
		}
		return
	}
	t.mu.Lock()
	wasOpen, retry := t.open, t.retryUp
	t.open, t.cands = false, nil
	t.mu.Unlock()
	if wasOpen {
		t.cfg.Changed()
	}
	if first || wasOpen || retry {
		err := t.shieldsUp(ctx)
		t.mu.Lock()
		t.retryUp = err != nil // tried again at the next pass
		t.mu.Unlock()
	}
}
