package metrics

import (
	"net/netip"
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
		addTunnelAddresses(fsys, ifaces, func(string) (netip.Addr, bool) { return netip.MustParseAddr(c.answer), true })
		if len(ifaces[0].ipv4) != c.want {
			t.Errorf("%s: %v", c.answer, ifaces[0].ipv4)
		}
	}
}
