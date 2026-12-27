package main

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Network settings with a way back (ADR 0028 W2, W3): the DNS servers of one
// interface. Two adapters, picked from what runs on the hardware:
//
//	networkmanager  a change of the running connection that is not saved
//	                ("nmcli device modify"); confirmed, it is written to the
//	                connection; taken back with "nmcli device reapply".
//	networkd        a drop-in of the interface's network file below /run;
//	                confirmed, a drop-in below /etc; taken back by removing
//	                the one below /run.
//
// Nothing permanent happens before the confirmation: after a reboot the old
// state is there. The class network-revert is the same program, started by a
// timer of systemd that the broker sets before the change.
const (
	classNetwork       = "network"
	classNetworkRevert = "network-revert"

	opNetworkState   = "network.state"
	opNetworkDNSSet  = "network.dns_set"
	opNetworkConfirm = "network.confirm"
	opNetworkRevert  = "network.revert"

	nmcliTool      = "/usr/bin/nmcli"
	networkctlTool = "/usr/bin/networkctl"
	resolvectlTool = "/usr/bin/resolvectl"

	backendNM       = "networkmanager"
	backendNetworkd = "networkd"

	networkdRun    = "/run/systemd/network"
	networkdEtc    = "/etc/systemd/network"
	trialDropIn    = "99-oarfish-trial.conf" // sorts after the kept one
	keptDropIn     = "90-oarfish.conf"
	maxDNSServers  = 3
	maxLinks       = 8
	networkTimeout = 18 * time.Second // below what the broker waits

	refusalNetworkUnsupported = "network_unsupported"
	refusalNetworkInterface   = "network_interface_unknown"
	refusalNetworkAddress     = "network_address_unusable" // the connection has no such protocol
	refusalNetworkOverridden  = "network_dns_overridden"
	refusalNetworkFailed      = "network_failed"
)

var interfaceForm = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,14}$`)

// networkRequest is the member network of a request. Servers empty: automatic.
type networkRequest struct {
	Interface string   `json:"interface,omitempty"`
	Servers   []string `json:"servers,omitempty"`
}

// networkState is the member network of a result of network.state.
type networkState struct {
	Backend string        `json:"backend"` // "" where neither or both run
	Links   []networkLink `json:"links"`
}

type networkLink struct {
	Name string   `json:"name"`
	Wifi bool     `json:"wifi"`
	Own  bool     `json:"own"` // servers that were chosen, not the network's
	DNS  []string `json:"dns"`
}

func isNetworkOp(op string) bool {
	return op == opNetworkState || op == opNetworkDNSSet || op == opNetworkConfirm || op == opNetworkRevert
}

// usableServer: an address a resolver can have, in its usual writing.
func usableServer(s string) bool {
	a, err := netip.ParseAddr(s)
	return err == nil && a.Zone() == "" && a.String() == s && !a.IsUnspecified() && !a.IsMulticast() && !a.IsLoopback()
}

func (q *networkRequest) valid(op string) bool {
	if op == opNetworkState {
		return q.Interface == "" && q.Servers == nil
	}
	if !interfaceForm.MatchString(q.Interface) || len(q.Servers) > maxDNSServers {
		return false
	}
	for i, s := range q.Servers {
		if !usableServer(s) || slices.Contains(q.Servers[:i], s) {
			return false
		}
	}
	return true
}

// networkHost is the system as the class sees it. Only tests replace it.
type networkHost struct {
	root  string // "" in production
	run   func(ctx context.Context, path string, args []string) ([]byte, int, error)
	pause time.Duration
}

var networkSystem = networkHost{run: runStdout, pause: time.Second}

func (h networkHost) path(p string) string { return filepath.Join("/", h.root, p) }

func (h networkHost) out(ctx context.Context, path string, args ...string) (string, bool) {
	out, exit, err := h.run(ctx, path, args)
	return strings.TrimSpace(string(out)), err == nil && exit == 0
}

func (h networkHost) ok(ctx context.Context, path string, args ...string) bool {
	_, ok := h.out(ctx, path, args...)
	return ok
}

// backend is the one network manager that runs.
func (h networkHost) backend(ctx context.Context) string {
	nm := h.ok(ctx, systemctl, "is-active", "--quiet", "NetworkManager.service")
	nd := h.ok(ctx, systemctl, "is-active", "--quiet", "systemd-networkd.service")
	switch {
	case nm && !nd:
		return backendNM
	case nd && !nm:
		return backendNetworkd
	}
	return ""
}

// physical lists the interfaces that are hardware.
func (h networkHost) physical() (names []string) {
	entries, err := os.ReadDir(h.path("/sys/class/net"))
	if err != nil {
		return nil
	}
	for _, e := range entries {
		n := e.Name()
		if !interfaceForm.MatchString(n) {
			continue
		}
		if _, err := os.Stat(h.path("/sys/class/net/" + n + "/device")); err == nil && len(names) < maxLinks {
			names = append(names, n)
		}
	}
	return names
}

// servers reads the addresses out of the answer of a program, whatever stands
// between them.
func servers(text string) []string {
	out := []string{}
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return r == ' ' || r == '\n' || r == '|' || r == ',' }) {
		f = strings.ReplaceAll(f, `\:`, ":") // nmcli -g escapes colons
		if usableServer(f) && !slices.Contains(out, f) && len(out) < 8 {
			out = append(out, f)
		}
	}
	return out
}

// connection is the NetworkManager connection in use on an interface.
type connection struct {
	uuid   string
	v4, v6 bool // the protocol takes settings
}

var connectionForm = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

func (h networkHost) connection(ctx context.Context, name string) (connection, bool) {
	uuid, ok := h.out(ctx, nmcliTool, "-g", "GENERAL.CON-UUID", "device", "show", name)
	if !ok || !connectionForm.MatchString(uuid) {
		return connection{}, false
	}
	takes := func(key string) bool {
		m, ok := h.out(ctx, nmcliTool, "-g", key, "connection", "show", uuid)
		return ok && m != "disabled" && m != "ignore" && m != ""
	}
	return connection{uuid: uuid, v4: takes("ipv4.method"), v6: takes("ipv6.method")}, true
}

func (h networkHost) dnsNow(ctx context.Context, backend, name string) []string {
	var text string
	if backend == backendNM {
		text, _ = h.out(ctx, nmcliTool, "-g", "IP4.DNS,IP6.DNS", "device", "show", name)
	} else {
		text, _ = h.out(ctx, resolvectlTool, "dns", name)
		_, text, _ = strings.Cut(text, "):") // "Link 2 (eth0): a b"
	}
	return servers(text)
}

// networkFile is the file name of the .network file networkd uses for name.
func (h networkHost) networkFile(ctx context.Context, name string) (string, bool) {
	text, ok := h.out(ctx, networkctlTool, "--no-pager", "status", "--", name)
	if !ok {
		return "", false
	}
	for line := range strings.Lines(text) {
		if f, found := strings.CutPrefix(strings.TrimSpace(line), "Network File: "); found {
			base := filepath.Base(f)
			return base, strings.HasSuffix(base, ".network")
		}
	}
	return "", false
}

func (h networkHost) state(ctx context.Context) networkState {
	s := networkState{Backend: h.backend(ctx), Links: []networkLink{}}
	if s.Backend == "" {
		return s
	}
	for _, name := range h.physical() {
		l := networkLink{Name: name}
		_, err := os.Stat(h.path("/sys/class/net/" + name + "/wireless"))
		l.Wifi = err == nil
		if s.Backend == backendNM {
			c, ok := h.connection(ctx, name)
			if !ok {
				continue // not connected
			}
			four, _ := h.out(ctx, nmcliTool, "-g", "ipv4.ignore-auto-dns", "connection", "show", c.uuid)
			six, _ := h.out(ctx, nmcliTool, "-g", "ipv6.ignore-auto-dns", "connection", "show", c.uuid)
			l.Own = four == "yes" || six == "yes"
		} else {
			file, ok := h.networkFile(ctx, name)
			if !ok {
				continue
			}
			_, err := os.Stat(h.path(filepath.Join(networkdEtc, file+".d", keptDropIn)))
			l.Own = err == nil
		}
		l.DNS = h.dnsNow(ctx, s.Backend, name)
		s.Links = append(s.Links, l)
	}
	return s
}

// nmSettings are the DNS properties of a connection for the chosen servers.
func nmSettings(c connection, chosen []string) ([]string, bool) {
	var four, six []string
	for _, s := range chosen {
		if netip.MustParseAddr(s).Is4() {
			four = append(four, s)
		} else {
			six = append(six, s)
		}
	}
	if len(four) > 0 && !c.v4 || len(six) > 0 && !c.v6 {
		return nil, false
	}
	ignore := "no"
	if len(chosen) > 0 {
		ignore = "yes"
	}
	var args []string
	if c.v4 {
		args = append(args, "ipv4.dns", strings.Join(four, ","), "ipv4.ignore-auto-dns", ignore)
	}
	if c.v6 {
		args = append(args, "ipv6.dns", strings.Join(six, ","), "ipv6.ignore-auto-dns", ignore)
	}
	return args, len(args) > 0
}

// dropInFor is the content of a drop-in. The empty DNS= drops the servers set
// before; without chosen servers those of the network count.
func dropInFor(chosen []string) []byte {
	text := "# Written by Oarfish. Changes here are overwritten.\n[Network]\nDNS=\n"
	use := "true"
	for _, s := range chosen {
		text += "DNS=" + s + "\n"
		use = "false"
	}
	for _, section := range []string{"DHCPv4", "DHCPv6", "IPv6AcceptRA"} {
		text += "\n[" + section + "]\nUseDNS=" + use + "\n"
	}
	return []byte(text)
}

// writeNetworkd writes a drop-in that networkd, which is not root, can read.
func (h networkHost) writeNetworkd(dir, file, name string, data []byte) bool {
	d := h.path(filepath.Join(dir, file+".d"))
	if os.MkdirAll(d, 0o755) != nil || os.Chmod(d, 0o755) != nil {
		return false
	}
	tmp := filepath.Join(d, name+".tmp")
	os.Remove(tmp)
	if os.WriteFile(tmp, data, 0o644) != nil || os.Chmod(tmp, 0o644) != nil {
		return false
	}
	return os.Rename(tmp, filepath.Join(d, name)) == nil
}

func (h networkHost) reconfigure(ctx context.Context, name string) bool {
	return h.ok(ctx, networkctlTool, "reload") && h.ok(ctx, networkctlTool, "reconfigure", "--", name)
}

// trial applies the servers so that a reboot takes them back.
func (h networkHost) trial(ctx context.Context, q networkRequest) string {
	backend := h.backend(ctx)
	if backend == "" {
		return refusalNetworkUnsupported
	}
	if !slices.Contains(h.physical(), q.Interface) {
		return refusalNetworkInterface
	}
	switch backend {
	case backendNM:
		c, ok := h.connection(ctx, q.Interface)
		if !ok {
			return refusalNetworkInterface
		}
		settings, ok := nmSettings(c, q.Servers)
		if !ok {
			return refusalNetworkAddress
		}
		if !h.ok(ctx, nmcliTool, append([]string{"device", "modify", q.Interface}, settings...)...) {
			return refusalNetworkFailed
		}
	case backendNetworkd:
		file, ok := h.networkFile(ctx, q.Interface)
		if !ok {
			return refusalNetworkInterface
		}
		if !h.writeNetworkd(networkdRun, file, trialDropIn, dropInFor(q.Servers)) || !h.reconfigure(ctx, q.Interface) {
			return refusalNetworkFailed
		}
	}
	// Chosen servers have to be in use; those of the network may take a while.
	for try := 0; len(q.Servers) > 0; try++ {
		now := h.dnsNow(ctx, backend, q.Interface)
		if !slices.ContainsFunc(q.Servers, func(s string) bool { return !slices.Contains(now, s) }) {
			break
		}
		if try == 5 {
			return refusalNetworkOverridden
		}
		time.Sleep(h.pause)
	}
	return refusalNone
}

// revert takes an unconfirmed change back. It asks no interface for its
// network file: the link may be down because of the change.
func (h networkHost) revert(ctx context.Context, q networkRequest) string {
	switch h.backend(ctx) {
	case backendNM:
		// Where the running device cannot be set anew, the saved connection,
		// which the trial did not touch, is activated again.
		if !h.ok(ctx, nmcliTool, "device", "reapply", q.Interface) && !h.ok(ctx, nmcliTool, "device", "connect", q.Interface) {
			return refusalNetworkFailed
		}
	case backendNetworkd:
		found, err := filepath.Glob(h.path(networkdRun) + "/*.network.d/" + trialDropIn)
		if err != nil {
			return refusalNetworkFailed
		}
		for _, f := range found {
			if os.Remove(f) != nil {
				return refusalNetworkFailed
			}
		}
		if !h.reconfigure(ctx, q.Interface) {
			return refusalNetworkFailed
		}
	default:
		return refusalNetworkUnsupported
	}
	return refusalNone
}

// confirm makes the change permanent.
func (h networkHost) confirm(ctx context.Context, q networkRequest) string {
	switch h.backend(ctx) {
	case backendNM:
		c, ok := h.connection(ctx, q.Interface)
		if !ok {
			return refusalNetworkInterface
		}
		settings, ok := nmSettings(c, q.Servers)
		if !ok {
			return refusalNetworkAddress
		}
		if !h.ok(ctx, nmcliTool, append([]string{"connection", "modify", c.uuid}, settings...)...) {
			return refusalNetworkFailed
		}
	case backendNetworkd:
		file, ok := h.networkFile(ctx, q.Interface)
		if !ok {
			return refusalNetworkInterface
		}
		kept := h.path(filepath.Join(networkdEtc, file+".d", keptDropIn))
		if len(q.Servers) == 0 {
			if err := os.Remove(kept); err != nil && !os.IsNotExist(err) {
				return refusalNetworkFailed
			}
		} else if !h.writeNetworkd(networkdEtc, file, keptDropIn, dropInFor(q.Servers)) {
			return refusalNetworkFailed
		}
		if os.Remove(h.path(filepath.Join(networkdRun, file+".d", trialDropIn))) != nil || !h.reconfigure(ctx, q.Interface) {
			return refusalNetworkFailed
		}
	default:
		return refusalNetworkUnsupported
	}
	return refusalNone
}

// change carries the operations of the two classes. A change that fails on the
// way is taken back at once.
func (h networkHost) change(op string, q networkRequest) string {
	ctx, cancel := context.WithTimeout(context.Background(), networkTimeout)
	defer cancel()
	switch op {
	case opNetworkDNSSet:
		refusal := h.trial(ctx, q)
		if refusal != refusalNone && refusal != refusalNetworkUnsupported && refusal != refusalNetworkInterface {
			h.revert(ctx, q)
		}
		return refusal
	case opNetworkConfirm:
		return h.confirm(ctx, q)
	case opNetworkRevert:
		return h.revert(ctx, q)
	}
	return refusalNetworkFailed
}
