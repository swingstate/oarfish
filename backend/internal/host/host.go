// Package host is the read-only host inventory of the core (ADR 0015 P10 H1,
// H2; G8.2). It says what else runs on the host: services of the software
// table, packages, virtual interfaces, kernel features, the network and
// firewall backends, who owns name resolution, listening ports, default
// routes, container engines and other managers.
//
// The rules are those of the detection of ADR 0007: typed facts of a closed
// set of kinds, bounded reads (at most MaxFacts facts per kind), files only,
// no program, no generic query, no shell. Unit facts come through the
// existing read path of the service list (UnitSource), which is the one place
// that runs systemctl. The package never reads /etc/passwd, a host name or a
// hardware address, and no answer holds a host name, a user name or an
// address. It reads on demand only: no timer, no write. A fact that cannot be
// read is unknown, never absent.
//
// The package is not under internal/plugin: the service imports no plugin
// package (ADR 0015 A3), and this one is the core's.
package host

import (
	"context"
	"io/fs"
	"sync"
	"time"
)

// SchemaVersion is the version of the inventory layout (GET /api/v1/host).
// Adding fields does not change it; changing or removing one does.
const SchemaVersion = 1

// Kind is a kind of host fact (H2). The set is closed.
type Kind string

const (
	KindUnit            Kind = "unit"
	KindPackage         Kind = "package"
	KindInterface       Kind = "interface"
	KindKernelFeature   Kind = "kernel_feature"
	KindNetworkBackend  Kind = "network_backend"
	KindResolver        Kind = "resolver"
	KindListener        Kind = "listener"
	KindRoute           Kind = "route"
	KindFirewallBackend Kind = "firewall_backend"
	KindContainerEngine Kind = "container_engine"
	KindManager         Kind = "manager"
)

// Kinds is every kind, in the order of H2 (package_origin and the root reads
// are built by the first step that needs them).
var Kinds = []Kind{KindUnit, KindPackage, KindInterface, KindKernelFeature, KindNetworkBackend, KindResolver,
	KindListener, KindRoute, KindFirewallBackend, KindContainerEngine, KindManager}

// Status of one kind: ok (its facts were read), unknown (a needed source could
// not be read; the facts are then empty, never "absent").
const (
	StatusOK      = "ok"
	StatusUnknown = "unknown"
)

// Limits.
const (
	// MaxFacts is the most facts of one kind (H1).
	MaxFacts = 64
	// FileTTL is how long an answer of the file reads is kept (H1, ADR 0014
	// S7); RootTTL that of a root read, of which G8.2 builds none.
	FileTTL = 10 * time.Second
	RootTTL = 60 * time.Second
)

// Fact is one fact. Ref and the words are from compiled-in sets or are
// checked names (an interface name, a port number); no field carries free
// text of the host. Which fields are set depends on the kind (docs/DETECTION.md,
// "Host inventory").
type Fact struct {
	// Ref names the object: a ref of the software table or of a generic
	// table, an interface name, a feature, a family and port.
	Ref string `json:"ref"`
	// State is the kind's closed word (see states).
	State string `json:"state"`
	// Unit facts: systemd's ActiveState word and the start mode.
	Active    string `json:"active,omitempty"`
	StartMode string `json:"start_mode,omitempty"`
	// Install is how a package is installed: package, binary, snap.
	Install string `json:"install,omitempty"`
	// Version is the installed version of a package, checked characters only.
	Version string `json:"version,omitempty"`
	// Config is "present" when a backend's configuration exists.
	Config string `json:"config,omitempty"`
	// Listener facts.
	Family string `json:"family,omitempty"`
	Port   int    `json:"port,omitempty"`
	Scope  string `json:"scope,omitempty"`
	Owner  string `json:"owner,omitempty"`
	// Interface is the interface of a default route.
	Interface string `json:"interface,omitempty"`
}

// KindResult is the answer for one kind.
type KindResult struct {
	Kind      Kind   `json:"kind"`
	Status    string `json:"status"`
	Facts     []Fact `json:"facts"`
	Truncated bool   `json:"truncated"`
}

// Inventory is the whole answer.
type Inventory struct {
	SchemaVersion int          `json:"schema_version"`
	Kinds         []KindResult `json:"kinds"`
}

// UnitRow is what the inventory needs of a service of the list.
type UnitRow struct {
	Name, LoadState, ActiveState, StartMode string
}

// UnitSource is the existing read path of the services (ADR 0011-current
// section 6). ok is false when the list could not be read.
type UnitSource func(ctx context.Context) (rows []UnitRow, ok bool)

// Config configures a Reader.
type Config struct {
	// FS is the host's root (source.Host()) or a fixture.
	FS fs.FS
	// Units is the read path of the services; nil means no systemd, so every
	// unit fact is unknown.
	Units UnitSource
	// UID is the core's own uid, so that a listener of the core is named
	// "oarfish" and not "other".
	UID int
	// Table is the software table; Product in production.
	Table []Software
	// Now is the clock of the cache.
	Now func() time.Time
}

// Reader reads the inventory on demand and keeps each kind's answer for
// FileTTL. One read per kind runs at a time; every asker that comes while it
// runs gets the same answer.
type Reader struct {
	cfg Config

	mu     sync.Mutex
	kinds  map[Kind]*cached
	reads  int // reads started, for the tests
	closed bool
}

type cached struct {
	at     time.Time
	result KindResult
	done   chan struct{} // closed when the running read ended; nil when none runs
}

// New returns a Reader. It reads nothing until it is asked.
func New(cfg Config) *Reader {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Reader{cfg: cfg, kinds: map[Kind]*cached{}}
}

// Inventory returns every kind. A kind that ctx ends before is unknown.
func (r *Reader) Inventory(ctx context.Context) Inventory {
	// The kinds are read side by side: the three that need the service list
	// then wait for one read of it, not one each.
	inv := Inventory{SchemaVersion: SchemaVersion, Kinds: make([]KindResult, len(Kinds))}
	var wg sync.WaitGroup
	for i, k := range Kinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			inv.Kinds[i] = r.Kind(ctx, k)
		}()
	}
	wg.Wait()
	return inv
}

// Forget drops what was read, after a change of the host: the next asker reads
// again. A read that runs still answers those who wait for it.
func (r *Reader) Forget() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kinds = map[Kind]*cached{}
}

// Kind returns one kind's answer, from the cache when it is younger than
// FileTTL, else from a read that it starts or joins.
func (r *Reader) Kind(ctx context.Context, k Kind) KindResult {
	r.mu.Lock()
	c := r.kinds[k]
	if c == nil {
		c = &cached{}
		r.kinds[k] = c
	}
	if c.done == nil && !c.at.IsZero() && r.cfg.Now().Sub(c.at) < FileTTL {
		res := c.result
		r.mu.Unlock()
		return res
	}
	if c.done == nil {
		c.done = make(chan struct{})
		r.reads++
		done := c.done
		r.mu.Unlock()
		// The read runs on its own context, so that one asker who leaves does
		// not make the answer unknown for the others; its sources are bounded.
		res := r.read(k)
		r.mu.Lock()
		c.result, c.at, c.done = res, r.cfg.Now(), nil
		r.mu.Unlock()
		close(done)
		return res
	}
	done := c.done
	r.mu.Unlock()
	select {
	case <-done:
		r.mu.Lock()
		res := c.result
		r.mu.Unlock()
		return res
	case <-ctx.Done():
		return KindResult{Kind: k, Status: StatusUnknown, Facts: []Fact{}}
	}
}

// unitDeadline bounds a read of the service list; it is the read path's own
// wait for the start modes plus a margin.
const unitDeadline = 6 * time.Second

func (r *Reader) read(k Kind) KindResult {
	res := KindResult{Kind: k, Status: StatusOK}
	var facts []Fact
	ok := true
	switch k {
	case KindUnit:
		facts, ok = r.unitFacts()
	case KindPackage:
		facts, ok = r.packageFacts()
	case KindInterface:
		facts, ok = interfaceFacts(r.cfg.FS)
	case KindKernelFeature:
		facts, ok = kernelFeatureFacts(r.cfg.FS)
	case KindNetworkBackend:
		facts, ok = r.networkBackendFacts()
	case KindResolver:
		facts, ok = resolverFacts(r.cfg.FS)
	case KindListener:
		facts, ok = listenerFacts(r.cfg.FS, r.cfg.UID)
	case KindRoute:
		facts, ok = routeFacts(r.cfg.FS)
	case KindFirewallBackend:
		facts, ok = r.tableUnitFacts(firewallBackends)
	case KindContainerEngine:
		facts, ok = r.containerEngineFacts()
	case KindManager:
		facts, ok = r.tableUnitFacts(managers)
	default:
		ok = false
	}
	if !ok {
		return KindResult{Kind: k, Status: StatusUnknown, Facts: []Fact{}}
	}
	if len(facts) > MaxFacts {
		facts, res.Truncated = facts[:MaxFacts], true
	}
	if facts == nil {
		facts = []Fact{}
	}
	res.Facts = facts
	return res
}

// units reads the service list once for one kind's read, by name.
func (r *Reader) units() (map[string]UnitRow, bool) {
	if r.cfg.Units == nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), unitDeadline)
	defer cancel()
	rows, ok := r.cfg.Units(ctx)
	if !ok {
		return nil, false
	}
	m := make(map[string]UnitRow, len(rows))
	for _, row := range rows {
		m[row.Name] = row
	}
	return m, true
}
