package main

import (
	"context"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
)

const testUUID = "01234567-89ab-cdef-0123-456789abcdef"

// netRig is a system with one interface under NetworkManager or networkd.
type netRig struct {
	networkHost
	t          *testing.T
	backendIs  string
	dns        string
	calls      []string
	overridden bool
	cable      []netip.Prefix
}

func newNetRig(t *testing.T, backend string) *netRig {
	t.Helper()
	r := &netRig{t: t, backendIs: backend, dns: "192.168.0.1"}
	r.root = t.TempDir()
	r.addrs = func(string) []netip.Prefix { return r.cable }
	if err := os.MkdirAll(r.path("/sys/class/net/eth0/device"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(r.path("/sys/class/net/lo"), 0o755)
	r.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		line := strings.Join(args, " ")
		r.calls = append(r.calls, path+" "+line)
		say := func(s string) ([]byte, int, error) { return []byte(s + "\n"), 0, nil }
		switch {
		case path == systemctl:
			unit := map[string]string{backendNM: "NetworkManager.service", backendNetworkd: "systemd-networkd.service"}[r.backendIs]
			if args[len(args)-1] == unit {
				return nil, 0, nil
			}
			return nil, 3, nil
		case path == nmcliTool && strings.HasPrefix(line, "-g GENERAL.CON-UUID"):
			return say(testUUID)
		case path == nmcliTool && strings.HasPrefix(line, "-g ipv4.method"):
			return say("auto")
		case path == nmcliTool && strings.HasPrefix(line, "-g ipv6.method"):
			return say("disabled")
		case path == nmcliTool && strings.HasPrefix(line, "-g IP4.DNS"):
			return say(r.dns)
		case path == nmcliTool && strings.HasPrefix(line, "device modify"):
			if !r.overridden {
				r.dns = strings.ReplaceAll(args[slices.Index(args, "ipv4.dns")+1], ",", " | ")
			}
		case path == netplanTool && line == "get":
			return say("network: {}")
		case path == netplanTool:
			return say("null")
		case path == networkctlTool && slices.Contains(args, "status"):
			return say("● 2: eth0\n      Network File: /run/systemd/network/10-netplan-eth0.network")
		case path == resolvectlTool:
			now := "192.168.0.1"
			if data, err := os.ReadFile(r.path(networkdRun + "/10-netplan-eth0.network.d/" + trialDropIn)); err == nil && strings.Contains(string(data), "DNS=9.9.9.9") {
				now = "9.9.9.9"
			}
			return say("Link 2 (eth0): " + now)
		}
		return nil, 0, nil
	}
	return r
}

var trialQ = networkRequest{Interface: "eth0", Servers: []string{"9.9.9.9"}}

// ORB-NET-006: a change under NetworkManager is not saved before it is
// confirmed.
func TestDNSWithNetworkManager(t *testing.T) {
	r := newNetRig(t, backendNM)
	if s := r.state(context.Background()); s.Backend != backendNM || len(s.Links) != 1 || s.Links[0].Name != "eth0" || s.Links[0].Own {
		t.Fatalf("state %+v", s)
	}
	if got := r.change(opNetworkDNSSet, trialQ); got != refusalNone {
		t.Fatalf("set: %s", got)
	}
	if slices.ContainsFunc(r.calls, func(c string) bool { return strings.Contains(c, "connection modify") }) {
		t.Error("the change was saved before it was confirmed")
	}
	if !slices.Contains(r.calls, nmcliTool+" device modify eth0 ipv4.dns 9.9.9.9 ipv4.ignore-auto-dns yes") {
		t.Errorf("calls %q", r.calls)
	}
	if got := r.change(opNetworkConfirm, trialQ); got != refusalNone {
		t.Fatalf("confirm: %s", got)
	}
	if !slices.Contains(r.calls, nmcliTool+" connection modify "+testUUID+" ipv4.dns 9.9.9.9 ipv4.ignore-auto-dns yes") {
		t.Errorf("calls %q", r.calls)
	}
	if got := r.change(opNetworkDNSSet, networkRequest{Interface: "eth0", Servers: []string{"2001:db8::1"}}); got != refusalNetworkAddress {
		t.Errorf("an address of a protocol that is off: %s", got)
	}
}

func TestDNSThatDoesNotTakeIsTakenBack(t *testing.T) {
	r := newNetRig(t, backendNM)
	r.overridden = true
	if got := r.change(opNetworkDNSSet, trialQ); got != refusalNetworkOverridden {
		t.Fatalf("set: %s", got)
	}
	if !slices.Contains(r.calls, nmcliTool+" device reapply eth0") {
		t.Errorf("calls %q", r.calls)
	}
}

// ADR 0028 W3: with networkd the trial lives below /run only.
func TestDNSWithNetworkd(t *testing.T) {
	r := newNetRig(t, backendNetworkd)
	trial := r.path(networkdRun + "/10-netplan-eth0.network.d/" + trialDropIn)
	kept := r.path(networkdEtc + "/10-netplan-eth0.network.d/" + keptDropIn)
	there := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if got := r.change(opNetworkDNSSet, trialQ); got != refusalNone || !there(trial) || there(kept) {
		t.Fatalf("set: %s", got)
	}
	if fi, _ := os.Stat(trial); fi.Mode().Perm() != 0o644 {
		t.Errorf("networkd cannot read %v", fi.Mode())
	}
	if got := r.change(opNetworkRevert, trialQ); got != refusalNone || there(trial) || there(kept) {
		t.Fatalf("revert: %s", got)
	}
	r.change(opNetworkDNSSet, trialQ)
	if got := r.change(opNetworkConfirm, trialQ); got != refusalNone || there(trial) || !there(kept) {
		t.Fatalf("confirm: %s", got)
	}
	if s := r.state(context.Background()); !s.Links[0].Own {
		t.Errorf("state %+v", s)
	}
	// Automatic again: the file of Oarfish goes, nothing else is touched.
	auto := networkRequest{Interface: "eth0"}
	r.change(opNetworkDNSSet, auto)
	if got := r.change(opNetworkConfirm, auto); got != refusalNone || there(kept) {
		t.Errorf("automatic: %s", got)
	}
}

func TestNetworkRequestForms(t *testing.T) {
	for _, c := range []struct {
		op   string
		q    networkRequest
		good bool
	}{
		{opNetworkState, networkRequest{}, true},
		{opNetworkState, trialQ, false},
		{opNetworkDNSSet, trialQ, true},
		{opNetworkDNSSet, networkRequest{Interface: "wlan0"}, true},
		{opNetworkDNSSet, networkRequest{Interface: "-x", Servers: []string{"9.9.9.9"}}, false},
		{opNetworkDNSSet, networkRequest{Interface: "eth0", Servers: []string{"127.0.0.1"}}, false},
		{opNetworkDNSSet, networkRequest{Interface: "eth0", Servers: []string{"example.org"}}, false},
		{opNetworkDNSSet, networkRequest{Interface: "eth0", Servers: []string{"9.9.9.9", "9.9.9.9"}}, false},
		{opNetworkDNSSet, networkRequest{Interface: "eth0", Servers: []string{"1.1.1.1", "8.8.8.8", "9.9.9.9", "1.0.0.1"}}, false},
	} {
		if c.q.valid(c.op) != c.good {
			t.Errorf("%s %+v", c.op, c.q)
		}
	}
}
