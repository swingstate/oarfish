package host

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

// domainKinds says which kinds each domain of host.read:<domain> covers
// (H4 rule 7). The kinds unit, package and container_engine are filtered by
// the plugin's software refs as well.
var domainKinds = map[string][]Kind{
	DomainNetwork:    {KindInterface, KindKernelFeature, KindNetworkBackend, KindResolver, KindRoute, KindFirewallBackend},
	DomainContainers: {KindContainerEngine},
	DomainPackages:   {KindPackage, KindManager},
	DomainListeners:  {KindListener},
}

// ForPlugin is the part of inv a plugin may see: the kinds of the domains its
// granted capabilities host.read:<domain> cover, and of the kinds unit,
// package and container_engine only the facts of the software refs its
// manifest names. A capability that is not host.read:<domain> of a known
// domain gives nothing. No caller before G8.3.
func ForPlugin(inv Inventory, capabilities, refs []string, table []Software) Inventory {
	allowed := map[Kind]bool{}
	for _, c := range capabilities {
		d, ok := strings.CutPrefix(c, "host.read:")
		if !ok {
			continue
		}
		for _, k := range domainKinds[d] {
			allowed[k] = true
		}
	}
	// The units of the plugin's refs, so that a unit fact (whose ref is the
	// unit name) can be matched.
	units := map[string]bool{}
	for _, s := range table {
		if slices.Contains(refs, s.Ref) {
			for _, u := range s.Units {
				units[u] = true
			}
			allowed[KindUnit] = allowed[KindUnit] || hasDomainGrant(capabilities, s.Domain)
		}
	}
	out := Inventory{SchemaVersion: inv.SchemaVersion, Kinds: []KindResult{}}
	for _, kr := range inv.Kinds {
		if !allowed[kr.Kind] {
			continue
		}
		res := KindResult{Kind: kr.Kind, Status: kr.Status, Truncated: kr.Truncated, Facts: []Fact{}}
		for _, f := range kr.Facts {
			switch kr.Kind {
			case KindUnit:
				if !units[f.Ref] {
					continue
				}
			case KindPackage, KindContainerEngine:
				if !slices.Contains(refs, f.Ref) {
					continue
				}
			}
			res.Facts = append(res.Facts, f)
		}
		out.Kinds = append(out.Kinds, res)
	}
	return out
}

func hasDomainGrant(capabilities []string, domain string) bool {
	return slices.Contains(capabilities, "host.read:"+domain)
}

// The host states of ADR 0015 P10 H3, as the preflight id names them.
const (
	HostAbsent  = "absent"
	HostForeign = "foreign"
	HostInUse   = "in_use"
	HostManaged = "managed"
	HostDrifted = "drifted"
)

// PreflightID is the id of the facts a dialog showed (H4 rule 3): the SHA-256
// of "oarfish-preflight-1", the kind, the ref and the state, each followed by
// a line feed, as 64 lowercase hexadecimal digits. The worker computes the
// same id from its own reading; a different one is host_changed. The
// diagnostic object of host.probe in state absent gives
// 565906efbce335142b9e1665d7407261e279fe0d766069d101d930d55f5af5fa.
func PreflightID(kind, ref, state string) string {
	sum := sha256.Sum256([]byte("oarfish-preflight-1\n" + kind + "\n" + ref + "\n" + state + "\n"))
	return hex.EncodeToString(sum[:])
}
