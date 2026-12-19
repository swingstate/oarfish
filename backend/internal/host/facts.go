package host

import (
	"bytes"
	"errors"
	"io/fs"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/metrics/parse"
	"github.com/swingstate/oarfish/backend/internal/platform/capabilities"
	"github.com/swingstate/oarfish/backend/internal/platform/source"
)

// The words of the facts. Each kind uses a subset; the tests hold the
// answers to it.
const (
	StatePresent      = "present"
	StateAbsent       = "absent"
	StateActive       = "active"
	StateInactive     = "inactive"
	StateInstalled    = "installed"
	StateNotInstalled = "not_installed"
	StateNotLoaded    = "not_loaded"
	StateListening    = "listening"
	StateUnknown      = "unknown"
	StateLoadable     = "loadable" // tun only

	InstallPackage = "package"
	InstallBinary  = "binary"
	InstallSnap    = "snap"
)

// The files and folders the inventory may read, below the root. The read
// recorder test holds every open to this list (and to the entries of the
// software table and the generic tables).
const (
	pathDpkgStatus  = "var/lib/dpkg/status"
	dirNet          = "sys/class/net"
	dirModule       = "sys/module"
	pathFilesystems = "proc/filesystems"
	pathResolvConf  = "etc/resolv.conf"
	pathTCP4        = "proc/net/tcp"
	pathTCP6        = "proc/net/tcp6"
	pathUDP4        = "proc/net/udp"
	pathUDP6        = "proc/net/udp6"
	pathRoute4      = "proc/net/route"
	pathRoute6      = "proc/net/ipv6_route"
	dirSnapBin      = "snap/bin"
)

// Read limits in bytes.
const (
	limitDpkgStatus = 32 << 20 // a server image has a few MiB
	limitSmall      = 4 << 10
	limitNetTable   = 1 << 20
	limitRoutes     = 256 << 10
	maxDirEntries   = 512
)

// ---- units ----------------------------------------------------------------------

// unitDirs are the folders of installed unit files, in systemd's order of
// precedence. A unit that is installed but not loaded is not in the service
// list while its unit-file states are still being read, so a unit the list
// does not name is looked up here before it is called absent.
var unitDirs = []string{"etc/systemd/system", "run/systemd/system", "usr/lib/systemd/system", "lib/systemd/system"}

// notLoaded is services.NotLoaded: the load state of a row that only the list
// of unit files names.
const notLoaded = "not-loaded"

// unitState is the word of one unit: active or inactive when the list names
// it; else inactive when its unit file is installed (masked when the file is a
// link to /dev/null), unknown when that cannot be told, and absent otherwise.
func (r *Reader) unitState(rows map[string]UnitRow, unit string) (state string, row UnitRow) {
	// A row that only the cached list of unit files names is checked against
	// the files below: a removal by hand leaves it behind for a while.
	if row, ok := rows[unit]; ok && row.LoadState != "not-found" && row.LoadState != notLoaded {
		if row.ActiveState == "active" || row.ActiveState == "reloading" {
			return StateActive, row
		}
		// The service list keeps unit-file states for a while; after a
		// removal the mask link says what is true now.
		for _, d := range unitDirs {
			if target, err := fs.ReadLink(r.cfg.FS, d+"/"+unit); err == nil && target == "/dev/null" {
				row.StartMode = "masked"
				break
			}
		}
		return StateInactive, row
	}
	for _, d := range unitDirs {
		p := d + "/" + unit
		if target, err := fs.ReadLink(r.cfg.FS, p); err == nil && target == "/dev/null" {
			return StateInactive, UnitRow{Name: unit, ActiveState: "inactive", StartMode: "masked"}
		}
		switch existence(r.cfg.FS, p) {
		case StatePresent:
			return StateInactive, UnitRow{Name: unit, ActiveState: "inactive"}
		case StateUnknown:
			return StateUnknown, UnitRow{}
		}
	}
	return StateAbsent, UnitRow{}
}

// unitFacts are the units of the software table, one fact per unit.
func (r *Reader) unitFacts() ([]Fact, bool) {
	var names []string
	for _, s := range r.cfg.Table {
		names = append(names, s.Units...)
	}
	if len(names) == 0 {
		return nil, true // nothing to read: the table names no unit
	}
	rows, ok := r.units()
	if !ok {
		return nil, false
	}
	var out []Fact
	for _, u := range names {
		state, row := r.unitState(rows, u)
		f := Fact{Ref: u, State: state}
		if state == StateActive || state == StateInactive {
			f.State, f.Active, f.StartMode = StatePresent, word(row.ActiveState), word(row.StartMode)
		}
		out = append(out, f)
	}
	return out, true
}

// tableUnitFacts are the facts of a generic table of units (firewall
// backends, managers): one fact per entry.
func (r *Reader) tableUnitFacts(table []backendUnit) ([]Fact, bool) {
	rows, ok := r.units()
	if !ok {
		return nil, false
	}
	var out []Fact
	for _, b := range table {
		state, row := r.unitState(rows, b.Unit)
		f := Fact{Ref: b.Ref, State: state}
		if state == StateActive || state == StateInactive {
			f.Active, f.StartMode = word(row.ActiveState), word(row.StartMode)
		}
		out = append(out, f)
	}
	return out, true
}

// networkBackendFacts: the unit facts and whether the configuration exists.
// More than one active backend is reported as such: each has its fact.
func (r *Reader) networkBackendFacts() ([]Fact, bool) {
	rows, ok := r.units()
	if !ok {
		return nil, false
	}
	var out []Fact
	for _, b := range networkBackends {
		f := Fact{Ref: b.Ref, State: StateAbsent}
		if b.Unit != "" {
			state, row := r.unitState(rows, b.Unit)
			f.State = state
			if state == StateActive || state == StateInactive {
				f.Active, f.StartMode = word(row.ActiveState), word(row.StartMode)
			}
		}
		if b.Config != "" {
			f.Config = existence(r.cfg.FS, b.Config)
			if b.Unit == "" && f.Config == StatePresent {
				f.State = StatePresent
			}
		}
		out = append(out, f)
	}
	return out, true
}

// containerEngineFacts: the entries of the software table of the domain
// containers, from their units and the existence of their binaries and
// sockets. A socket is never opened.
func (r *Reader) containerEngineFacts() ([]Fact, bool) {
	var engines []Software
	for _, s := range r.cfg.Table {
		if s.Domain == DomainContainers {
			engines = append(engines, s)
		}
	}
	if len(engines) == 0 {
		return nil, true
	}
	rows, ok := r.units()
	if !ok {
		return nil, false
	}
	var out []Fact
	for _, s := range engines {
		f := Fact{Ref: s.Ref, State: StateAbsent}
		for _, u := range s.Units {
			if state, row := r.unitState(rows, u); state == StateActive || state == StateInactive {
				f.State, f.Active, f.StartMode = StatePresent, word(row.ActiveState), word(row.StartMode)
				break
			}
		}
		for _, p := range s.Binaries {
			if isRegular(r.cfg.FS, p) {
				f.State, f.Install = StatePresent, InstallBinary
				break
			}
		}
		for _, p := range s.Sockets {
			if existence(r.cfg.FS, strings.TrimPrefix(p, "/")) == StatePresent {
				f.State = StatePresent
				break
			}
		}
		out = append(out, f)
	}
	return out, true
}

// ---- packages -------------------------------------------------------------------

// packageFacts: per software ref, installed as a package (with its version), as
// a binary or as a snap, else not installed. The package database is read
// only when the table names a package. Its absence (no dpkg) makes the kind
// unknown: unknown is not absent.
func (r *Reader) packageFacts() ([]Fact, bool) {
	want := map[string]bool{}
	for _, s := range r.cfg.Table {
		for _, p := range s.Packages {
			want[p] = true
		}
	}
	installed := map[string]string{}
	if len(want) > 0 {
		var ok bool
		if installed, ok = scanDpkgStatus(r.cfg.FS, want); !ok {
			return nil, false
		}
	}
	var out []Fact
	for _, s := range r.cfg.Table {
		if len(s.Packages)+len(s.Binaries)+len(s.Snaps) == 0 {
			continue
		}
		f := Fact{Ref: s.Ref, State: StateNotInstalled}
		for _, p := range s.Packages {
			if v, ok := installed[p]; ok {
				f.State, f.Install, f.Version = StateInstalled, InstallPackage, v
				break
			}
		}
		if f.State == StateNotInstalled {
			for _, p := range s.Binaries {
				if isRegular(r.cfg.FS, p) {
					f.State, f.Install = StateInstalled, InstallBinary
					break
				}
			}
		}
		if f.State == StateNotInstalled {
			for _, n := range s.Snaps {
				if existence(r.cfg.FS, dirSnapBin+"/"+n) == StatePresent {
					f.State, f.Install = StateInstalled, InstallSnap
					break
				}
			}
		}
		out = append(out, f)
	}
	return out, true
}

var versionPattern = regexp.MustCompile(`^[A-Za-z0-9.+~:-]{1,64}$`)

// scanDpkgStatus reads the package database's status file and returns, for
// the wanted names only, the version of every package whose status is
// "install ok installed". A version of other characters is left out. ok is
// false when the file cannot be read or is larger than its limit.
func scanDpkgStatus(fsys fs.FS, want map[string]bool) (map[string]string, bool) {
	data, err := source.ReadFile(fsys, pathDpkgStatus, limitDpkgStatus)
	if err != nil {
		return nil, false
	}
	return parseDpkgStatus(data, want), true
}

// parseDpkgStatus is the parser of scanDpkgStatus (a fuzz target).
func parseDpkgStatus(data []byte, want map[string]bool) map[string]string {
	out := map[string]string{}
	var name, status, version string
	flush := func() {
		if want[name] && status == "install ok installed" {
			if versionPattern.MatchString(version) {
				out[name] = version
			} else {
				out[name] = ""
			}
		}
		name, status, version = "", "", ""
	}
	for len(data) > 0 {
		line, rest, _ := bytes.Cut(data, []byte("\n"))
		data = rest
		if len(bytes.TrimSpace(line)) == 0 {
			flush()
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			continue // a continuation line
		}
		k, v, ok := bytes.Cut(line, []byte(":"))
		if !ok {
			continue
		}
		val := string(bytes.TrimSpace(v))
		switch string(k) {
		case "Package":
			name = val
		case "Status":
			status = val
		case "Version":
			version = val
		}
	}
	flush()
	return out
}

// ---- interfaces and kernel features ----------------------------------------------------

// The interface kinds beyond those of the dashboard (C18).
const (
	IfWireguard = "wireguard"
	IfTun       = "tun"
	IfBridge    = "bridge"
	IfVeth      = "veth"
	IfVLAN      = "vlan"
)

// interfaceFacts lists the virtual interfaces by kind, from sysfs: the device
// type in uevent, a tun_flags entry for tun, the bridge folder. An interface
// of another kind (ethernet, wifi, loopback) is not a fact here. The hardware
// address is never read.
func interfaceFacts(fsys fs.FS) ([]Fact, bool) {
	entries, err := fs.ReadDir(fsys, dirNet)
	if err != nil {
		return nil, false
	}
	if len(entries) > maxDirEntries {
		entries = entries[:maxDirEntries]
	}
	var out []Fact
	for _, e := range entries {
		name := e.Name()
		if !ifaceName(name) || name == "lo" {
			continue
		}
		if kind := interfaceKind(fsys, dirNet+"/"+name); kind != "" {
			out = append(out, Fact{Ref: name, State: kind})
		}
	}
	return out, true
}

func interfaceKind(fsys fs.FS, base string) string {
	if source.Exists(fsys, base+"/tun_flags") {
		return IfTun
	}
	if source.IsDir(fsys, base+"/bridge") {
		return IfBridge
	}
	if data, err := source.ReadFile(fsys, base+"/uevent", limitSmall); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			switch strings.TrimSpace(l) {
			case "DEVTYPE=wireguard":
				return IfWireguard
			case "DEVTYPE=vlan":
				return IfVLAN
			case "DEVTYPE=bridge":
				return IfBridge
			}
		}
	}
	// A veth pair has no device type and no device; its name is the
	// kernel's default (vethXXXX) or the one a container engine gives it.
	if strings.HasPrefix(path.Base(base), "veth") && !source.Exists(fsys, base+"/device") {
		return IfVeth
	}
	return ""
}

// kernelFeatures: the features H2 names, each from sysfs or procfs, never
// /dev. A module that is not loaded is not_loaded: it may still load on
// demand. tun has the four words of the detection (ADR 0016 T6): present,
// loadable, absent, unknown.
var kernelFeatures = []struct{ ref, module string }{
	{"tun", "tun"}, {"wireguard", "wireguard"}, {"bridge", "bridge"}, {"nf_tables", "nf_tables"}, {"overlay", "overlay"},
}

func kernelFeatureFacts(fsys fs.FS) ([]Fact, bool) {
	if !source.IsDir(fsys, dirModule) {
		return nil, false
	}
	filesystems, fsErr := source.ReadFile(fsys, pathFilesystems, 64<<10)
	var out []Fact
	for _, k := range kernelFeatures {
		f := Fact{Ref: k.ref, State: StateNotLoaded}
		switch {
		case k.ref == "tun":
			f.State = capabilities.TunState(fsys) // the same words as the detection
		case source.IsDir(fsys, dirModule+"/"+k.module):
			f.State = StatePresent
		case k.ref == "overlay":
			if fsErr != nil {
				f.State = StateUnknown
			} else if hasFilesystem(filesystems, "overlay") {
				f.State = StatePresent
			}
		}
		out = append(out, f)
	}
	return out, true
}

func hasFilesystem(data []byte, name string) bool {
	for _, l := range strings.Split(string(data), "\n") {
		f := strings.Fields(l)
		if len(f) > 0 && f[len(f)-1] == name {
			return true
		}
	}
	return false
}

// ---- resolver -----------------------------------------------------------------------

// The owners of name resolution.
const (
	ResolverSystemdResolved = "systemd_resolved"
	ResolverNetworkManager  = "network_manager"
	ResolverResolvconf      = "resolvconf"
	ResolverPlainFile       = "plain_file"
	ResolverOther           = "other"
	ResolverMissing         = "missing"
)

// resolverFacts: one fact, who owns /etc/resolv.conf, from the target of its
// link; a plain file is plain_file, or systemd_resolved when every server is
// a loopback stub (ADR 0008 N0). No server address is in the answer.
func resolverFacts(fsys fs.FS) ([]Fact, bool) {
	f := Fact{Ref: "resolv_conf"}
	target, err := fs.ReadLink(fsys, pathResolvConf)
	switch {
	case err == nil:
		switch {
		case strings.Contains(target, "/systemd/resolve/"):
			f.State = ResolverSystemdResolved
		case strings.Contains(target, "/NetworkManager/"):
			f.State = ResolverNetworkManager
		case strings.Contains(target, "/resolvconf/"):
			f.State = ResolverResolvconf
		default:
			f.State = ResolverOther
		}
	case errors.Is(err, fs.ErrNotExist):
		f.State = ResolverMissing
	default:
		// Not a link (or the FS cannot say): read it as a file.
		data, rerr := source.ReadFile(fsys, pathResolvConf, limitSmall*16)
		if rerr != nil {
			return nil, false
		}
		f.State = ResolverPlainFile
		servers := parse.ParseResolvConf(data)
		if len(servers) > 0 && !slices.ContainsFunc(servers, func(a netip.Addr) bool { return !a.IsLoopback() }) {
			f.State = ResolverSystemdResolved
		}
	}
	return []Fact{f}, true
}

// ---- routes ----------------------------------------------------------------------------

// routeFacts: the default routes of both families (the existing read of ADR
// 0008 N0). Rules and tables beyond the main one are a root read, not built.
func routeFacts(fsys fs.FS) ([]Fact, bool) {
	var out []Fact
	for _, r := range []struct {
		ref, file string
		parse     func([]byte) (parse.DefaultRoute, bool)
	}{{"default_ipv4", pathRoute4, parse.ParseDefaultRoute4}, {"default_ipv6", pathRoute6, parse.ParseDefaultRoute6}} {
		f := Fact{Ref: r.ref, State: StateAbsent}
		data, err := source.ReadFile(fsys, r.file, limitRoutes)
		if err != nil {
			f.State = StateUnknown
		} else if d, ok := r.parse(data); ok {
			f.State, f.Interface = StatePresent, d.Iface
		}
		out = append(out, f)
	}
	return out, true
}

// ---- helpers ---------------------------------------------------------------------------

// existence is present or absent for a path below the root; a path that
// cannot be checked for another reason is unknown.
func existence(fsys fs.FS, name string) string {
	_, err := fs.Stat(fsys, name)
	switch {
	case err == nil:
		return StatePresent
	case errors.Is(err, fs.ErrNotExist):
		return StateAbsent
	}
	return StateUnknown
}

func isRegular(fsys fs.FS, abs string) bool {
	info, err := fs.Stat(fsys, strings.TrimPrefix(abs, "/"))
	return err == nil && info.Mode().IsRegular()
}

var wordPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// word keeps a systemd word of the list when it has the form of one.
func word(s string) string {
	if wordPattern.MatchString(s) {
		return s
	}
	return ""
}

// ifaceName is the form of a kernel interface name (as metrics/parse).
func ifaceName(s string) bool {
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
