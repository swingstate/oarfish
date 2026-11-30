// Package lanaddr finds the LAN addresses of the device and its name in the
// local network (ADR 0012 N1, N2). It reads /proc and /sys only: no netlink and
// no program (ADR 0012 C3). The file system is injected, so tests need no real
// interface.
package lanaddr

import (
	"io/fs"
	"net/netip"
	"sort"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/metrics/parse"
	"github.com/swingstate/oarfish/backend/internal/platform/source"
)

// The files the reader opens, relative to the root of the injected file system.
const (
	pathInet6    = "proc/net/if_inet6"
	pathFibTrie  = "proc/net/fib_trie"
	pathRoute    = "proc/net/route"
	pathHostname = "proc/sys/kernel/hostname"
	dirNet       = "sys/class/net"

	maxFile      = 256 << 10
	maxHostname  = 256
	maxInterface = 64
)

// Snapshot is what one read found.
type Snapshot struct {
	// Hostname is the first label of the host name, in lower case, when it is a
	// valid DNS label; otherwise it is empty and the certificate has no name.
	Hostname string
	// LAN are the LAN addresses of N1, sorted, without duplicates.
	LAN []netip.Addr
	// Own are the other addresses the device itself holds, loopback excluded
	// (the connection gate counts a connection from one of them against the
	// loopback reserve, ADR 0012 N7 item 7). LAN addresses are included.
	Own []netip.Addr
}

// Reader reads a Snapshot from a file system laid out like the root of Linux.
type Reader struct{ FS fs.FS }

// Host reads the real system.
func Host() Reader { return Reader{FS: source.Host()} }

// Read reads the files again. A file that cannot be read empties its part: it
// never makes an address a LAN address.
func (r Reader) Read() Snapshot {
	snap := Snapshot{Hostname: hostLabel(r.FS)}

	physical := map[string]bool{}
	for _, name := range listNames(r.FS) {
		physical[name] = isPhysical(r.FS, name)
	}

	own := map[netip.Addr]bool{}
	lan := map[netip.Addr]bool{}

	// IPv6 comes with its interface (rule 4: no hardware address inside).
	if data, err := source.ReadFile(r.FS, pathInet6, maxFile); err == nil {
		for _, e := range parse.ParseInet6(data) {
			own[e.Addr] = true
			if e.Scope != parse.Inet6ScopeGlobal || e.Flags&(parse.Inet6FlagDADFail|parse.Inet6FlagTentative) != 0 {
				continue // link-local, host scope, tentative or failed (rules 3)
			}
			if !physical[e.Iface] || !isPrivate(e.Addr) || parse.DerivedFromHardwareAddress(e.Addr) {
				continue
			}
			lan[e.Addr] = true
		}
	}

	// IPv4 has no interface in the trie: an address belongs to the interface
	// whose connected network contains it, and it is a LAN address only when
	// exactly one interface's network does (rule 5, ADR 0012 N1).
	trie, err1 := source.ReadFile(r.FS, pathFibTrie, maxFile)
	routes, err2 := source.ReadFile(r.FS, pathRoute, maxFile)
	if err1 == nil {
		for _, a := range parse.ParseFibTrieLocal(trie) {
			own[a] = true
		}
	}
	if err1 == nil && err2 == nil {
		connected := parse.ParseRoutes(routes)
		for _, a := range parse.ParseFibTrieLocal(trie) {
			owners := map[string]bool{}
			for _, rt := range connected {
				if rt.Prefix.Contains(a) {
					owners[rt.Iface] = true
				}
			}
			if len(owners) != 1 {
				continue
			}
			for iface := range owners {
				if physical[iface] && isPrivate(a) {
					lan[a] = true
				}
			}
		}
	}

	snap.LAN = sortedKeys(lan)
	snap.Own = sortedKeys(own)
	return snap
}

// isPrivate is rule 2: IPv4 in 10.0.0.0/8, 172.16.0.0/12 or 192.168.0.0/16, or
// IPv6 in fc00::/7. A mapped address, a zone, a loopback, a link-local and an
// unspecified address are not private here.
func isPrivate(a netip.Addr) bool {
	if !a.IsValid() || a.Zone() != "" || a.Is4In6() || a.IsLoopback() || a.IsUnspecified() || a.IsLinkLocalUnicast() {
		return false
	}
	return a.IsPrivate()
}

// IsPrivate reports whether a is in one of the ranges of rule 2. The connection
// gate uses it for the source of a connection.
func IsPrivate(a netip.Addr) bool { return isPrivate(a.Unmap()) }

// isPhysical is rule 1: /sys/class/net/<if>/device exists and the interface is
// not a bridge. A tunnel, a bridge, a veth or a container interface has no
// device.
func isPhysical(fsys fs.FS, name string) bool {
	if !validInterface(name) {
		return false
	}
	base := dirNet + "/" + name + "/"
	return source.Exists(fsys, base+"device") && !source.Exists(fsys, base+"bridge")
}

func listNames(fsys fs.FS) []string {
	entries, err := fs.ReadDir(fsys, dirNet)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if len(names) >= maxInterface {
			break
		}
		if validInterface(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names
}

// validInterface accepts the characters real interface names use; the name
// becomes part of a path.
func validInterface(s string) bool {
	if s == "" || len(s) > 15 || s == "." || s == ".." {
		return false
	}
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-', c == '.', c == ':', c == '@':
		default:
			return false
		}
	}
	return true
}

// hostLabel is the name for <name>.local (ADR 0012 N2): the first label of the
// kernel host name when it can be a DNS label.
func hostLabel(fsys fs.FS) string {
	data, err := source.ReadFile(fsys, pathHostname, maxHostname)
	if err != nil {
		return ""
	}
	return Label(string(data))
}

// Label returns the first label of a host name in lower case, or "" when it is
// not a valid DNS label (letters, digits and inner hyphens, 1 to 63).
func Label(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	label, _, _ := strings.Cut(host, ".")
	if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
		return ""
	}
	for _, c := range label {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return ""
		}
	}
	return label
}

func sortedKeys(m map[netip.Addr]bool) []netip.Addr {
	out := make([]netip.Addr, 0, len(m))
	for a := range m {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Less(out[j]) })
	return out
}
