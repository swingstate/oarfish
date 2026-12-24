// The apps that answer DNS (ADR 0019 A12): AdGuard Home and Pi-hole. Port 53
// lies below the kernel's limit for ports of users without rights, so while one
// of them is set up the limit is 53, and Oarfish puts it back when the app is
// removed. Only one of them is set up at a time.

package main

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	dnsPort = 53
	// portLimitFile keeps the lowered limit across a start of the hardware,
	// with the value it had before.
	portLimitFile   = "/etc/sysctl.d/60-oarfish-dns.conf"
	portLimitKernel = "/proc/sys/net/ipv4/ip_unprivileged_port_start"
	portLimitKey    = "net.ipv4.ip_unprivileged_port_start"
	portLimitBefore = "# before: "

	refusalDNSExists = "dns_app_exists"

	// restartDropIn lets the engine's start of the apps try again: at a start
	// of the hardware it can run before the network has its address, and port
	// 53 is bound to that address beside the hardware's own resolver.
	restartDropIn = "/etc/systemd/user/podman-restart.service.d/60-oarfish-dns.conf"
	restartRetry  = "[Service]\nRestart=on-failure\nRestartSec=10\n"
)

// retryRestart writes restartDropIn; the next enable of the unit reads it.
func (h packageHost) retryRestart() bool {
	file := h.path(restartDropIn)
	return os.MkdirAll(filepath.Dir(file), 0o755) == nil &&
		os.WriteFile(file, []byte(restartRetry), 0o644) == nil
}

// openDNSPort lowers the limit to 53. A limit that already allows it is left
// alone, and then nothing is to put back.
func (h packageHost) openDNSPort() bool {
	b, err := os.ReadFile(h.path(portLimitKernel))
	now, errN := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || errN != nil {
		return false
	}
	if now <= dnsPort {
		return true
	}
	text := portLimitBefore + strconv.Itoa(now) + "\n" + portLimitKey + " = " + strconv.Itoa(dnsPort) + "\n"
	if os.WriteFile(h.path(portLimitFile), []byte(text), 0o644) != nil {
		return false
	}
	if os.WriteFile(h.path(portLimitKernel), []byte(strconv.Itoa(dnsPort)+"\n"), 0o644) != nil {
		os.Remove(h.path(portLimitFile))
		return false
	}
	return true
}

// closeDNSPort puts the limit back where Oarfish lowered it; without its file
// it changes nothing.
func (h packageHost) closeDNSPort() bool {
	if err := os.Remove(h.path(restartDropIn)); err != nil && !os.IsNotExist(err) {
		return false
	}
	// The folder goes too when nothing else is in it.
	_ = os.Remove(filepath.Dir(h.path(restartDropIn)))
	b, err := os.ReadFile(h.path(portLimitFile))
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	before := 1024
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), portLimitBefore); ok {
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1<<16 {
				before = n
			}
		}
	}
	return os.WriteFile(h.path(portLimitKernel), []byte(strconv.Itoa(before)+"\n"), 0o644) == nil &&
		os.Remove(h.path(portLimitFile)) == nil
}

// dnsBind says where port 53 is published: on all addresses ("") when nothing
// holds the port, on the address of the home network when only the hardware's
// own resolver on a loopback address does (systemd-resolved). Anything else
// that holds it, and a table that cannot be read, refuses.
func (h packageHost) dnsBind(lan string) (bind string, free bool) {
	loopbackOnly := false
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6"} {
		f, err := os.Open(h.path(table))
		if err != nil {
			return "", false
		}
		s := bufio.NewScanner(f)
		for s.Scan() {
			fields := strings.Fields(s.Text())
			// Listening TCP is state 0A; a bound UDP socket without a peer is 07.
			want := "0A"
			if strings.Contains(table, "udp") {
				want = "07"
			}
			if len(fields) < 4 || fields[3] != want {
				continue
			}
			addr, port, _ := strings.Cut(fields[1], ":")
			if port != "0035" {
				continue
			}
			ip, ok := tableIP(addr)
			if !ok || ip.IsUnspecified() || ip.Unmap().String() == lan {
				f.Close()
				return "", false
			}
			loopbackOnly = true
		}
		err = s.Err()
		f.Close()
		if err != nil {
			return "", false
		}
	}
	if !loopbackOnly {
		return "", true
	}
	return lan, lan != ""
}

// tableIP reads an address of the kernel's tables: hex words of 32 bit in the
// byte order of the machine, which is little endian here.
func tableIP(s string) (netip.Addr, bool) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 4 && len(b) != 16 {
		return netip.Addr{}, false
	}
	for i := 0; i+4 <= len(b); i += 4 {
		binary.BigEndian.PutUint32(b[i:], binary.LittleEndian.Uint32(b[i:]))
	}
	return netip.AddrFromSlice(b)
}

// lanAddress is the private IPv4 address the hardware has in the network the
// default route with the lowest metric leaves by; "" when there is none.
func (h packageHost) lanAddress() string {
	b, err := os.ReadFile(h.path("/proc/net/route"))
	own := h.own
	if own == nil {
		own = systemAddresses
	}
	addrs, ok := own()
	if err != nil || !ok {
		return ""
	}
	// The rows are: interface, destination, gateway, flags, two counts,
	// metric and mask; addresses in the byte order of the machine.
	var rows [][]string
	best, metric := "", 0
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 8 {
			continue
		}
		rows = append(rows, f)
		if m, err := strconv.Atoi(f[6]); err == nil && f[1] == "00000000" && f[7] == "00000000" && (best == "" || m < metric) {
			best, metric = f[0], m
		}
	}
	for _, f := range rows {
		net, okN := tableIP(f[1])
		mask, okM := tableIP(f[7])
		if f[0] != best || !okN || !okM || mask.IsUnspecified() {
			continue
		}
		n, m := net.As4(), mask.As4()
		for _, a := range addrs {
			if !a.Is4() || !a.IsPrivate() {
				continue
			}
			ip := a.As4()
			if binary.BigEndian.Uint32(ip[:])&binary.BigEndian.Uint32(m[:]) == binary.BigEndian.Uint32(n[:]) {
				return a.String()
			}
		}
	}
	return ""
}
