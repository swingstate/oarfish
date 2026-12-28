package main

import (
	"context"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
)

// wired gives the rig a cable with an address and a route, and a Wi-Fi
// interface that is up.
func (r *netRig) wired(t *testing.T) {
	t.Helper()
	write := func(p, s string) {
		if err := os.WriteFile(r.path(p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"/sys/class/net/wlan0/device", "/sys/class/net/wlan0/wireless", "/proc/net", nmConnections, netplanDir} {
		if err := os.MkdirAll(r.path(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("/sys/class/net/eth0/carrier", "1\n")
	write("/sys/class/net/wlan0/flags", "0x1003\n")
	write("/proc/net/route", "Iface\tDestination\tGateway\neth0\t00000000\t0100A8C0\t0003\n")
	r.cable = []netip.Prefix{netip.MustParsePrefix("192.168.0.20/24")}
}

var fixedQ = networkRequest{Interface: "eth0", Address: "192.168.0.50/24", Router: "192.168.0.1", Servers: []string{"9.9.9.9"}}

// ORB-NET-008 on both systems.
func TestFixedAddress(t *testing.T) {
	r := newNetRig(t, backendNM)
	if got := r.change(opNetworkIPv4Set, fixedQ); got != refusalNone {
		t.Fatalf("set: %s %q", got, r.calls)
	}
	if !slices.Contains(r.calls, nmcliTool+" device modify eth0 ipv4.method manual ipv4.addresses 192.168.0.50/24 ipv4.gateway 192.168.0.1 ipv4.dns 9.9.9.9 ipv4.ignore-auto-dns yes") {
		t.Errorf("calls %q", r.calls)
	}

	r = newNetRig(t, backendNetworkd)
	trial := r.path(networkdRun + "/10-netplan-eth0.network.d/" + trialDropIn)
	if got := r.change(opNetworkIPv4Set, fixedQ); got != refusalNone {
		t.Fatalf("set: %s", got)
	}
	data, _ := os.ReadFile(trial)
	for _, want := range []string{"Address=192.168.0.50/24", "Gateway=192.168.0.1", "DNS=9.9.9.9", "DHCP=no"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s in %s", want, data)
		}
	}
	q := fixedQ
	q.Kind = kindIPv4
	if got := r.change(opNetworkConfirm, q); got != refusalNone {
		t.Fatalf("confirm: %s", got)
	}
	s := r.state(context.Background())
	if !s.Links[0].Fixed || s.Links[0].Locked {
		t.Errorf("state %+v", s.Links[0])
	}
	if got := r.change(opNetworkDNSSet, networkRequest{Interface: "eth0"}); got != refusalNetworkDNSNeeded {
		t.Errorf("automatic servers with a fixed address: %s", got)
	}
}

func TestUsableAddress(t *testing.T) {
	if !usableAddress("192.168.0.50/24", "192.168.0.1") {
		t.Fatal("a plain address")
	}
	for _, c := range [][2]string{{"192.168.0.50/24", "192.168.1.1"}, {"192.168.0.0/24", "192.168.0.1"}, {"192.168.0.255/24", "192.168.0.1"},
		{"192.168.0.1/24", "192.168.0.1"}, {"8.8.8.8/24", "8.8.8.1"}, {"192.168.0.5/31", "192.168.0.4"}, {"fd00::2/64", "fd00::1"}} {
		if usableAddress(c[0], c[1]) {
			t.Errorf("accepted %v", c)
		}
	}
}

// ORB-NET-009: only with a cable, and Wi-Fi comes back without it.
func TestWifiOffWithCable(t *testing.T) {
	r := newNetRig(t, backendNetworkd)
	r.wired(t)
	r.cable = nil
	if got := r.change(opNetworkCable, networkRequest{On: true}); got != refusalNetworkNoCable {
		t.Fatalf("without a cable: %s", got)
	}
	r.cable = []netip.Prefix{netip.MustParsePrefix("192.168.0.20/24")}
	if got := r.change(opNetworkCable, networkRequest{On: true}); got != refusalNone || !slices.Contains(r.calls, networkctlTool+" down -- wlan0") {
		t.Fatalf("on: %s %q", got, r.calls)
	}
	os.WriteFile(r.path("/sys/class/net/wlan0/flags"), []byte("0x1002\n"), 0o644)
	os.WriteFile(r.path("/sys/class/net/eth0/carrier"), []byte("0\n"), 0o644)
	r.cableSync()
	if !slices.Contains(r.calls, networkctlTool+" up -- wlan0") {
		t.Errorf("calls %q", r.calls)
	}
}

// ORB-NET-007: the password is only in the file that root reads.
func TestSavedWifi(t *testing.T) {
	for _, backend := range []string{backendNM, backendNetworkd} {
		r := newNetRig(t, backend)
		r.wired(t)
		q := networkRequest{ID: "0a0b0c0d", Name: `Gäste; "1"`, Password: `secret\pass word`}
		if got := r.change(opNetworkWifiAdd, q); got != refusalNone {
			t.Fatalf("%s add: %s %q", backend, got, r.calls)
		}
		if slices.ContainsFunc(r.calls, func(c string) bool { return strings.Contains(c, "secret") }) {
			t.Errorf("%s: the password is an argument", backend)
		}
		fi, err := os.Stat(r.path(wifiFile(backend, q.ID)))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", backend, fi, err)
		}
		if s := r.savedWifi(backend); len(s) != 1 || s[0].Name != q.Name {
			t.Errorf("%s: %+v", backend, s)
		}
		if got := r.change(opNetworkWifiAdd, q); got != refusalWifiExists {
			t.Errorf("%s twice: %s", backend, got)
		}
		if got := r.change(opNetworkForget, networkRequest{ID: q.ID}); got != refusalNone || len(r.savedWifi(backend)) != 0 {
			t.Errorf("%s forget: %s", backend, got)
		}
	}
}

// Under networkd a change of a fixed address, also back to DHCP, has a way back.
func TestFixedAddressUnderNetworkdIsTakenBack(t *testing.T) {
	for _, next := range []networkRequest{{Interface: "eth0"}, {Interface: "eth0", Address: "192.168.0.60/24", Router: "192.168.0.1", Servers: []string{"9.9.9.9"}}} {
		r := newNetRig(t, backendNetworkd)
		q := fixedQ
		q.Kind = kindIPv4
		kept := r.path(networkdEtc + "/10-netplan-eth0.network.d/" + keptAddress)
		there := func(p string) bool { _, err := os.Stat(p); return err == nil }
		if r.change(opNetworkIPv4Set, fixedQ) != refusalNone || r.change(opNetworkConfirm, q) != refusalNone || !there(kept) {
			t.Fatal("no fixed address to start with")
		}
		if got := r.change(opNetworkIPv4Set, next); got != refusalNone || there(kept) || !there(kept+asideSuffix) {
			t.Fatalf("%+v: the old address still counts: %s", next, got)
		}
		back := next
		back.Kind = kindIPv4
		if got := r.change(opNetworkRevert, back); got != refusalNone || !there(kept) || there(kept+asideSuffix) {
			t.Fatalf("%+v: revert: %s", next, got)
		}
		r.change(opNetworkIPv4Set, next)
		if got := r.change(opNetworkConfirm, back); got != refusalNone || there(kept+asideSuffix) || there(kept) != (next.Address != "") {
			t.Fatalf("%+v: confirm: %s", next, got)
		}
	}
}

// Wi-Fi only hardware under NetworkManager: a way back that fails is retried.
func TestRevertIsTriedAgain(t *testing.T) {
	r := newNetRig(t, backendNM)
	inner, failures := r.run, 4 // reapply and connect fail twice
	r.run = func(ctx context.Context, path string, args []string) ([]byte, int, error) {
		if path == nmcliTool && args[0] == "device" && (args[1] == "reapply" || args[1] == "connect") && failures > 0 {
			failures--
			return nil, 1, nil
		}
		return inner(ctx, path, args)
	}
	if got := r.change(opNetworkRevert, networkRequest{Kind: kindDNS, Interface: "eth0"}); got != refusalNone || failures != 0 {
		t.Errorf("%s, %d left", got, failures)
	}
}
