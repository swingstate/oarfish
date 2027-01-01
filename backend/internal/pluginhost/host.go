// Package pluginhost is the core side of the plugin system (ADR 0015 P1, P4,
// P6, P7; step G8.3): it knows the plugins of this build from their embedded
// manifests, computes their states from the broker's registry, starts a
// plugin on demand through the broker (plugin.run), checks the peer of the
// one stream it gets (K1, A2 finding 1), speaks plugin protocol 1 on it with
// strict decoding, bounds and deadlines, answers the plugin's calls after its
// own capability check, coalesces and caches reads, and counts failures.
//
// It imports the contract, the strict reader, the vocabulary and the
// manifest decoder, never the SDK or a plugin's code
// (internal/plugin/architecture). A plugin never receives a grant, a token,
// a cookie, a session or a broker socket from here.
package pluginhost

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
)

// The states of ADR 0015 P6.
const (
	StateUnavailable   = "unavailable"
	StateAvailable     = "available"
	StateInstalled     = "installed"
	StateActive        = "active"
	StateNeedsApproval = "needs_approval"
	StateIncompatible  = "incompatible"
	StateFailed        = "failed"
)

// The reasons a state is given with (closed set; the page has a text each).
const (
	ReasonNone             = ""
	ReasonPlatform         = "platform"          // unavailable: arch, OS, board or a required capability does not fit
	ReasonManifest         = "manifest_invalid"  // incompatible: the manifest does not decode
	ReasonContract         = "contract"          // incompatible: contract, revision or protocol out of range
	ReasonBrokerOperations = "broker_operations" // incompatible: the broker lacks an operation it needs
	ReasonNotInBroker      = "not_in_broker"     // incompatible: the broker's table does not hold the id
	ReasonNewCapabilities  = "new_capabilities"  // needs_approval
	ReasonFailures         = "failures"          // failed: three failures within 10 minutes
)

// The system states of the page "Erweiterungen".
const (
	SystemOK          = "ok"
	SystemDisabled    = "disabled"    // the emergency switch /etc/oarfish/no-plugins
	SystemUnreachable = "unreachable" // the broker cannot be reached or is too old
	SystemUnknown     = "unknown"     // not read yet
)

// Timing of ADR 0015 P6 and contract C-7.
const (
	StartDeadline   = 3 * time.Second  // after plugin.run until hello
	RunDeadline     = 10 * time.Second // the broker's plugin.run
	ActionDeadline  = 10 * time.Second
	IdleExit        = 120 * time.Second // the SDK's; the core keeps no timer for it
	FailureWindow   = 10 * time.Minute
	FailureLimit    = 3
	MaxRunning      = 2
	RegistryMinAge  = 10 * time.Second // the page "Erweiterungen" reads the registry at most this often
	MaxLine         = 64 << 10         // a line other than a result
	MaxResultLine   = 260 << 10        // an answer of 256 KiB and its envelope
	MaxCalls        = 4                // contract C-7
	MaxPrivileged   = 1                // contract C-7
	MaxCallData     = 48 << 10         // the data of one answer to a call
	CardStaleAfter  = 3 * 60 * time.Second
	maxProviderData = 16 << 10
)

// Platform is what detection found, for the platform check of a manifest.
type Platform struct {
	Arch      string
	OSAdapter string
	Board     string   // profile id
	Detected  []string // available capability ids
	// Unknown are the capabilities that could not be checked: not the same as
	// not there.
	Unknown []string
}

// Why a plugin does not fit this device (ADR 0016 T6: the page says it).
const (
	DetailArch        = "arch"
	DetailOS          = "os"
	DetailBoard       = "board"
	DetailTunAbsent   = "tun_absent"
	DetailTunUnknown  = "tun_unknown"
	DetailRequirement = "requirement"
)

// Auditor is the audit log (the service is the only writer, ADR 0009 E7).
type Auditor interface{ Record(audit.Event) }

// Config is everything the host needs. Zero fields take production values
// where there is one.
type Config struct {
	Broker   brokerclient.PluginAPI
	MainPID  func(unit string) (int, error)
	Platform Platform
	Vocab    *vocab.Vocabulary
	Calls    map[string]Call
	Audit    Auditor
	Clock    clock.Clock
	// SocketDir is /run/oarfish/plugins (ADR 0015 P1), inside the core's own
	// runtime directory.
	SocketDir string
	// Builtins are the plugins of this build; tests give their own.
	Builtins []manifest.Builtin
	// LinkHosts are the hosts a plugin may link (link_external). Empty for
	// every plugin of G8 (D-C124: the root side's list comes with G9.0).
	LinkHosts map[string][]string
	// NewCID makes a correlation ID of 16 lowercase hexadecimal digits.
	NewCID func() string
	// peer and listen are replaced by the tests.
	peer   func(c conn) (uid, pid int, err error)
	listen func(path string) (listener, error)
	// offerDiagnostics offers the diagnostic plugins like any other; only the
	// tests set it (D-C151).
	offerDiagnostics bool
	// timing, shortened by the tests
	startDeadline  time.Duration
	viewDeadline   time.Duration
	actionDeadline time.Duration
}

// Plugin is one plugin of this build as the core sees it.
type Plugin struct {
	ID       string
	Manifest *manifest.Manifest // nil when it does not decode
	State    string
	Reason   string
	// Detail says for an unavailable plugin what does not fit.
	Detail string
	// Granted are the capabilities the person granted (the broker's registry),
	// within the manifest and the vocabulary.
	Granted []string
	// Missing are the manifest's capabilities that are not granted.
	Missing []string
}

// Overview is the state of the plugin system and of each plugin.
type Overview struct {
	System  string
	Plugins []Plugin
	// AnyAvailable: at least one plugin fits this device (specification 7.2:
	// the page "Erweiterungen" exists only then).
	AnyAvailable bool
}

// Host is the plugin host.
type Host struct {
	cfg Config

	mu        sync.Mutex
	system    string
	regAt     time.Time
	reg       map[string]brokerclient.PluginState
	ops       []string
	failures  map[string][]time.Time
	failed    map[string]bool
	procs     map[string]*proc
	starting  map[string]*startFlight
	cache     *cache
	defs      map[string]*def
	offers    map[string]map[string]offer
	pageViews map[string]map[string]bool
	order     []string
}

// def is one plugin of the build, decoded once.
type def struct {
	id     string
	m      *manifest.Manifest
	reason string // unavailable or incompatible reason of the manifest itself
	detail string // with the reason platform
}

// New makes the host. It starts nothing and reads nothing from the broker:
// Start does that, off the request path.
func New(cfg Config) *Host {
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	if cfg.Builtins == nil {
		cfg.Builtins = manifest.Builtins()
	}
	if cfg.SocketDir == "" {
		cfg.SocketDir = "/run/oarfish/plugins"
	}
	if cfg.NewCID == nil {
		cfg.NewCID = randomCID
	}
	if cfg.peer == nil {
		cfg.peer = peerCredentials
	}
	if cfg.listen == nil {
		cfg.listen = listenUnix
	}
	if cfg.startDeadline == 0 {
		cfg.startDeadline = StartDeadline
	}
	h := &Host{cfg: cfg, system: SystemUnknown, failures: map[string][]time.Time{}, failed: map[string]bool{},
		procs: map[string]*proc{}, starting: map[string]*startFlight{}, defs: map[string]*def{}}
	h.cache = newCache(cfg.Clock)
	for _, b := range cfg.Builtins {
		d := &def{id: b.ID}
		m, err := manifest.Decode(b.Manifest, b.Texts, cfg.Vocab, manifest.Product)
		switch {
		case err != nil && incompatible(err):
			d.reason = ReasonContract
		case err != nil:
			d.reason = ReasonManifest
		case m.ID != b.ID:
			d.reason = ReasonManifest
		default:
			d.m = m
			if d.detail = platformMisses(m, cfg.Platform); d.detail != "" {
				d.reason = ReasonPlatform
			}
		}
		h.defs[b.ID] = d
		h.order = append(h.order, b.ID)
	}
	slices.Sort(h.order)
	return h
}

func incompatible(err error) bool {
	var r *manifest.Refusal
	return errors.As(err, &r) && r.Code.Incompatible()
}

// platformMisses is the platform check of a manifest against detection: ""
// when it fits, else the first thing that does not.
func platformMisses(m *manifest.Manifest, p Platform) string {
	if !slices.Contains(m.Platforms.Arch, p.Arch) {
		return DetailArch
	}
	if !slices.Contains(m.Platforms.OSAdapters, p.OSAdapter) {
		return DetailOS
	}
	if !slices.Contains(m.Platforms.Boards, "*") && !slices.Contains(m.Platforms.Boards, p.Board) {
		return DetailBoard
	}
	for _, r := range m.Platforms.Requires {
		switch {
		case slices.Contains(p.Detected, r):
		case r != "tun":
			return DetailRequirement
		case slices.Contains(p.Unknown, r):
			return DetailTunUnknown
		default:
			return DetailTunAbsent
		}
	}
	return ""
}

// Start is called once at the core's start, in its own goroutine: it sends
// plugin.stop_all (P6: no plugin of a former core runs on) and reads the
// status and the registry once. It starts no plugin and nothing waits for it.
func (h *Host) Start(ctx context.Context) {
	if h.cfg.Broker == nil || !h.cfg.Broker.Available() {
		h.setSystem(SystemUnreachable)
		return
	}
	h.cfg.Broker.PluginDo(ctx, brokerclient.PluginStopAll, "", nil, "", h.cfg.NewCID())
	h.refresh(ctx, true)
}

func (h *Host) setSystem(s string) {
	h.mu.Lock()
	h.system = s
	h.mu.Unlock()
}

// neededOps are the broker operations the core needs for any plugin.
var neededOps = []string{"plugin.list", "plugin.install", "plugin.grant", "plugin.activate", "plugin.deactivate",
	"plugin.remove", "plugin.purge", "plugin.run", "plugin.stop", "plugin.stop_all"}

// capabilityOps are the catalogue operations a capability needs at the
// broker (ADR 0014 S2): the plugin is incompatible while the running broker
// does not name them. The core reads and the service operations of ADR 0011
// B2 need none.
var capabilityOps = map[string][]string{
	"package.install:tailscale": {"tailscale.plan", "tailscale.install", "op.status"},
	"package.remove:tailscale":  {"tailscale.remove", "tailscale.purge", "op.status"},
	"backup.create":             {"backup.create"},
	"container.read":            {"containers.list"},
	"container.control":         {"containers.start", "containers.stop", "containers.restart"},
	"container.deploy":          {"containers.deploy", "containers.update", "containers.update_back", "containers.update_forget", "containers.remove", "containers.remove_data", "containers.settings", "containers.settings_set"},
	"container.create":          {"containers.own_folders", "containers.own_plan", "containers.own_settings", "containers.own_create"},
	"registry.credentials":      {"containers.registry_list", "containers.registry_set", "containers.registry_remove"},
	"files.read":                {"files.roots", "files.list", "files.view", "files.read"},
	"files.write":               {"files.mkdir", "files.copy", "files.move", "files.delete", "files.upload"},
	"files.shares":              {"shares.list", "shares.add", "shares.remove", "shares.mount", "shares.unmount"},
	"tailscale.control":         {"tailscale.login_start", "tailscale.up", "tailscale.down", "tailscale.logout", "tailscale.adopt"},
	"tailscale.read":            {"tailscale.status", "tailscale.use"},
}

// refresh reads the broker's status and registry. force ignores the
// minimum age.
func (h *Host) refresh(ctx context.Context, force bool) {
	h.mu.Lock()
	fresh := !h.regAt.IsZero() && h.cfg.Clock.Now().Sub(h.regAt) < RegistryMinAge
	h.mu.Unlock()
	if fresh && !force {
		return
	}
	if h.cfg.Broker == nil || !h.cfg.Broker.Available() {
		h.setSystem(SystemUnreachable)
		return
	}
	st, code := h.cfg.Broker.Status(ctx, h.cfg.NewCID())
	if code != brokerclient.CodeSuccess || !st.PluginSystem {
		h.setSystem(SystemUnreachable)
		return
	}
	for _, op := range neededOps {
		if !slices.Contains(st.Operations, op) {
			h.setSystem(SystemUnreachable)
			return
		}
	}
	if st.PluginsDisabled {
		h.mu.Lock()
		h.system, h.ops, h.regAt = SystemDisabled, st.Operations, h.cfg.Clock.Now()
		h.mu.Unlock()
		h.stopAllLocal()
		return
	}
	list, code := h.cfg.Broker.PluginList(ctx, h.cfg.NewCID())
	if code == brokerclient.CodePluginsDisabled {
		h.setSystem(SystemDisabled)
		h.stopAllLocal()
		return
	}
	if code != brokerclient.CodeSuccess {
		h.setSystem(SystemUnreachable)
		return
	}
	reg := map[string]brokerclient.PluginState{}
	for _, p := range list {
		reg[p.ID] = p
	}
	h.mu.Lock()
	h.system, h.reg, h.ops, h.regAt = SystemOK, reg, st.Operations, h.cfg.Clock.Now()
	h.mu.Unlock()
}

// Overview answers the states from memory. refresh reads the broker first
// (the page "Erweiterungen" asks with refresh; other pages do not, so that a
// page view does not start the broker).
func (h *Host) Overview(ctx context.Context, refresh bool) Overview {
	if refresh {
		h.refresh(ctx, false)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	o := Overview{System: h.system}
	for _, id := range h.order {
		if h.hiddenLocked(id) {
			continue
		}
		p := h.pluginLocked(id)
		if p.State != StateUnavailable {
			o.AnyAvailable = true
		}
		o.Plugins = append(o.Plugins, p)
	}
	return o
}

// hiddenLocked reports whether the product does not show the plugin: a
// diagnostic plugin is for the tests and is not offered (D-C151). One that an
// earlier version installed stays visible, so that it can be removed.
func (h *Host) hiddenLocked(id string) bool {
	return !h.cfg.offerDiagnostics && slices.Contains(contract.DiagnosticPlugins, id) && !h.reg[id].Installed
}

// Plugin answers one plugin's state from memory. A hidden plugin is not known.
func (h *Host) Plugin(id string) (Plugin, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.defs[id]; !ok || h.hiddenLocked(id) {
		return Plugin{}, false
	}
	return h.pluginLocked(id), true
}

func (h *Host) pluginLocked(id string) Plugin {
	d := h.defs[id]
	p := Plugin{ID: id, Manifest: d.m, Granted: []string{}, Missing: []string{}}
	switch d.reason {
	case ReasonPlatform:
		p.State, p.Reason, p.Detail = StateUnavailable, d.reason, d.detail
		return p
	case ReasonManifest, ReasonContract:
		p.State, p.Reason = StateIncompatible, d.reason
		return p
	}
	declared := []string{}
	for _, c := range d.m.Capabilities {
		declared = append(declared, c.ID)
	}
	if h.system == SystemOK {
		for _, c := range declared {
			// A package capability is named with its package: its operations
			// are those of this one capability.
			base, _, _ := cut(c)
			ops, named := capabilityOps[c]
			if !named {
				ops = capabilityOps[base]
			}
			for _, op := range ops {
				if !slices.Contains(h.ops, op) {
					p.State, p.Reason = StateIncompatible, ReasonBrokerOperations
					return p
				}
			}
		}
	}
	r, inReg := h.reg[id]
	if h.system == SystemOK && h.reg != nil && !inReg {
		p.State, p.Reason = StateIncompatible, ReasonNotInBroker
		return p
	}
	for _, g := range r.Granted {
		if slices.Contains(declared, g) && !vocab.IsForbidden(g) {
			p.Granted = append(p.Granted, g)
		}
	}
	for _, c := range declared {
		if !slices.Contains(p.Granted, c) {
			p.Missing = append(p.Missing, c)
		}
	}
	switch {
	case !r.Installed:
		p.State = StateAvailable
	case h.failed[id]:
		p.State, p.Reason = StateFailed, ReasonFailures
	case !r.Active:
		p.State = StateInstalled
	case len(p.Missing) > 0:
		p.State, p.Reason = StateNeedsApproval, ReasonNewCapabilities
	default:
		p.State = StateActive
	}
	return p
}

// RegistryRead reports whether the broker was read successfully at least once
// (the system is ok or knowingly disabled). While it is false, every question
// about a plugin retries the broker; the scheduler of the plugin monitor uses
// it to retry its sync after boot (ADR 0031 M1, corrected 2027-01-01).
func (h *Host) RegistryRead() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.system == SystemOK || h.system == SystemDisabled
}

// SwitchedOn reports whether the person has the plugin on and it fits this
// hardware and this broker. It is the question of a page of the core that a
// plugin switches (Files, Backup): a plugin that waits for the approval of a new
// capability counts as on, and the broker refuses what is not granted. The
// broker is asked only while the state is not known.
func (h *Host) SwitchedOn(ctx context.Context, id string) bool {
	h.mu.Lock()
	known := h.system == SystemOK
	h.mu.Unlock()
	if !known {
		h.refresh(ctx, false)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.defs[id]; !ok || h.system != SystemOK || !h.reg[id].Installed || !h.reg[id].Active {
		return false
	}
	s := h.pluginLocked(id).State
	return s != StateUnavailable && s != StateIncompatible
}

// runnable reports whether the core may start the plugin now (the system is
// ok and the plugin active or waiting for approval of new capabilities, which
// runs with the granted ones, open question 05), and its granted
// capabilities.
func (h *Host) runnable(id string) (Plugin, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.defs[id]; !ok || h.system != SystemOK {
		return Plugin{}, false
	}
	p := h.pluginLocked(id)
	return p, p.State == StateActive || p.State == StateNeedsApproval
}

func cut(c string) (base, param string, has bool) {
	for i := 0; i < len(c); i++ {
		if c[i] == ':' {
			return c[:i], c[i+1:], true
		}
	}
	return c, "", false
}

// fail counts one failure of a plugin (P6). Three within the window make it
// failed until Retry or a restart of the core. Every failure is audited as
// plugin_failed, which the audit log aggregates.
func (h *Host) fail(id string, result audit.Result) {
	now := h.cfg.Clock.Now()
	h.mu.Lock()
	keep := h.failures[id][:0]
	for _, t := range h.failures[id] {
		if now.Sub(t) < FailureWindow {
			keep = append(keep, t)
		}
	}
	keep = append(keep, now)
	h.failures[id] = keep
	if len(keep) >= FailureLimit {
		h.failed[id] = true
	}
	h.mu.Unlock()
	if h.cfg.Audit != nil {
		h.cfg.Audit.Record(audit.Event{User: audit.NoUser, Plugin: id, Action: audit.PluginFailed, Target: audit.PluginTarget(id), Result: result, CorrelationID: h.cfg.NewCID()})
	}
}

// Retry clears the failure count of a plugin ("Erneut versuchen").
func (h *Host) Retry(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.defs[id]; !ok {
		return false
	}
	delete(h.failures, id)
	delete(h.failed, id)
	return true
}

// Failures reports the failures counted in the window (for the page).
func (h *Host) Failures(id string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.failures[id])
}

// LinkHostsOf is the list of hosts the plugin may link: that of the broker's
// table, else the one of the configuration.
func (h *Host) LinkHostsOf(id string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r, ok := h.reg[id]; ok && len(r.LinkHosts) > 0 {
		return r.LinkHosts
	}
	return h.cfg.LinkHosts[id]
}

// answerRules are the rules of one answer of a plugin at a point.
func (h *Host) answerRules(m *manifest.Manifest, point string) contract.AnswerRules {
	return contract.AnswerRules{
		PluginID: m.ID,
		Point:    point,
		HasKey: func(k string) bool {
			_, de := m.Texts["de"][k]
			_, en := m.Texts["en"][k]
			return de && en
		},
		Sentences: func(k string) int {
			return max(contract.Sentences(m.Texts["de"][k]), contract.Sentences(m.Texts["en"][k]))
		},
		LinkHosts: h.LinkHostsOf(m.ID),
	}
}
