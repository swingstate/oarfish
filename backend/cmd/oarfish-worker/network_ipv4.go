package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// The IPv4 address of an interface (ADR 0028 W3, ORB-NET-008).

const (
	keptAddress = "80-oarfish-ipv4.conf" // sorts before the servers

	refusalNetworkForeign   = "network_config_foreign" // fixed by something else
	refusalNetworkDNSNeeded = "network_dns_needed"     // a fixed address names no servers
)

// usableAddress: a private IPv4 address with its prefix and a router in the
// same network. A public address would lock the person out: Oarfish listens on
// private addresses only.
func usableAddress(address, router string) bool {
	p, err := netip.ParsePrefix(address)
	r, rerr := netip.ParseAddr(router)
	if err != nil || rerr != nil || p.String() != address || r.String() != router {
		return false
	}
	a := p.Addr()
	if !a.Is4() || !r.Is4() || !a.IsPrivate() || p.Bits() < 8 || p.Bits() > 30 || !p.Contains(r) || a == r {
		return false
	}
	host := func(x netip.Addr) uint32 {
		b := x.As4()
		return binary.BigEndian.Uint32(b[:]) & (1<<(32-p.Bits()) - 1)
	}
	all := uint32(1)<<(32-p.Bits()) - 1
	return host(a) != 0 && host(a) != all && host(r) != 0 && host(r) != all
}

// interfaceAddrs asks the kernel for the IPv4 addresses of an interface.
func interfaceAddrs(name string) (out []netip.Prefix) {
	data, err := os.ReadFile("/sys/class/net/" + name + "/ifindex")
	if err != nil {
		return nil
	}
	index, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 32)
	if err != nil {
		return nil
	}
	rib, err := syscall.NetlinkRIB(syscall.RTM_GETADDR, syscall.AF_INET)
	if err != nil {
		return nil
	}
	messages, err := syscall.ParseNetlinkMessage(rib)
	if err != nil {
		return nil
	}
	for _, m := range messages {
		// struct ifaddrmsg: family, prefix length, flags, scope, index.
		if m.Header.Type != syscall.RTM_NEWADDR || len(m.Data) < syscall.SizeofIfAddrmsg || binary.NativeEndian.Uint32(m.Data[4:8]) != uint32(index) {
			continue
		}
		attrs, err := syscall.ParseNetlinkRouteAttr(&m)
		if err != nil {
			continue
		}
		for _, at := range attrs {
			if at.Attr.Type == syscall.IFA_LOCAL && len(at.Value) == 4 {
				out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte(at.Value)), int(m.Data[1])))
			}
		}
	}
	return out
}

// address is the private IPv4 address of an interface.
func (h networkHost) address(name string) (netip.Prefix, bool) {
	for _, p := range h.addrs(name) {
		if p.Addr().Is4() && p.Addr().IsPrivate() {
			return p, true
		}
	}
	return netip.Prefix{}, false
}

// router is the gateway of the default route of an interface, or "".
func (h networkHost) router(name string) string {
	data, err := os.ReadFile(h.path("/proc/net/route"))
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != name || f[1] != "00000000" {
			continue
		}
		b, err := hex.DecodeString(f[2])
		if err != nil || len(b) != 4 {
			continue
		}
		return netip.AddrFrom4([4]byte{b[3], b[2], b[1], b[0]}).String()
	}
	return ""
}

// networkFileText is what the .network file of an interface says.
func (h networkHost) networkFileText(ctx context.Context, name string) string {
	text, ok := h.out(ctx, networkctlTool, "--no-pager", "status", "--", name)
	if !ok {
		return ""
	}
	for line := range strings.Lines(text) {
		if f, found := strings.CutPrefix(strings.TrimSpace(line), "Network File: "); found && filepath.IsAbs(f) {
			data, err := os.ReadFile(h.path(f))
			if err != nil {
				return ""
			}
			return string(data)
		}
	}
	return ""
}

// staticElsewhere: the file of the system itself gives the interface an
// address. A drop-in cannot take that away safely, so Oarfish leaves it.
func (h networkHost) staticElsewhere(ctx context.Context, name string) bool {
	for line := range strings.Lines(h.networkFileText(ctx, name)) {
		if strings.HasPrefix(strings.TrimSpace(line), "Address=") {
			return true
		}
	}
	return false
}

// addressDropIn replaces DHCP for IPv4; DHCP for IPv6 stays where it was on.
func (h networkHost) addressDropIn(ctx context.Context, q networkRequest) []byte {
	dhcp := "no"
	text := h.networkFileText(ctx, q.Interface)
	for _, on := range []string{"DHCP=yes", "DHCP=true", "DHCP=ipv6"} {
		if strings.Contains(text, on) {
			dhcp = "ipv6"
		}
	}
	return []byte("# Written by Oarfish. Changes here are overwritten.\n[Network]\nDHCP=" + dhcp +
		"\nAddress=" + q.Address + "\nGateway=" + q.Router + "\n")
}

// settingsFor are the properties of a NetworkManager connection for a change.
func (h networkHost) settingsFor(ctx context.Context, c connection, q networkRequest) ([]string, string) {
	if q.Kind != kindIPv4 {
		if len(q.Servers) == 0 {
			if method, _ := h.out(ctx, nmcliTool, "-g", "ipv4.method", "connection", "show", c.uuid); method == "manual" {
				return nil, refusalNetworkDNSNeeded
			}
		}
		args, ok := nmSettings(c, q.Servers)
		if !ok {
			return nil, refusalNetworkAddress
		}
		return args, refusalNone
	}
	if !c.v4 {
		return nil, refusalNetworkAddress
	}
	if q.Address == "" {
		return []string{"ipv4.method", "auto", "ipv4.addresses", "", "ipv4.gateway", "", "ipv4.dns", "", "ipv4.ignore-auto-dns", "no"}, refusalNone
	}
	var four []string
	for _, s := range q.Servers {
		if netip.MustParseAddr(s).Is4() {
			four = append(four, s)
		}
	}
	return []string{"ipv4.method", "manual", "ipv4.addresses", q.Address, "ipv4.gateway", q.Router,
		"ipv4.dns", strings.Join(four, ","), "ipv4.ignore-auto-dns", "yes"}, refusalNone
}
