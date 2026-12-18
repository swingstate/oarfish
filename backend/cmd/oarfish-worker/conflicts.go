package main

// The preflight of an installation (ADR 0016 T5): nothing of Tailscale is on
// the system in any other form, nothing else holds what it needs. A fact
// that cannot be read is unknown, never absent.

import (
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// The ranges Tailscale uses for itself, and the priorities of its policy
// rules.
var (
	cgnat     = netip.MustParsePrefix("100.64.0.0/10")
	tailnetV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

	vendorInterface = regexp.MustCompile(`^tailscale[0-9]{1,2}$`)
)

const (
	firstVendorRule = 5210
	lastVendorRule  = 5270
)

// installable refuses an installation that would sit next to another one or
// break the network.
func (h packageHost) installable() (refusal string) {
	present, _, known := h.packageState()
	if !known {
		return refusalHostUnknown
	}
	if present {
		return refusalForeign
	}
	// A binary without a package, a snap, the vendor's own source file, a unit
	// file of one's own. The unit that a removal masked and the daemon's state
	// folder stay behind a removal and are not an installation.
	for _, p := range []string{"/usr/bin/tailscale", "/usr/sbin/tailscaled", "/snap/tailscale", "/snap/bin/tailscale",
		"/etc/apt/sources.list.d/tailscale.list", "/etc/apt/sources.list.d/tailscale.sources"} {
		switch _, err := os.Lstat(h.path(p)); {
		case err == nil:
			return refusalForeign
		case !errors.Is(err, fs.ErrNotExist):
			return refusalHostUnknown
		}
	}
	unit := h.path("/etc/systemd/system/" + vendorUnit)
	switch fi, err := os.Lstat(unit); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return refusalHostUnknown
	case fi.Mode()&fs.ModeSymlink == 0:
		return refusalForeign
	default:
		if target, err := os.Readlink(unit); err != nil || target != "/dev/null" {
			return refusalForeign
		}
	}
	interfaces, err := os.ReadDir(h.path("/sys/class/net"))
	if err != nil {
		return refusalHostUnknown
	}
	physical := map[string]bool{}
	for _, i := range interfaces {
		if vendorInterface.MatchString(i.Name()) {
			return refusalForeign
		}
		_, err := os.Stat(filepath.Join(h.path("/sys/class/net"), i.Name(), "device"))
		physical[i.Name()] = err == nil
	}
	return h.conflicts(physical)
}

func (h packageHost) conflicts(physical map[string]bool) (refusal string) {
	addresses, ok := h.addresses()
	if !ok {
		return refusalHostUnknown
	}
	for _, a := range addresses {
		ip := a.Unmap()
		if cgnat.Contains(ip) || tailnetV6.Contains(ip) {
			return refusalConflict
		}
	}
	routed, ok := h.routedInCGNAT(physical)
	if !ok {
		return refusalHostUnknown
	}
	if routed {
		return refusalConflict
	}
	rules, ok := h.rules()
	if !ok {
		return refusalHostUnknown
	}
	for _, p := range rules {
		if p >= firstVendorRule && p <= lastVendorRule {
			return refusalConflict
		}
	}
	for _, p := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		used, ok := h.udpPortUsed(p)
		if !ok {
			return refusalHostUnknown
		}
		if used {
			return refusalPortInUse
		}
	}
	return ""
}

// routedInCGNAT: a physical interface has a route inside 100.64.0.0/10. The
// table holds addresses as the hexadecimal digits of the value in the
// machine's order, little-endian on the supported boards.
func (h packageHost) routedInCGNAT(physical map[string]bool) (routed, ok bool) {
	data, err := readBounded(h.path("/proc/net/route"), 256<<10)
	if err != nil {
		return false, false
	}
	first := true
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if first {
			first = false
			continue
		}
		if len(f) < 8 {
			return false, false
		}
		dst, e1 := strconv.ParseUint(f[1], 16, 32)
		mask, e2 := strconv.ParseUint(f[7], 16, 32)
		if e1 != nil || e2 != nil {
			return false, false
		}
		ip := netip.AddrFrom4([4]byte{byte(dst), byte(dst >> 8), byte(dst >> 16), byte(dst >> 24)})
		ones := 0
		for m := mask; m != 0; m >>= 1 {
			ones += int(m & 1)
		}
		if physical[f[0]] && ones >= cgnat.Bits() && cgnat.Contains(ip) {
			return true, true
		}
	}
	return false, true
}

func (h packageHost) udpPortUsed(path string) (used, ok bool) {
	data, err := readBounded(h.path(path), 1<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return false, true // no IPv6
	}
	if err != nil {
		return false, false
	}
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) > 1 {
			if _, port, found := strings.Cut(f[1], ":"); found && port == daemonPort {
				return true, true
			}
		}
	}
	return false, true
}

// freeBytes is what an unprivileged writer may still use.
func freeBytes(path string) (uint64, bool) {
	var s syscall.Statfs_t
	if syscall.Statfs(path, &s) != nil {
		return 0, false
	}
	return s.Bavail * uint64(s.Bsize), true
}
