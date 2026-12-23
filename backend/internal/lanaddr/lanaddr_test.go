package lanaddr

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"
)

// Documentation ranges and fake names only (no real address, host or MAC).

// fibTrie is the part of /proc/net/fib_trie the parser needs.
func fibTrie(addrs ...string) string {
	var b strings.Builder
	b.WriteString("Local:\n  +-- 0.0.0.0/0 3 0 5\n")
	for _, a := range addrs {
		fmt.Fprintf(&b, "        |-- %s\n           /32 host LOCAL\n", a)
	}
	return b.String()
}

// route is /proc/net/route with connected networks (destination and mask in the
// kernel's little-endian hex form).
func route(rows ...[3]string) string { // iface, destination, mask
	var b strings.Builder
	b.WriteString("Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "%s\t%s\t00000000\t0001\t0\t0\t0\t%s\t0\t0\t0\n", r[0], r[1], r[2])
	}
	return b.String()
}

const (
	net10     = "0000000A" // 10.0.0.0
	mask8     = "000000FF"
	net192    = "0000A8C0" // 192.168.0.0
	mask24    = "00FFFFFF"
	netPublic = "007133CB" // 203.0.113.0
)

// iface adds /sys/class/net/<name> files to fs.
func iface(m fstest.MapFS, name string, physical, bridge bool) {
	m["sys/class/net/"+name+"/type"] = &fstest.MapFile{Data: []byte("1\n")}
	if physical {
		m["sys/class/net/"+name+"/device/vendor"] = &fstest.MapFile{Data: []byte("0x0000\n")}
	}
	if bridge {
		m["sys/class/net/"+name+"/bridge/stp_state"] = &fstest.MapFile{Data: []byte("0\n")}
	}
}

func inet6(addr, ifname string, scope, flags int) string {
	a := netip.MustParseAddr(addr).As16()
	return fmt.Sprintf("%x 02 40 %02x %02x %s\n", a, scope, flags, ifname)
}

func readFS(m fstest.MapFS) Snapshot { return Reader{FS: m}.Read() }

func has(list []netip.Addr, s string) bool {
	a := netip.MustParseAddr(s)
	for _, x := range list {
		if x == a {
			return true
		}
	}
	return false
}

func base() fstest.MapFS {
	m := fstest.MapFS{}
	m["proc/sys/kernel/hostname"] = &fstest.MapFile{Data: []byte("Oarfish-Test\n")}
	return m
}

// Rule 1: a physical interface that is not a bridge.
func TestRule1PhysicalInterface(t *testing.T) {
	for _, tc := range []struct {
		name             string
		physical, bridge bool
		want             bool
	}{
		{"physical", true, false, true},
		{"no device (tunnel, veth)", false, false, false},
		{"bridge with a device", true, true, false},
		{"bridge", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := base()
			iface(m, "eth0", tc.physical, tc.bridge)
			m["proc/net/fib_trie"] = &fstest.MapFile{Data: []byte(fibTrie("10.0.0.5"))}
			m["proc/net/route"] = &fstest.MapFile{Data: []byte(route([3]string{"eth0", net10, mask8}))}
			if got := has(readFS(m).LAN, "10.0.0.5"); got != tc.want {
				t.Fatalf("LAN has 10.0.0.5 = %v, want %v", got, tc.want)
			}
		})
	}
}

// Rule 2: private ranges only.
func TestRule2PrivateRange(t *testing.T) {
	cases := []struct {
		addr, dest, mask string
		want             bool
	}{
		{"10.0.0.5", net10, mask8, true},
		{"192.168.0.7", net192, mask24, true},
		{"203.0.113.9", netPublic, mask24, false},
	}
	for _, tc := range cases {
		m := base()
		iface(m, "eth0", true, false)
		m["proc/net/fib_trie"] = &fstest.MapFile{Data: []byte(fibTrie(tc.addr))}
		m["proc/net/route"] = &fstest.MapFile{Data: []byte(route([3]string{"eth0", tc.dest, tc.mask}))}
		if got := has(readFS(m).LAN, tc.addr); got != tc.want {
			t.Errorf("IPv4 %s: LAN = %v, want %v", tc.addr, got, tc.want)
		}
	}
	for _, tc := range []struct {
		addr string
		want bool
	}{
		{"fd00:db8::10", true},
		{"fc00:db8::10", true},
		{"2001:db8::10", false}, // global, public
		{"fe80::10", false},     // link-local (scope below)
	} {
		m := base()
		iface(m, "eth0", true, false)
		scope := 0
		if strings.HasPrefix(tc.addr, "fe80") {
			scope = 0x20
		}
		m["proc/net/if_inet6"] = &fstest.MapFile{Data: []byte(inet6(tc.addr, "eth0", scope, 0x80))}
		snap := readFS(m)
		if got := has(snap.LAN, tc.addr); got != tc.want {
			t.Errorf("IPv6 %s: LAN = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

// Rule 3: usable, not tentative and not failed.
func TestRule3Usable(t *testing.T) {
	for _, tc := range []struct {
		flags int
		want  bool
	}{{0x80, true}, {0x40, false}, {0x08, false}} {
		m := base()
		iface(m, "eth0", true, false)
		m["proc/net/if_inet6"] = &fstest.MapFile{Data: []byte(inet6("fd00:db8::10", "eth0", 0, tc.flags))}
		if got := has(readFS(m).LAN, "fd00:db8::10"); got != tc.want {
			t.Errorf("flags %#x: LAN = %v, want %v", tc.flags, got, tc.want)
		}
	}
}

// Rule 4: an IPv6 address with the hardware address inside is never one.
func TestRule4NoHardwareAddress(t *testing.T) {
	for _, tc := range []struct {
		addr string
		want bool
	}{
		{"fd00:db8::1234", true},
		{"fd00:db8::0211:22ff:fe33:4455", false}, // ff:fe marker of an EUI-64 interface identifier
	} {
		m := base()
		iface(m, "eth0", true, false)
		m["proc/net/if_inet6"] = &fstest.MapFile{Data: []byte(inet6(tc.addr, "eth0", 0, 0x80))}
		if got := has(readFS(m).LAN, tc.addr); got != tc.want {
			t.Errorf("%s: LAN = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

// Rule 5 (A8): an IPv4 address that the network of a non-physical interface
// also contains is not a LAN address (a tunnel's /32 inside the network of the
// Wi-Fi interface).
func TestRule5NoTunnelInTheNetwork(t *testing.T) {
	m := base()
	iface(m, "wlan0", true, false)
	iface(m, "tun0", false, false)
	m["proc/net/fib_trie"] = &fstest.MapFile{Data: []byte(fibTrie("10.0.0.5", "192.168.0.7"))}
	// 10.0.0.5 lies in the network of wlan0 (/8) and in a tunnel's route; 192.168.0.7 only in wlan0's.
	m["proc/net/route"] = &fstest.MapFile{Data: []byte(route(
		[3]string{"wlan0", net10, mask8},
		[3]string{"tun0", "0500000A", "FFFFFFFF"}, // 10.0.0.5/32
		[3]string{"wlan0", net192, mask24},
	))}
	snap := readFS(m)
	if has(snap.LAN, "10.0.0.5") {
		t.Error("10.0.0.5 is in the networks of two interfaces and must not be a LAN address")
	}
	if !has(snap.LAN, "192.168.0.7") {
		t.Error("192.168.0.7 is in one interface's network only and must be a LAN address")
	}
	if !has(snap.Own, "10.0.0.5") {
		t.Error("an address that is not a LAN address is still an own address")
	}
}

// A8: cable and Wi-Fi in the same network. Both addresses are LAN addresses
// because every interface that holds the network is physical.
func TestRule5CableAndWifiInOneNetwork(t *testing.T) {
	m := base()
	iface(m, "eth0", true, false)
	iface(m, "wlan0", true, false)
	m["proc/net/fib_trie"] = &fstest.MapFile{Data: []byte(fibTrie("192.168.0.7", "192.168.0.8"))}
	m["proc/net/route"] = &fstest.MapFile{Data: []byte(route(
		[3]string{"eth0", net192, mask24},
		[3]string{"wlan0", net192, mask24},
	))}
	snap := readFS(m)
	if !has(snap.LAN, "192.168.0.7") || !has(snap.LAN, "192.168.0.8") {
		t.Errorf("LAN = %v, want both addresses of the two physical interfaces", snap.LAN)
	}
}

// A8: a bridge in the same network as a physical interface stays out.
func TestRule5BridgeAndCableInOneNetwork(t *testing.T) {
	m := base()
	iface(m, "eth0", true, false)
	iface(m, "br0", true, true)
	m["proc/net/fib_trie"] = &fstest.MapFile{Data: []byte(fibTrie("192.168.0.7"))}
	m["proc/net/route"] = &fstest.MapFile{Data: []byte(route(
		[3]string{"eth0", net192, mask24},
		[3]string{"br0", net192, mask24},
	))}
	if snap := readFS(m); has(snap.LAN, "192.168.0.7") {
		t.Errorf("LAN = %v, a bridge in the network must keep the address out", snap.LAN)
	}
}

func TestNoRouteNoInterface(t *testing.T) {
	m := base()
	iface(m, "eth0", true, false)
	m["proc/net/fib_trie"] = &fstest.MapFile{Data: []byte(fibTrie("10.0.0.5"))}
	// no /proc/net/route at all
	if snap := readFS(m); len(snap.LAN) != 0 {
		t.Fatalf("LAN = %v without a route file", snap.LAN)
	}
	m["proc/net/route"] = &fstest.MapFile{Data: []byte(route([3]string{"eth0", netPublic, mask24}))}
	if snap := readFS(m); len(snap.LAN) != 0 {
		t.Fatalf("LAN = %v for an address no connected network contains", snap.LAN)
	}
}

func TestNeverLoopbackLinkLocalOrUnspecified(t *testing.T) {
	m := base()
	iface(m, "eth0", true, false)
	m["proc/net/fib_trie"] = &fstest.MapFile{Data: []byte(fibTrie("127.0.0.1", "169.254.3.4", "0.0.0.0"))}
	m["proc/net/route"] = &fstest.MapFile{Data: []byte(route([3]string{"eth0", "00000000", "00000000"}))}
	m["proc/net/if_inet6"] = &fstest.MapFile{Data: []byte(inet6("::1", "eth0", 0x10, 0x80) + inet6("fe80::1", "eth0", 0x20, 0x80))}
	if snap := readFS(m); len(snap.LAN) != 0 {
		t.Fatalf("LAN = %v", snap.LAN)
	}
}

func TestSortedAndDeduplicated(t *testing.T) {
	m := base()
	iface(m, "eth0", true, false)
	m["proc/net/fib_trie"] = &fstest.MapFile{Data: []byte(fibTrie("192.168.0.9", "10.0.0.5", "192.168.0.9"))}
	m["proc/net/route"] = &fstest.MapFile{Data: []byte(route([3]string{"eth0", net10, mask8}, [3]string{"eth0", net192, mask24}))}
	m["proc/net/if_inet6"] = &fstest.MapFile{Data: []byte(inet6("fd00:db8::5", "eth0", 0, 0x80))}
	got := fmt.Sprint(readFS(m).LAN)
	if got != "[10.0.0.5 192.168.0.9 fd00:db8::5]" {
		t.Fatalf("LAN = %s", got)
	}
}

func TestHostLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Oarfish-Test\n":        "oarfish-test",
		"box.example\n":         "box",
		"-bad\n":                "",
		"bad-\n":                "",
		"bad_name\n":            "",
		"":                      "",
		"\n":                    "",
		strings.Repeat("a", 64): "",
		"ünï":                   "",
	} {
		m := fstest.MapFS{"proc/sys/kernel/hostname": &fstest.MapFile{Data: []byte(in)}}
		if got := readFS(m).Hostname; got != want {
			t.Errorf("hostname %q -> %q, want %q", in, got, want)
		}
	}
	if got := readFS(fstest.MapFS{}).Hostname; got != "" {
		t.Errorf("no file -> %q", got)
	}
}

func TestIsPrivateSource(t *testing.T) {
	for s, want := range map[string]bool{
		"10.1.2.3": true, "172.16.0.1": true, "172.31.255.254": true, "192.168.1.1": true, "fd00::1": true,
		"172.32.0.1": false, "172.15.0.1": false, "8.8.8.8": false, "203.0.113.1": false, "127.0.0.1": false,
		"::1": false, "fe80::1": false, "2001:db8::1": false, "169.254.1.1": false, "0.0.0.0": false,
		"::ffff:10.0.0.1": true, // an IPv4 source seen through a dual-stack socket
		"::ffff:8.8.8.8":  false,
	} {
		if got := IsPrivate(netip.MustParseAddr(s)); got != want {
			t.Errorf("IsPrivate(%s) = %v, want %v", s, got, want)
		}
	}
}

// The reader must never panic and never name an address outside the ranges, whatever the files say.
func FuzzRead(f *testing.F) {
	f.Add([]byte(fibTrie("10.0.0.5")), []byte(route([3]string{"eth0", net10, mask8})), []byte(inet6("fd00:db8::10", "eth0", 0, 0x80)), []byte("host\n"))
	f.Add([]byte("garbage"), []byte("\x00\x01"), []byte(strings.Repeat("0", 200)), []byte("a.b.c"))
	f.Fuzz(func(t *testing.T, trie, routes, inet []byte, host []byte) {
		m := fstest.MapFS{
			"proc/net/fib_trie":        {Data: trie},
			"proc/net/route":           {Data: routes},
			"proc/net/if_inet6":        {Data: inet},
			"proc/sys/kernel/hostname": {Data: host},
		}
		iface(m, "eth0", true, false)
		snap := Reader{FS: m}.Read()
		for _, a := range snap.LAN {
			if !isPrivate(a) {
				t.Fatalf("LAN address %s is not in the private ranges", a)
			}
		}
		if h := snap.Hostname; h != "" && Label(h) != h {
			t.Fatalf("host label %q is not a valid label", h)
		}
	})
}

// ADR 0012 A6 T-1: a tailnet address is in a tailnet range, held by the device
// now (IPv6 on an interface that is not physical), and not a LAN address. The
// candidates come from the daemon and are input.
func TestTailnet(t *testing.T) {
	m := base()
	iface(m, "eth0", true, false)
	iface(m, "tun0", false, false)
	m["proc/net/fib_trie"] = &fstest.MapFile{Data: []byte(fibTrie("10.0.0.5", "100.64.0.7", "100.64.0.9"))}
	m["proc/net/route"] = &fstest.MapFile{Data: []byte(route([3]string{"eth0", net10, mask8}))}
	m["proc/net/if_inet6"] = &fstest.MapFile{Data: []byte(
		inet6("fd7a:115c:a1e0::7", "tun0", 0, 0) +
			inet6("fd7a:115c:a1e0::8", "eth0", 0, 0) +
			inet6("fd7a:115c:a1e0::9", "tun0", 0, 0x40))} // tentative
	cands := []netip.Addr{
		netip.MustParseAddr("100.64.0.7"),        // kept
		netip.MustParseAddr("100.64.0.8"),        // not held by the device
		netip.MustParseAddr("10.0.0.5"),          // a LAN address, outside the ranges
		netip.MustParseAddr("100.128.0.1"),       // outside 100.64.0.0/10
		netip.MustParseAddr("fd7a:115c:a1e0::7"), // kept
		netip.MustParseAddr("fd7a:115c:a1e0::8"), // on a physical interface
		netip.MustParseAddr("fd7a:115c:a1e0::9"), // tentative
		netip.MustParseAddr("fd7a:115c:a1e1::7"), // outside the /48
		netip.MustParseAddr("::ffff:100.64.0.7"), // mapped: the same address once
	}
	got := Reader{FS: m}.Tailnet(cands)
	want := []string{"100.64.0.7", "fd7a:115c:a1e0::7"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, w := range want {
		if !has(got, w) {
			t.Errorf("missing %s in %v", w, got)
		}
	}
	if got := (Reader{FS: fstest.MapFS{}}).Tailnet(cands); len(got) != 0 {
		t.Errorf("without files: %v", got)
	}
}

func TestIsTailnet(t *testing.T) {
	for s, want := range map[string]bool{
		"100.64.0.0": true, "100.127.255.255": true, "100.63.255.255": false, "100.128.0.0": false,
		"fd7a:115c:a1e0::1": true, "fd7a:115c:a1e1::1": false, "192.168.1.1": false, "::ffff:100.64.0.1": true,
	} {
		if got := IsTailnet(netip.MustParseAddr(s)); got != want {
			t.Errorf("%s: %v", s, got)
		}
	}
}

// ADR 0012 A7 H-1: after a change by the person the name comes from the
// function, in place of the kernel's copy from the start of the service.
func TestNameInPlaceOfTheKernelName(t *testing.T) {
	m := fstest.MapFS{"proc/sys/kernel/hostname": &fstest.MapFile{Data: []byte("oarfish-test\n")}}
	taken, ok := "", false
	r := Reader{FS: m, Name: func() (string, bool) { return taken, ok }}
	if got := r.Read().Hostname; got != "oarfish-test" {
		t.Fatalf("before a change: %q", got)
	}
	taken, ok = "oarfish-test-a", true
	if got := r.Read().Hostname; got != "oarfish-test-a" {
		t.Fatalf("after a change: %q", got)
	}
	// The function's name passes the same rule as the kernel's.
	taken = "not a label"
	if got := r.Read().Hostname; got != "" {
		t.Fatalf("a name that is no label: %q", got)
	}
}
