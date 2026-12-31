package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

// The root side of the plugin system (ADR 0015 P1, P4, P6; G8.2). The broker
// knows the plugins of a compiled-in table and keeps, per installed plugin, a
// registry file that says whether it is active and which capabilities the
// person granted. A request made for a plugin names it in the member plugin;
// the core is the only caller (ADR 0015 P4, open question 02). Nothing of a
// plugin, its manifest or its process is read here: the table is code, the
// registry is written by these operations only.
const (
	opPluginList       = "plugin.list"
	opPluginInstall    = "plugin.install"
	opPluginGrant      = "plugin.grant"
	opPluginRevoke     = "plugin.revoke"
	opPluginActivate   = "plugin.activate"
	opPluginDeactivate = "plugin.deactivate"
	opPluginRemove     = "plugin.remove"
	opPluginPurge      = "plugin.purge"
	opPluginRun        = "plugin.run"
	opPluginStop       = "plugin.stop"
	opPluginStopAll    = "plugin.stop_all"

	// pluginIDContainers is the id of the containers plugin of the table
	// (G10.1, ADR 0019); publishing hooks its deactivation and removal.
	pluginIDContainers = "containers"

	// pluginIDPublish is the id of the publish plugin of the table (ADR 0030
	// V1, PUB2); its deactivation, removal and purge switch publishing off
	// first (V11).
	pluginIDPublish = "publish"

	// noPluginsPath is the emergency switch (ADR 0015 P6, open question 06).
	// While it exists every plugin operation except plugin.stop_all is
	// plugins_disabled. The installer never makes it.
	noPluginsPath = "/etc/oarfish/no-plugins"

	pluginsDirName  = "plugins" // below the state directory: <id>.json, root 0600, folder root 0700
	registrySchema  = 1
	maxRegistrySize = 4 << 10
	maxCapabilities = 16
	maxCapabilityID = 96

	// The program of a plugin (D-C121 item 03, D1a): the oarfish binary with a
	// fixed argument that selects the plugin mode. The mode itself is G8.3's.
	oarfishProgram = "/opt/oarfish/current/oarfish"
	pluginMode     = "plugin"

	// The core's socket for a plugin (ADR 0015 P1, K1 of A2): systemd connects
	// to it and hands the plugin the stream as descriptor 3, named core.
	pluginSocketDir = "/run/oarfish/plugins"

	// purgeProgram empties a plugin's state directory inside the plugin's own
	// sandbox and identity (plugin.purge): the broker itself may not write
	// there, and root without capabilities may not enter a directory of the
	// dynamic user.
	purgeProgram = "/usr/bin/find"

	pluginRunMax      = 6                // plugin.run per rate window (ADR 0015 P4: rate-limited)
	pluginRunDeadline = 20 * time.Second // one systemd-run call
)

// The sandbox profiles (ADR 0015 P1). egress is compiled and tested, and no
// plugin of the table has it before G11 (finding 2 of A2 is an owner
// decision).
const (
	sandboxNone   = "none"
	sandboxEgress = "egress"
)

// pluginDef is one entry of the compiled-in plugin table: the id, the ceiling
// (every capability the broker will ever accept for it), the sandbox profile
// and the platforms. testdata/plugin-table.json is its readable form; a test
// in backend/internal/plugin compares that file with the vocabulary and the
// plugin's manifest (TestBrokerTableEqualsManifest), because the broker
// imports no package of this module.
type pluginDef struct {
	ID         string   `json:"id"`
	Ceiling    []string `json:"ceiling"`
	Sandbox    string   `json:"sandbox"`
	Arch       []string `json:"arch"`
	OSAdapters []string `json:"os_adapters"`
	Boards     []string `json:"boards"`
	// LinkHosts are the hosts a link_external of this plugin may name.
	LinkHosts []string `json:"link_hosts"`
}

// pluginTable is the table: the example plugin probe (G8) and Tailscale
// (G9.1). The ceiling of tailscale holds what this build can do and no more.
var pluginTable = []pluginDef{
	{
		ID:         "probe",
		Ceiling:    []string{"system.read"},
		Sandbox:    sandboxNone,
		Arch:       []string{"arm64"},
		OSAdapters: []string{"raspberry_pi_os", "ubuntu", "debian_family"},
		Boards:     []string{"*"},
	},
	{
		ID:      "tailscale",
		Ceiling: []string{"host.read:network", capTailscaleRead, capTailscaleControl, capPackageInstall, capPackageRemove},
		Sandbox: sandboxNone,
		Arch:    []string{"arm64"},
		// The one host of the vendor's login address (ADR 0016 T3).
		LinkHosts: []string{"login.tailscale.com"},
		// The manifest says Raspberry Pi OS and Ubuntu. os-release does not
		// tell the first from Debian (adapterMatches): the core's detection is
		// the finer check.
		OSAdapters: []string{"raspberry_pi_os", "ubuntu", "debian_family"},
		Boards:     []string{"*"},
	},
	{
		// The containers plugin (G10.1, ADR 0019). The ceiling holds what this
		// build can do: the installation and removal of Podman.
		ID:         pluginIDContainers,
		Ceiling:    []string{"host.read:containers", capPackageInstallPodman, capPackageRemovePodman, capContainerRead, capContainerControl, capContainerDeploy, capContainerCreate, capRegistries},
		Sandbox:    sandboxNone,
		Arch:       []string{"arm64"},
		OSAdapters: []string{"raspberry_pi_os", "ubuntu", "debian_family"},
		Boards:     []string{"*"},
	},
	{
		// The publish plugin (ADR 0030 V1, V7; PUB2): the one capability of
		// publishing. Its page is the core's own, like the page Apps
		// (D-C189); the plugin process answers the compact views.
		ID:         pluginIDPublish,
		Ceiling:    []string{capPublishManage},
		Sandbox:    sandboxNone,
		Arch:       []string{"arm64"},
		OSAdapters: []string{"raspberry_pi_os", "ubuntu", "debian_family"},
		Boards:     []string{"*"},
	},
	{
		// The backup plugin (ADR 0022): it contributes a page and the right to
		// ask for an encrypted file of the settings.
		ID:         "backup",
		Ceiling:    []string{capBackupCreate, capFilesShares}, // a restore adds shares (ADR 0022)
		Sandbox:    sandboxNone,
		Arch:       []string{"arm64"},
		OSAdapters: []string{"raspberry_pi_os", "ubuntu", "debian_family"},
		Boards:     []string{"*"},
	},
	{
		// The Files plugin (ADR 0017 A4): the switch for every operation of
		// Files and of the network shares.
		ID:         pluginFiles,
		Ceiling:    []string{capFilesRead, capFilesWrite, capFilesShares},
		Sandbox:    sandboxNone,
		Arch:       []string{"arm64"},
		OSAdapters: []string{"raspberry_pi_os", "ubuntu", "debian_family"},
		Boards:     []string{"*"},
	},
}

func pluginByID(id string) (pluginDef, bool) {
	for _, p := range pluginTable {
		if p.ID == id {
			return p, true
		}
	}
	return pluginDef{}, false
}

// validPluginForm is the form of a plugin id (the manifest's rule, ADR 0015
// P3): 2 to 32 of lower case letters, digits and hyphens, starting with a
// letter. A dot is reserved for external ids (P11) and never accepted here.
func validPluginForm(s string) bool {
	if len(s) < 2 || len(s) > 32 || s[0] < 'a' || s[0] > 'z' || s[len(s)-1] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// validCapabilityForm is the form of a capability id: a dotted name of lower
// case letters and underscores, optionally ":" and a parameter of the
// characters a unit name, a ref or a domain uses. Whether the id exists is the
// ceiling's question, never the form's.
func validCapabilityForm(s string) bool {
	if len(s) < 3 || len(s) > maxCapabilityID {
		return false
	}
	base, param, hasParam := strings.Cut(s, ":")
	if base == "" || base[0] == '.' || base[len(base)-1] == '.' || strings.Contains(base, "..") {
		return false
	}
	for i := 0; i < len(base); i++ {
		if c := base[i]; !(c >= 'a' && c <= 'z' || c == '.' || c == '_') {
			return false
		}
	}
	if !hasParam {
		return true
	}
	if param == "" {
		return false
	}
	for i := 0; i < len(param); i++ {
		if c := param[i]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.@:", c) >= 0) {
			return false
		}
	}
	return true
}

// decodeCapabilities is the strict form of the member capabilities: a JSON
// array of at most maxCapabilities strings, each of the capability form, none
// twice and none null. An empty list is allowed (a plugin that needs none).
func decodeCapabilities(raw json.RawMessage) ([]string, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('[') {
		return nil, false
	}
	out := []string{}
	for dec.More() {
		t, err := dec.Token()
		s, ok := t.(string)
		if err != nil || !ok || !validCapabilityForm(s) || slices.Contains(out, s) || len(out) == maxCapabilities {
			return nil, false
		}
		out = append(out, s)
	}
	if t, err := dec.Token(); err != nil || t != json.Delim(']') {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	return out, true
}

// ---- one capability per operation (D-C87 item 12, specification 10.2) --------

// capabilityOf is the one capability an operation needs. A parameterised
// capability carries its parameter from the request (service.control:<unit>).
// The capabilities of the core's own operations are never granted to a plugin
// (ADR 0015 P4, "Never for a plugin"); TestEveryOperationHasOneCapability keeps
// this table and the member sets equal.
func capabilityOf(r request) string {
	switch {
	case isServiceOp(r.Op):
		return "service.control:" + r.Unit
	case isPowerOp(r.Op):
		return "system.power"
	case isAdminOp(r.Op):
		return "admin.mode"
	case isFilesOp(r.Op):
		return capFilesRead
	case isFilesWriteOp(r.Op):
		return capFilesWrite
	case isShareOp(r.Op):
		return capFilesShares
	}
	switch r.Op {
	case opStatus, opWorkerProbe, opHostLedger, opPluginList:
		return "system.read"
	case opHostProbe:
		return "host.diagnostic"
	case opPluginRun, opPluginStop, opPluginStopAll:
		return "plugin.run"
	case opTailscaleStatus, opTailscaleUse:
		// The use is confirmed in order to read: it grants no more than that.
		return capTailscaleRead
	case opTailscaleLogin, opTailscaleUp, opTailscaleDown, opTailscaleLogout, opTailscaleAdopt, opTailscaleShieldsDown, opTailscaleShieldsUp:
		return capTailscaleControl
	case opTailscalePlan, opTailscaleInstall:
		return capPackageInstall
	case opTailscaleRemove, opTailscalePurge:
		return capPackageRemove
	case opEnginePlan, opEngineInstall, opMemorySwitch:
		return "package.install:" + r.Engine
	case opEngineRemove:
		return "package.remove:" + r.Engine
	case opOperationStatus:
		return "system.read"
	case opPublishStatus, opPublishSetup, opPublishAdd, opPublishChange, opPublishRemove, opPublishOff, opPublishOn, opPublishUnlock, opPublishUpdate, opPublishSecond, opPublishSecondConfirm:
		// ADR 0030 V7: the capability of publishing. The plugin that holds
		// it comes with PUB2; until then checkForPlugin refuses.
		return capPublishManage
	}
	return "plugin.manage" // install, grant, revoke, activate, deactivate, remove, purge
}

// pluginOnly are the capabilities whose operations exist only for a plugin
// (ADR 0015 P4): an operation that needs one is refused without the member
// plugin. service.control:<unit> without plugin stays the core's own
// operation. No operation needs one of the two yet (G9.2). The operations of
// tailscale.read require the member plugin in their member set.
var pluginOnly = []string{"package.install", "package.remove"}

func isPluginOnly(capability string) bool {
	base, _, _ := strings.Cut(capability, ":")
	return slices.Contains(pluginOnly, base)
}

// ---- the emergency switch (ADR 0015 P6) ------------------------------------

// pluginsDisabled reports whether the emergency switch is present. Only "does
// not exist" means absent: an error of any other kind (a permission error, a
// file where a folder should be) counts as present, so that a broken switch
// never turns plugins on.
func (b *broker) pluginsDisabled() bool {
	_, err := os.Lstat(b.o.noPluginsPath)
	return !errors.Is(err, os.ErrNotExist)
}

// ---- platform (ADR 0015 P4: board and OS allow it) -------------------------

// platformFacts are what the broker knows of this device for the platform
// check: the architecture of its own binary and the ids of os-release. The
// board is not read: every plugin of the table allows every board ("*"), and
// a table entry that names a board is refused by TestPluginTableForm until a
// step adds the read.
type platformFacts struct {
	Arch   string
	ID     string
	IDLike []string
}

// productionPlatform reads the os-release file (at most 4 KiB, the keys ID
// and ID_LIKE only). A missing or unreadable file gives no ids, so no adapter
// matches and the check fails closed.
func productionPlatform() platformFacts {
	return readPlatform(osReleasePaths)
}

// osReleasePaths are the places of os-release in the order of its
// specification: /etc/os-release, which is a link to /usr/lib/os-release on
// Debian, Raspberry Pi OS and Ubuntu, and then /usr/lib/os-release itself.
var osReleasePaths = []string{"/etc/os-release", "/usr/lib/os-release"}

// readPlatform reads the first os-release file of paths that can be read.
// Unlike the broker's own files, os-release is followed through a link: the
// link is the distribution's, below root-owned directories, and the file is
// read as data only (two keys, bounded).
func readPlatform(paths []string) platformFacts {
	f := platformFacts{Arch: runtime.GOARCH}
	var data []byte
	for _, p := range paths {
		d, err := readSystemFile(p, 4<<10)
		if err == nil {
			data = d
			break
		}
	}
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch k {
		case "ID":
			f.ID = v
		case "ID_LIKE":
			f.IDLike = strings.Fields(v)
		}
	}
	return f
}

// readSystemFile reads a regular file of at most max bytes, following links.
func readSystemFile(path string, max int64) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > max {
		return nil, errRegistry
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errRegistry
	}
	return data, nil
}

// adapterMatches maps the OS adapters of the table to os-release ids. It is
// coarser than the detection of the core (ADR 0007), which tells Raspberry Pi
// OS from Debian by more than os-release: here an os-release of Debian
// matches both raspberry_pi_os and debian_family, and an entry that lists
// only one of the two is refused by TestPluginTableForm.
func adapterMatches(adapter string, f platformFacts) bool {
	ids := append([]string{f.ID}, f.IDLike...)
	switch adapter {
	case "ubuntu":
		return f.ID == "ubuntu"
	case "raspberry_pi_os":
		return f.ID == "raspbian" || f.ID == "debian"
	case "debian_family":
		return slices.Contains(ids, "debian") || f.ID == "raspbian"
	}
	return false
}

func (b *broker) platformAllows(p pluginDef) bool {
	f := b.o.platform()
	if !slices.Contains(p.Arch, f.Arch) {
		return false
	}
	for _, a := range p.OSAdapters {
		if adapterMatches(a, f) {
			return true
		}
	}
	return false
}

// readSmallFile reads a regular file of at most max bytes without following a
// link at the last element.
func readSmallFile(path string, max int64) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > max {
		return nil, errRegistry
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errRegistry
	}
	return data, nil
}

// ---- the registry -------------------------------------------------------------

// registryEntry is /var/lib/oarfish-broker/plugins/<id>.json. It holds no
// secret, no host name, no user name and no address: an id of the table, a
// flag, capability ids, a time and a correlation id.
type registryEntry struct {
	Schema  int      `json:"schema"`
	ID      string   `json:"id"`
	Active  bool     `json:"active"`
	Granted []string `json:"granted"`
	Changed string   `json:"changed"`
	CID     string   `json:"cid"`
}

var registryKeys = []string{"schema", "id", "active", "granted", "changed", "cid"}

// errRegistry is a registry file that exists and cannot be used: too large,
// not regular, not the strict form, or of a schema this broker does not know
// (also a newer one). It is never reset silently: the operation is internal
// and the file stays as it is for the person or a later broker.
var errRegistry = errors.New("registry entry not usable")

func (b *broker) pluginsDir() string { return filepath.Join(b.o.stateDir, pluginsDirName) }

func (b *broker) registryPath(id string) string {
	return filepath.Join(b.pluginsDir(), id+".json")
}

// decodeRegistry is the strict decoder of a registry entry for id.
func decodeRegistry(data []byte, id string) (registryEntry, error) {
	if len(data) > maxRegistrySize {
		return registryEntry{}, errRegistry
	}
	m, err := strictMembers(data, registryKeys)
	if err != nil || len(m) != len(registryKeys) {
		return registryEntry{}, errRegistry
	}
	if string(bytes.TrimSpace(m["schema"])) != "1" {
		return registryEntry{}, errRegistry // another schema, also a newer one: refused, not reset
	}
	e := registryEntry{Schema: registrySchema}
	for _, f := range []struct {
		key string
		dst *string
	}{{"id", &e.ID}, {"changed", &e.Changed}, {"cid", &e.CID}} {
		var s *string
		if json.Unmarshal(m[f.key], &s) != nil || s == nil {
			return registryEntry{}, errRegistry
		}
		*f.dst = *s
	}
	var active *bool
	if json.Unmarshal(m["active"], &active) != nil || active == nil {
		return registryEntry{}, errRegistry
	}
	e.Active = *active
	caps, ok := decodeCapabilities(m["granted"])
	if !ok {
		return registryEntry{}, errRegistry
	}
	e.Granted = caps
	if e.ID != id || !validCorrelationID(e.CID) {
		return registryEntry{}, errRegistry
	}
	if _, err := time.Parse(time.RFC3339, e.Changed); err != nil {
		return registryEntry{}, errRegistry
	}
	return e, nil
}

// readRegistry reads the entry of id. found is false when there is none.
func (b *broker) readRegistry(id string) (e registryEntry, found bool, err error) {
	data, err := readSmallFile(b.registryPath(id), maxRegistrySize)
	if errors.Is(err, os.ErrNotExist) {
		return registryEntry{}, false, nil
	}
	if err != nil {
		return registryEntry{}, true, errRegistry
	}
	e, err = decodeRegistry(data, id)
	if err != nil {
		return registryEntry{}, true, err
	}
	return e, true, nil
}

// writeRegistry writes the entry atomically (writeAtomic in registry.go).
func (b *broker) writeRegistry(e registryEntry) error {
	if err := ensurePrivateDir(b.pluginsDir()); err != nil {
		return err
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return writeAtomic(b.pluginsDir(), e.ID+".json", append(data, '\n'), true)
}

// ---- the check of P4 -----------------------------------------------------------

// checkForPlugin is the check of ADR 0015 P4 for an operation that a request
// makes for a plugin, in this order: the peer is the core (done by the policy
// before), the emergency switch is absent, the plugin is in the table, the
// registry says installed and active and the capability granted, the
// capability is within the ceiling, the platform allows it, the host
// preflight, and last the proof of ADR 0014 S3 (proof is the grant check of
// the operation, or "" for none). The first check that fails answers.
func (b *broker) checkForPlugin(req request, capability string, preflight func() code, proof func() code) code {
	if b.pluginsDisabled() {
		return codePluginsDisabled
	}
	p, ok := pluginByID(req.Plugin)
	if !ok {
		return codePluginUnknown
	}
	e, found, err := b.readRegistry(p.ID)
	switch {
	case err != nil:
		return codeInternal
	case !found || !e.Active:
		return codePluginInactive
	case !slices.Contains(e.Granted, capability):
		return codeCapabilityNotGranted
	}
	if !slices.Contains(p.Ceiling, capability) {
		return codeCapabilityNotGranted // granted once, but the ceiling of this broker no longer has it
	}
	if !b.platformAllows(p) {
		return codePlatformNotAllowed
	}
	if preflight != nil {
		if c := preflight(); c != "" {
			return c
		}
	}
	if proof != nil {
		return proof()
	}
	return ""
}

// checkFiles is the check of P4 for an operation of Files or of the network
// shares (ADR 0017 A4). They always run for a plugin: a request that names none
// is made for the plugin Files. A service of the release before sends none, and
// it runs again when an update is rolled back after the component set changed.
// The proof is not part of it: the operations check the grant themselves.
func (b *broker) checkFiles(req request) code {
	if req.Plugin == "" {
		req.Plugin = pluginFiles
	}
	return b.checkForPlugin(req, capabilityOf(req), nil, nil)
}

// ---- the operations ---------------------------------------------------------------

// pluginState is one entry of the answer of plugin.list.
type pluginState struct {
	ID        string   `json:"id"`
	Installed bool     `json:"installed"`
	Active    bool     `json:"active"`
	Granted   []string `json:"granted"`
	Sandbox   string   `json:"sandbox"`
	// LinkHosts is in the answer for an installed plugin only. A core of the
	// release before refuses a list with a member it does not know, and that
	// core runs again when an update is rolled back after the component set
	// has changed; then no plugin of this list is installed yet (ADR 0010).
	LinkHosts []string `json:"link_hosts,omitempty"`
}

// pluginOp runs one operation of the plugin system. The order: the policy
// (the peer is the core), the emergency switch (plugin.stop_all passes it),
// the plugin in the table, the platform where the operation starts or
// enables something, the capabilities against the ceiling, the proof, then the
// operation. The registry is read after the proof only where the answer
// depends on it.
func (b *broker) pluginOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	if req.Op == opPluginStopAll {
		return b.pluginStopAll()
	}
	if b.pluginsDisabled() {
		return answer{Code: codePluginsDisabled}
	}
	if req.Op == opPluginList {
		return b.pluginList()
	}
	p, ok := pluginByID(req.Plugin)
	if !ok {
		return answer{Code: codePluginUnknown}
	}
	switch req.Op {
	case opPluginInstall, opPluginActivate, opPluginRun:
		if !b.platformAllows(p) {
			return answer{Code: codePlatformNotAllowed}
		}
	}
	switch req.Op {
	case opPluginInstall, opPluginGrant:
		for _, cap := range req.Capabilities {
			if !slices.Contains(p.Ceiling, cap) {
				return answer{Code: codeCapabilityNotGranted}
			}
		}
	}
	if o, _ := lookupOp(req.Op); o.Proof == proofAdmin {
		if c := b.requireGrant(req); c != "" {
			return answer{Code: c}
		}
	}
	b.pluginMu.Lock()
	defer b.pluginMu.Unlock()
	switch req.Op {
	case opPluginRun:
		return b.pluginRun(req, p)
	case opPluginStop:
		return b.stopPlugin(p.ID)
	}
	e, found, err := b.readRegistry(p.ID)
	if err != nil {
		return answer{Code: codeInternal}
	}
	now := b.now().UTC().Format(time.RFC3339)
	switch req.Op {
	case opPluginInstall:
		if found {
			return answer{Code: codeAlreadyInState}
		}
		e = registryEntry{Schema: registrySchema, ID: p.ID, Active: false, Granted: slices.Clone(req.Capabilities)}
	case opPluginGrant, opPluginRevoke, opPluginActivate, opPluginDeactivate:
		if !found {
			return answer{Code: codePluginInactive}
		}
		changed := false
		switch req.Op {
		case opPluginGrant:
			for _, cap := range req.Capabilities {
				if !slices.Contains(e.Granted, cap) {
					e.Granted, changed = append(e.Granted, cap), true
				}
			}
		case opPluginRevoke:
			before := len(e.Granted)
			e.Granted = slices.DeleteFunc(e.Granted, func(g string) bool { return slices.Contains(req.Capabilities, g) })
			changed = len(e.Granted) != before
		case opPluginActivate:
			changed, e.Active = !e.Active, true
		case opPluginDeactivate:
			changed, e.Active = e.Active, false
		}
		if req.Op == opPluginDeactivate {
			// Deactivating stops the plugin process and no system service (P6).
			// Deactivating the containers plugin switches publishing off first
			// (ADR 0030 V11, review PUB1 blocker 6): its two containers must
			// not outlive the plugin that manages their engine. Deactivating
			// the publish plugin itself does the same (PUB2, V11): publishing
			// is open to the internet and must not outlive its plugin.
			if p.ID == pluginIDContainers || p.ID == pluginIDPublish {
				if a := b.publishOffIfSetUp(); a.Code != codeSuccess {
					return a
				}
			}
			if a := b.stopPlugin(p.ID); a.Code != codeSuccess && a.Code != codeAlreadyInState {
				return a
			}
		}
		if !changed {
			return answer{Code: codeAlreadyInState}
		}
	case opPluginRemove, opPluginPurge:
		// Removing the containers plugin or the publish plugin switches
		// publishing off first (ADR 0030 V11, review PUB1 blocker 6, PUB2),
		// and blocks the removal when that fails: the two containers must
		// not outlive their engine or their plugin.
		if p.ID == pluginIDContainers || p.ID == pluginIDPublish {
			if a := b.publishOffIfSetUp(); a.Code != codeSuccess {
				return a
			}
		}
		if a := b.stopPlugin(p.ID); a.Code != codeSuccess && a.Code != codeAlreadyInState {
			return a
		}
		if err := b.endUses(p.ID); err != nil {
			return answer{Code: codeInternal}
		}
		if found {
			if err := removeFile(b.pluginsDir(), p.ID+".json"); err != nil {
				return answer{Code: codeInternal}
			}
		}
		if req.Op == opPluginPurge {
			return b.purgeState(p)
		}
		if !found {
			return answer{Code: codeAlreadyInState}
		}
		return answer{Code: codeSuccess}
	}
	e.Changed, e.CID = now, req.CorrelationID
	if err := b.writeRegistry(e); err != nil {
		return answer{Code: codeInternal}
	}
	return answer{Code: codeSuccess}
}

// pluginList answers one entry per plugin of the table. A registry file that
// cannot be used makes the whole answer internal: a list that leaves one out
// would say "not installed" about it.
func (b *broker) pluginList() answer {
	out := make([]pluginState, 0, len(pluginTable))
	for _, p := range pluginTable {
		e, found, err := b.readRegistry(p.ID)
		if err != nil {
			return answer{Code: codeInternal}
		}
		s := pluginState{ID: p.ID, Installed: found, Active: found && e.Active, Granted: []string{}, Sandbox: p.Sandbox}
		if found {
			s.Granted, s.LinkHosts = e.Granted, p.LinkHosts
		}
		out = append(out, s)
	}
	return answer{Code: codeSuccess, Plugins: out}
}

// pluginUnit is the unit name of a plugin of the table.
func pluginUnit(id string) string { return "oarfish-plugin-" + id + ".service" }

// pluginRun starts the plugin: installed and active in the registry, the
// switch absent (checked before), its own rate window, not running already.
func (b *broker) pluginRun(req request, p pluginDef) answer {
	e, found, err := b.readRegistry(p.ID)
	switch {
	case err != nil:
		return answer{Code: codeInternal}
	case !found || !e.Active:
		return answer{Code: codePluginInactive}
	}
	if ok, wait := b.takeRunSlot(); !ok {
		return answer{Code: codeRateLimited, RetryAfterS: wait}
	}
	unit := pluginUnit(p.ID)
	if running, ok := b.unitRunning(unit); !ok {
		return answer{Code: codeInternal}
	} else if running {
		return answer{Code: codeAlreadyInState}
	}
	args, ok := pluginArgv(p)
	if !ok || !allowedPluginShape(args) {
		return answer{Code: codeInternal}
	}
	r, err := b.startTransient(args, pluginRunDeadline)
	switch {
	case err != nil:
		return answer{Code: codeInternal}
	case r.TimedOut:
		return answer{Code: codeTimeout}
	case r.Exit != 0:
		return answer{Code: codeJobFailed} // for example: the core's socket is not there (OpenFile=)
	}
	return answer{Code: codeSuccess, ran: true}
}

// stopPlugin stops the plugin's unit when it runs. A unit that systemd no
// longer knows (it was collected) or that is not active is stopped already.
func (b *broker) stopPlugin(id string) answer {
	unit := pluginUnit(id)
	raw, c := b.showRaw(unit)
	if c != "" {
		return answer{Code: c}
	}
	switch raw["ActiveState"] {
	case stateInactive, stateFailed:
		return answer{Code: codeAlreadyInState}
	}
	if raw["LoadState"] != "loaded" {
		return answer{Code: codeAlreadyInState}
	}
	r, err := b.systemctl(b.o.opDeadline, shapeUnitJob(verbStop, unit))
	switch {
	case err != nil:
		return answer{Code: codeInternal}
	case r.TimedOut:
		return answer{Code: codeTimeout, ran: true}
	case r.Exit != 0:
		return answer{Code: codeJobFailed, ran: true}
	}
	if running, ok := b.unitRunning(unit); !ok || running {
		return answer{Code: codeStateUnexpected, ran: true}
	}
	return answer{Code: codeSuccess, ran: true}
}

// pluginStopAll stops every plugin of the table. It needs no registry and works
// under the emergency switch (P6): the core sends it at its start. Publishing
// stops with it (ADR 0030 V7, V11): unlike the containers of ADR 0019 C8,
// this one is open to the internet, so its containers are removed.
func (b *broker) pluginStopAll() answer {
	b.pluginMu.Lock()
	defer b.pluginMu.Unlock()
	worst := answer{Code: codeSuccess}
	for _, p := range pluginTable {
		a := b.stopPlugin(p.ID)
		if a.Code != codeSuccess && a.Code != codeAlreadyInState {
			worst = a
		}
		worst.ran = worst.ran || a.ran
	}
	if a := b.publishOffIfSetUp(); a.Code != codeSuccess {
		worst = a
		worst.ran = true
	}
	return worst
}

// publishOffIfSetUp removes the two hidden containers when publishing is set
// up (ADR 0030 V11: the emergency switch removes them, so that no reboot
// brings them back). It runs the worker of the class containers-deploy with
// publish.off; without a record there is nothing to remove.
func (b *broker) publishOffIfSetUp() answer {
	if _, err := os.Stat(filepath.Join(b.o.stateDir, appsFolderName, "publish.json")); err != nil {
		return answer{Code: codeSuccess} // not set up, or not readable: nothing to remove
	}
	req := request{Op: opPublishOff, CorrelationID: newCID()}
	_, refusal := b.runPublish(req)
	if refusal != "" {
		return answer{Code: refusal, ran: true}
	}
	return answer{Code: codeSuccess, ran: true}
}

// purgeState empties the plugin's state directory (ADR 0015 P6, open question
// 07). The broker cannot do it itself: the directory belongs to the plugin's
// dynamic user and is outside the broker's writable paths. It starts the fixed
// list of purgeArgv, which runs as that user inside the plugin's sandbox and
// can reach nothing but that directory. A directory that does not exist is
// not made by a purge.
func (b *broker) purgeState(p pluginDef) answer {
	if _, err := os.Lstat(filepath.Join(b.o.privateStateDir, "oarfish-plugin-"+p.ID)); errors.Is(err, os.ErrNotExist) {
		return answer{Code: codeSuccess}
	} else if err != nil {
		return answer{Code: codeInternal}
	}
	args := purgeArgv(p)
	if !allowedPluginShape(args) {
		return answer{Code: codeInternal}
	}
	r, err := b.startTransient(args, pluginRunDeadline)
	switch {
	case err != nil:
		return answer{Code: codeInternal}
	case r.TimedOut:
		return answer{Code: codeTimeout, ran: true}
	case r.Exit != 0:
		return answer{Code: codeJobFailed, ran: true}
	}
	return answer{Code: codeSuccess, ran: true}
}

// takeRunSlot is the rate window of plugin.run.
func (b *broker) takeRunSlot() (ok bool, waitS int) { return b.takeSlot(&b.runs, b.o.runMax) }

// ---- the argument lists (ADR 0015 P1; the blocks of amendment A4) -------------

// sandboxProperties are the properties of a profile, after the ones every
// plugin has. Nothing here comes from a request or a file.
func sandboxProperties(profile string) ([]string, bool) {
	switch profile {
	case sandboxNone:
		return []string{"PrivateNetwork=yes", "IPAddressDeny=any"}, true
	case sandboxEgress:
		return nil, true // the outbound path stays open; an owner decision for G11 (A2 finding 2)
	}
	return nil, false
}

// pluginProperties are the properties of the plugin's transient unit: the
// common part of P1, the core's socket when the plugin gets one (K1 of A2),
// and then the profile's.
func pluginProperties(p pluginDef, program string, socket bool) ([]string, bool) {
	prof, ok := sandboxProperties(p.Sandbox)
	if !ok {
		return nil, false
	}
	props := []string{
		"DynamicUser=yes",
		"CapabilityBoundingSet=",
		"AmbientCapabilities=",
		"NoNewPrivileges=yes",
		"ProtectSystem=strict",
		"PrivateTmp=yes",
		"PrivateDevices=yes",
		"ReadOnlyPaths=/run",
		"StateDirectory=oarfish-plugin-" + p.ID,
		"TasksMax=16",
	}
	if socket {
		// Nothing is executable but the program (D-C124 item 2): ExecPaths=
		// names the one exception to NoExecPaths=/. The oarfish program is
		// linked statically. The purge's find is not: its loader and
		// libraries would need ExecPaths= too, so the purge stays as G8.2
		// shipped it until the owner decides (G8.3 stop point 2).
		props = append(props, "NoExecPaths=/")
	}
	props = append(props, "ExecPaths="+program)
	if socket {
		props = append(props, "OpenFile="+pluginSocketDir+"/"+p.ID+".sock:core")
	}
	return append(props, prof...), true
}

// pluginArgv is the argument vector of systemd-run for plugin.run (without the
// program name): the unit, the properties, and the program with the fixed
// argument of the plugin mode and the id of the table.
func pluginArgv(p pluginDef) ([]string, bool) {
	props, ok := pluginProperties(p, oarfishProgram, true)
	if !ok {
		return nil, false
	}
	a := []string{"--unit=" + pluginUnit(p.ID), "--collect", "--no-ask-password", "--service-type=exec"}
	for _, kv := range props {
		a = append(a, "--property="+kv)
	}
	return append(a, "--", oarfishProgram, pluginMode, p.ID), true
}

// purgeArgv is the vector of plugin.purge: the same unit name and sandbox as
// the plugin of profile none (so the same dynamic user and state directory,
// and no network), no socket, and the program that deletes everything below
// the state directory without following a link and without leaving its file
// system (-H follows the link that systemd makes for the directory, and
// only that one). --wait returns the program's exit status.
func purgeArgv(p pluginDef) []string {
	props, _ := pluginProperties(pluginDef{ID: p.ID, Sandbox: sandboxNone}, purgeProgram, false)
	a := []string{"--unit=" + pluginUnit(p.ID), "--collect", "--no-ask-password", "--service-type=exec", "--wait"}
	for _, kv := range props {
		a = append(a, "--property="+kv)
	}
	return append(a, "--", purgeProgram, "-H", "/var/lib/oarfish-plugin-"+p.ID, "-xdev", "-mindepth", "1", "-delete")
}

// allowedPluginShape reports whether args is exactly the run or the purge
// vector of a plugin of the table. It is the last check before systemd-run
// starts.
func allowedPluginShape(args []string) bool {
	for _, p := range pluginTable {
		if run, ok := pluginArgv(p); ok && slices.Equal(args, run) {
			return true
		}
		if slices.Equal(args, purgeArgv(p)) {
			return true
		}
	}
	return false
}

// startTransient runs systemd-run with a vector of a plugin. The error never
// carries an operating-system text.
func (b *broker) startTransient(args []string, deadline time.Duration) (runResult, error) {
	run := b.o.runner
	if run == nil {
		run = runProgram
	}
	r, err := run(b.o.systemdRunPath, deadline, slices.Clone(args))
	if err != nil {
		return runResult{}, errNotStartRun
	}
	return r, nil
}
