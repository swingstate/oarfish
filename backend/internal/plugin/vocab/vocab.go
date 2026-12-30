// Package vocab holds the closed vocabulary that a plugin manifest is checked
// against (ADR 0015 P3, P4, P10): the capability ids, the sandbox profile ids,
// the effects, the kinds of host objects, the package table and the software
// table, and the platform ids that detection knows.
//
// Only what G8 needs is here. The ids of G9, G10 and G11 (tailscale.*,
// container.*, ai.context.read) and the reserved files.source are not in the
// product vocabulary (AGENT_RULES 6.3); a test builds its own vocabulary for
// the example manifests of ADR 0015. The package table and the software table
// exist and are empty: their entries come with the plugin that needs them
// (G9, G10), as code reviewed at the root side.
package vocab

import (
	"slices"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/platform/capabilities"
	"github.com/swingstate/oarfish/backend/internal/platform/operating_system"
	"github.com/swingstate/oarfish/backend/internal/platform/profiles"
)

// Param says what follows the colon of a parameterised capability id.
type Param int

const (
	ParamNone    Param = iota // a plain id
	ParamDomain               // host.read:<domain>
	ParamUnit                 // service.control:<unit>
	ParamPackage              // package.install:<ref>, package.remove:<ref>
)

// Capability is one entry of the capability vocabulary (ADR 0015 P4). For a
// parameterised capability ID is the part before the colon.
type Capability struct {
	ID    string
	Param Param
	// Read marks a capability that only reads (what a dashboard.card needs).
	Read bool
	// Privileged marks a capability the broker checks (ADR 0015 P4).
	Privileged bool
}

// Package is one entry of the compiled-in package table (ADR 0015 P4): a ref
// and the host objects the package is known to touch. Sources, keys and
// package names are the root side's and are not here.
type Package struct {
	Ref     string
	Touches []string
	Effects []string
}

// Software is one entry of the compiled-in software table (ADR 0015 P10 H2).
// The facts that identify it come with the host inventory (G8.2).
type Software struct {
	Ref string
}

// Sandbox profile ids (ADR 0015 P1).
const (
	SandboxNone   = "none"
	SandboxEgress = "egress"
)

// HostDomains are the domains of host.read:<domain> (ADR 0015 P10 H4 rule 7).
var HostDomains = []string{"network", "containers", "packages", "listeners"}

// Effects is the closed set of effects (ADR 0015 P3, the set of the first
// draft).
var Effects = []string{"network_interface", "outbound_connections", "inbound_connections", "routes", "firewall", "dns", "system_service", "root_equivalent"}

// Touches is the closed set of host-object kinds of host.touches (ADR 0015
// P3).
var Touches = []string{"package", "unit_state", "interface", "routes", "dns", "firewall", "listener", "container"}

// PackageNeeds is the closed set of system_packages[].need.
var PackageNeeds = []string{"required", "optional"}

// Publishers is the closed set of publishers; only first_party exists (ADR
// 0015 P3, P11).
var Publishers = []string{"first_party"}

// Arch is the closed set of architectures a plugin may name.
var Arch = []string{"arm64"}

// Forbidden are capability ids and prefixes never given to a plugin (ADR 0015
// P4: "Never for a plugin" and "Not granted in the MVP"). A manifest that asks
// for one is refused with its own code, so that the reason is visible.
var Forbidden = []string{"system.power", "admin.", "files.source", "os.", "network.routes.write"}

// Vocabulary is everything a manifest is checked against.
type Vocabulary struct {
	Capabilities []Capability
	Sandboxes    []string
	Effects      []string
	Touches      []string
	Packages     []Package
	Software     []Software
	Arch         []string
	OSAdapters   []string
	Boards       []string // profile ids; "*" is always allowed alone
	Detected     []string // capability ids of detection
}

// productCapabilities are the capabilities of ADR 0015 P4 that G8 needs.
var productCapabilities = []Capability{
	{ID: "system.read", Read: true},
	{ID: "service.read", Read: true},
	{ID: "network.read", Read: true},
	{ID: "host.read", Param: ParamDomain, Read: true},
	{ID: "service.control", Param: ParamUnit, Privileged: true},
	{ID: "package.install", Param: ParamPackage, Privileged: true},
	{ID: "package.remove", Param: ParamPackage, Privileged: true},
	// G9.1 (ADR 0016 T2): the status read of Tailscale, through the broker.
	{ID: "tailscale.read", Read: true},
	// G9.2: sign in and out, connect and disconnect. The core's dialogs start
	// each of them; no call of a plugin does.
	{ID: "tailscale.control", Privileged: true},
	// G10.2 (ADR 0019 C4): the list of an engine's containers, and start, stop
	// and restart. The core asks for both; no call of a plugin does.
	{ID: "container.read", Read: true},
	{ID: "container.control", Privileged: true},
	{ID: "container.deploy", Privileged: true},
	// ADR 0023 D, E: own containers, and sign-ins at registries.
	{ID: "container.create", Privileged: true},
	{ID: "registry.credentials", Privileged: true},
	// ADR 0022: an encrypted file of the settings of Oarfish. The core's
	// dialog asks for it; no call of a plugin does.
	{ID: "backup.create", Privileged: true},
	// ADR 0017 A4: Files is a plugin. What it reads and writes, and the network
	// shares. The core's page asks for all three; no call of a plugin does, and
	// the broker's table gives them to Files, and the shares to Backup.
	{ID: "files.read", Read: true, Privileged: true},
	{ID: "files.write", Privileged: true},
	{ID: "files.shares", Privileged: true},
	// ADR 0030 V7 (PUB1): the operations of publishing. The plugin that holds
	// it (id "publish") comes with PUB2; until its table entry and manifest
	// exist, the broker refuses every publish operation.
	{ID: "publish.manage", Privileged: true},
}

// productPackages is the package table: the one package of G9.2 (ADR 0016
// T1) with the host objects it is known to touch. Its source and key are
// compiled into the worker.
var productPackages = []Package{{
	Ref:     "tailscale",
	Touches: []string{"package", "unit_state", "interface", "routes", "dns", "firewall"},
	Effects: []string{"network_interface", "outbound_connections", "routes", "dns", "firewall", "system_service"},
}, {
	// Podman (G10.1, ADR 0019 C3): rootless, no daemon, no interface, route or
	// firewall rule of its own. It adds one user and the packages.
	Ref:     "podman",
	Touches: []string{"package"},
	Effects: []string{"outbound_connections"},
}}

// Product returns the vocabulary of this build: the tables above and the
// platform ids of detection (OS adapters, board and generic profiles,
// detected capabilities).
func Product() (*Vocabulary, error) {
	reg, err := profiles.Load()
	if err != nil {
		return nil, err
	}
	var boards []string
	for _, p := range reg.All() {
		if p.Kind == profiles.KindBoard || p.Kind == profiles.KindGeneric {
			boards = append(boards, p.ProfileID)
		}
	}
	return &Vocabulary{
		Capabilities: slices.Clone(productCapabilities),
		Sandboxes:    []string{SandboxNone, SandboxEgress},
		Effects:      slices.Clone(Effects),
		Touches:      slices.Clone(Touches),
		Packages:     slices.Clone(productPackages),
		Software:     []Software{{Ref: "tailscale"}, {Ref: "podman"}},
		Arch:         slices.Clone(Arch),
		OSAdapters:   operating_system.AdapterNames(),
		Boards:       boards,
		Detected:     slices.Clone(capabilities.All),
	}, nil
}

// LookupCapability splits id at its first colon and returns the vocabulary
// entry and the parameter. ok is false for an id that is not in v.
func (v *Vocabulary) LookupCapability(id string) (c Capability, param string, ok bool) {
	base, param, hasParam := strings.Cut(id, ":")
	for _, c := range v.Capabilities {
		if c.ID != base {
			continue
		}
		if (c.Param == ParamNone) == hasParam {
			return Capability{}, "", false
		}
		return c, param, true
	}
	return Capability{}, "", false
}

// IsForbidden reports whether id is never given to a plugin.
func IsForbidden(id string) bool {
	for _, f := range Forbidden {
		if id == f || (strings.HasSuffix(f, ".") && strings.HasPrefix(id, f)) {
			return true
		}
	}
	return false
}

// LookupPackage returns the package-table entry of ref.
func (v *Vocabulary) LookupPackage(ref string) (Package, bool) {
	for _, p := range v.Packages {
		if p.Ref == ref {
			return p, true
		}
	}
	return Package{}, false
}

// HasSoftware reports whether ref is in the software table.
func (v *Vocabulary) HasSoftware(ref string) bool {
	for _, s := range v.Software {
		if s.Ref == ref {
			return true
		}
	}
	return false
}
