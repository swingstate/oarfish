package metrics

import (
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"
)

// A tunnel with a single address has no connected route. Its address is shown
// when the lookup names one the kernel lists as local, and only then.
func TestTunnelAddress(t *testing.T) {
	fsys := fstest.MapFS{pathFibTrie: {Data: []byte("Local:\n  +-- 100.64.0.0/10\n     |-- 100.64.0.7\n        /32 host LOCAL\n")}}
	for _, c := range []struct {
		answer string
		want   int
	}{{"100.64.0.7", 1}, {"100.64.0.8", 0}} {
		ifaces := []ifaceStatic{{name: "tun0", ipv4: []string{}, ipv4CIDR: []string{}}}
		assignAddresses(fsys, ifaces, func(string) (netip.Addr, bool) { return netip.MustParseAddr(c.answer), true })
		if len(ifaces[0].ipv4) != c.want {
			t.Errorf("%s: %v", c.answer, ifaces[0].ipv4)
		}
	}
}

// Cable and Wi-Fi in one network: both connected routes hold both addresses, so
// only the lookup can say which interface has which. Without it, and for an
// address it does not name, none is shown rather than one at the wrong place.
func TestAddressesInASharedNetwork(t *testing.T) {
	trie := "Local:\n  +-- 192.0.2.0/24\n     |-- 192.0.2.55\n        /32 host LOCAL\n     |-- 192.0.2.60\n        /32 host LOCAL\n     |-- 192.0.2.97\n        /32 host LOCAL\n"
	route := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\n" +
		"eth0\t000200C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\n" +
		"wlan0\t000200C0\t00000000\t0001\t0\t0\t600\t00FFFFFF\n"
	fsys := fstest.MapFS{pathFibTrie: {Data: []byte(trie)}, pathRoute: {Data: []byte(route)}}
	held := map[string]string{"eth0": "192.0.2.97", "wlan0": "192.0.2.55"}
	for name, c := range map[string]struct {
		lookup    func(string) (netip.Addr, bool)
		eth, wlan string
	}{
		"lookup":    {func(n string) (netip.Addr, bool) { return netip.MustParseAddr(held[n]), true }, "192.0.2.97/24", "192.0.2.55/24"},
		"no lookup": {nil, "", ""},
	} {
		ifaces := []ifaceStatic{{name: "eth0"}, {name: "wlan0"}}
		assignAddresses(fsys, ifaces, c.lookup)
		if got := strings.Join(ifaces[0].ipv4CIDR, " "); got != c.eth {
			t.Errorf("%s: eth0 %q, want %q", name, got, c.eth)
		}
		if got := strings.Join(ifaces[1].ipv4CIDR, " "); got != c.wlan {
			t.Errorf("%s: wlan0 %q, want %q", name, got, c.wlan)
		}
	}
}
