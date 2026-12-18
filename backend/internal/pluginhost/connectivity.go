package pluginhost

import (
	"net/netip"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// The decoders of the provider contract network.connectivity version 1
// (contract section 11.1; built in G9.1). The core has no consumer of the
// answers yet; they are checked all the same, because a provider is input.

// ConnectivityState is the answer of request state.
type ConnectivityState struct {
	State       string   `json:"state"`
	ObjectState string   `json:"object_state"`
	Addresses   []string `json:"addresses"`
	Interface   string   `json:"interface"`
	Network     string   `json:"network"`
}

// ConnectivityClaims is the answer of request claims.
type ConnectivityClaims struct {
	Interface    string   `json:"interface"`
	Prefixes     []string `json:"prefixes"`
	DefaultRoute string   `json:"default_route"`
	DNS          string   `json:"dns"`
	Firewall     string   `json:"firewall"`
}

const (
	maxConnectivityAddresses = 4
	maxConnectivityPrefixes  = 16
	maxNetworkRunes          = 128
)

var (
	connectivityStates = []string{"not_installed", "stopped", "needs_login", "connecting", "connected", "error"}
	objectStates       = []string{"absent", "foreign", "in_use", "managed", "drifted"}
	claimWords         = []string{"no", "would", "active"}
	reInterface        = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,14}$`)
)

// stringsOf is a list of at most most strings that each pass ok.
func stringsOf(v *strictjson.Value, most int, ok func(string) bool) ([]string, bool) {
	if v.Kind != strictjson.Array || len(v.Items) > most {
		return nil, false
	}
	out := make([]string, 0, len(v.Items))
	for _, item := range v.Items {
		s, err := item.Text("")
		if err != nil || !ok(s) {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func isAddress(s string) bool {
	ip, err := netip.ParseAddr(s)
	return err == nil && ip.Zone() == "" && ip.String() == s
}

func isPrefix(s string) bool {
	p, err := netip.ParsePrefix(s)
	return err == nil && p.String() == s
}

func isInterface(s string) bool { return s == "" || reInterface.MatchString(s) }

func checkConnectivityState(v *strictjson.Value) (any, bool) {
	names := []string{"state", "object_state", "addresses", "interface", "network"}
	f, err := v.Fields("", names, names)
	if err != nil {
		return nil, false
	}
	st, e1 := f["state"].Text("")
	object, e2 := f["object_state"].Text("")
	ifc, e3 := f["interface"].Text("")
	network, e4 := f["network"].Text("")
	addresses, ok := stringsOf(f["addresses"], maxConnectivityAddresses, isAddress)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || !ok ||
		!slices.Contains(connectivityStates, st) || !slices.Contains(objectStates, object) ||
		!isInterface(ifc) || utf8.RuneCountInString(network) > maxNetworkRunes || !plainLine(network) {
		return nil, false
	}
	return ConnectivityState{State: st, ObjectState: object, Addresses: addresses, Interface: ifc, Network: network}, true
}

func checkConnectivityClaims(v *strictjson.Value) (any, bool) {
	names := []string{"interface", "prefixes", "default_route", "dns", "firewall"}
	f, err := v.Fields("", names, names)
	if err != nil {
		return nil, false
	}
	ifc, e1 := f["interface"].Text("")
	route, e2 := f["default_route"].Text("")
	dns, e3 := f["dns"].Text("")
	firewall, e4 := f["firewall"].Text("")
	prefixes, ok := stringsOf(f["prefixes"], maxConnectivityPrefixes, isPrefix)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || !ok || !isInterface(ifc) ||
		!slices.Contains(claimWords, route) || !slices.Contains(claimWords, dns) || !slices.Contains(claimWords, firewall) {
		return nil, false
	}
	return ConnectivityClaims{Interface: ifc, Prefixes: prefixes, DefaultRoute: route, DNS: dns, Firewall: firewall}, true
}

func plainLine(s string) bool {
	for _, r := range s {
		if r < 0x20 || r >= 0x7f && r <= 0x9f {
			return false
		}
	}
	return true
}
