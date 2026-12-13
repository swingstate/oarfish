package host

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"io/fs"
	"net/netip"
	"slices"
	"strconv"

	"github.com/swingstate/oarfish/backend/internal/platform/source"
)

// Listener families, scopes and owners. The address is never in a fact: only
// its scope.
const (
	FamilyTCP4 = "tcp4"
	FamilyTCP6 = "tcp6"
	FamilyUDP4 = "udp4"
	FamilyUDP6 = "udp6"

	ScopeLoopback = "loopback"
	ScopeAll      = "all"
	ScopeSpecific = "specific"

	OwnerRoot    = "root"
	OwnerOarfish = "oarfish"
	OwnerOther   = "other"
)

// The socket states of /proc/net/{tcp,udp}: 0A is LISTEN; an unconnected
// UDP socket is 07 (CLOSE) with a zero remote address.
const (
	tcpListen = "0A"
	udpBound  = "07"
)

// listenerFacts: the listening TCP ports and the bound UDP ports of both
// families, from procfs of the network (H2; whether the core's sandbox can
// read it is checked on the devices, ADR 0015 A4). Equal entries (the same
// family, port, scope and owner) count once. Every table that cannot be read
// makes the kind unknown, so that a missing port is never reported as free.
func listenerFacts(fsys fs.FS, uid int) ([]Fact, bool) {
	var out []Fact
	for _, t := range []struct{ family, file string }{
		{FamilyTCP4, pathTCP4}, {FamilyTCP6, pathTCP6}, {FamilyUDP4, pathUDP4}, {FamilyUDP6, pathUDP6},
	} {
		data, err := source.ReadFile(fsys, t.file, limitNetTable)
		if err != nil {
			return nil, false
		}
		out = append(out, parseSockets(data, t.family, uid)...)
	}
	slices.SortFunc(out, func(a, b Fact) int {
		return cmp.Or(cmp.Compare(a.Family, b.Family), cmp.Compare(a.Port, b.Port), cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Owner, b.Owner))
	})
	return slices.CompactFunc(out, func(a, b Fact) bool {
		return a.Family == b.Family && a.Port == b.Port && a.Scope == b.Scope && a.Owner == b.Owner
	}), true
}

// parseSockets reads one table of /proc/net (a fuzz target). A line is
// "sl local rem st tx:rx tr:when retrnsmt uid timeout inode ..."; the local
// address is hex in the kernel's byte order and the port hex.
func parseSockets(data []byte, family string, uid int) []Fact {
	v6 := family == FamilyTCP6 || family == FamilyUDP6
	tcp := family == FamilyTCP4 || family == FamilyTCP6
	var out []Fact
	for i, line := range bytes.Split(data, []byte("\n")) {
		f := bytes.Fields(line)
		if i == 0 || len(f) < 8 {
			continue // the header, or a short line
		}
		st := string(f[3])
		if (tcp && st != tcpListen) || (!tcp && st != udpBound) {
			continue
		}
		addr, port, ok := socketAddr(string(f[1]), v6)
		if !ok || port == 0 {
			continue
		}
		if !tcp {
			if _, rport, ok := socketAddr(string(f[2]), v6); !ok || rport != 0 {
				continue // a connected UDP socket is not a listener
			}
		}
		u, err := strconv.Atoi(string(f[7]))
		if err != nil || u < 0 {
			continue
		}
		owner := OwnerOther
		switch {
		case u == 0:
			owner = OwnerRoot
		case u == uid:
			owner = OwnerOarfish
		}
		out = append(out, Fact{Ref: family + ":" + strconv.Itoa(port), State: StateListening,
			Family: family, Port: port, Scope: scope(addr), Owner: owner})
	}
	return out
}

// socketAddr decodes "0100007F:0016" (IPv4) or 32 hex digits and a port
// (IPv6). Each 32-bit word of the address is in the host's byte order, which
// is little endian on arm64.
func socketAddr(s string, v6 bool) (netip.Addr, int, bool) {
	a, p, ok := bytes.Cut([]byte(s), []byte(":"))
	if !ok || len(p) != 4 {
		return netip.Addr{}, 0, false
	}
	port, err := strconv.ParseUint(string(p), 16, 16)
	if err != nil {
		return netip.Addr{}, 0, false
	}
	want := 8
	if v6 {
		want = 32
	}
	if len(a) != want {
		return netip.Addr{}, 0, false
	}
	raw, err := hex.DecodeString(string(a))
	if err != nil {
		return netip.Addr{}, 0, false
	}
	for w := 0; w+4 <= len(raw); w += 4 {
		raw[w], raw[w+1], raw[w+2], raw[w+3] = raw[w+3], raw[w+2], raw[w+1], raw[w]
	}
	if v6 {
		return netip.AddrFrom16([16]byte(raw)), int(port), true
	}
	return netip.AddrFrom4([4]byte(raw)), int(port), true
}

func scope(a netip.Addr) string {
	a = a.Unmap()
	switch {
	case a.IsUnspecified():
		return ScopeAll
	case a.IsLoopback():
		return ScopeLoopback
	}
	return ScopeSpecific
}
