package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"github.com/swingstate/oarfish/backend/internal/containerview"
)

// The protocol (ADR 0011 B2, B4, A4). One request per connection: one JSON
// object on one line, at most maxRequestBytes including the newline,
//
//	{"v":1,"op":"…","unit":"…","correlation_id":"…"}
//
// with `unit` for the three service operations only and `correlation_id` for
// every operation. The answer is one JSON line (see answer and statusAnswer).
const (
	protocolMin = 1
	protocolMax = 1

	maxRequestBytes = 4 << 10 // the whole request including its newline (B2; a path of files.list needs more than 2 KiB, F2)
	cidLength       = 16      // correlation_id: exactly 16 lowercase hexadecimal digits (D-C89)

	grantHexLen = 64  // a grant: 256 bits as 64 lowercase hexadecimal digits (ADR 0014 S3)
	maxPassword = 512 // bytes; the service allows 128 code points, at most 4 bytes each
)

// The closed list of operations (B2). Nothing else is ever accepted.
const (
	opStatus         = "status"
	opServiceStart   = "service.start"
	opServiceStop    = "service.stop"
	opServiceRestart = "service.restart"
	opSystemReboot   = "system.reboot"
	opSystemPoweroff = "system.poweroff"

	// The administration mode (ADR 0014 S3, TR1b-1).
	opAdminEnroll   = "admin.enroll"
	opAdminOpen     = "admin.open"
	opAdminClose    = "admin.close"
	opAdminCloseAll = "admin.close_all"
	opAdminChange   = "admin.change"
)

// The operations of the plugin system and the host ledger are in plugins.go
// and ledger.go (ADR 0015 P4, P6, P10; G8.2). Their names are in the
// catalogue as well, with the class broker.

// opWorkerProbe is in catalogue.go (ADR 0014 S2): the one operation of the
// catalogue in TR1b-2, carried by a worker. It needs no grant (proof: session).

// opKeys is the exact member set of each operation.
var opKeys = map[string][]string{
	opStatus:         {"v", "op", "correlation_id"},
	opServiceStart:   {"v", "op", "unit", "correlation_id", "grant"},
	opServiceStop:    {"v", "op", "unit", "correlation_id", "grant"},
	opServiceRestart: {"v", "op", "unit", "correlation_id", "grant"},
	opSystemReboot:   {"v", "op", "correlation_id", "grant"},
	opSystemPoweroff: {"v", "op", "correlation_id", "grant"},
	opAdminEnroll:    {"v", "op", "correlation_id", "password"},
	opAdminOpen:      {"v", "op", "correlation_id", "password"},
	opAdminClose:     {"v", "op", "correlation_id", "grant"},
	opAdminCloseAll:  {"v", "op", "correlation_id"},
	opAdminChange:    {"v", "op", "correlation_id", "password", "new_password"},
	opWorkerProbe:    {"v", "op", "correlation_id"},

	opHostProbe:  {"v", "op", "correlation_id", "action", "preflight"},
	opHostLedger: {"v", "op", "correlation_id"},

	opPluginList:       {"v", "op", "correlation_id"},
	opPluginInstall:    {"v", "op", "correlation_id", "grant", "plugin", "capabilities"},
	opPluginGrant:      {"v", "op", "correlation_id", "grant", "plugin", "capabilities"},
	opPluginRevoke:     {"v", "op", "correlation_id", "grant", "plugin", "capabilities"},
	opPluginActivate:   {"v", "op", "correlation_id", "grant", "plugin"},
	opPluginDeactivate: {"v", "op", "correlation_id", "grant", "plugin"},
	opPluginRemove:     {"v", "op", "correlation_id", "grant", "plugin"},
	opPluginPurge:      {"v", "op", "correlation_id", "grant", "plugin"},
	opPluginRun:        {"v", "op", "correlation_id", "plugin"},
	opPluginStop:       {"v", "op", "correlation_id", "plugin"},
	opPluginStopAll:    {"v", "op", "correlation_id"},

	// Operations of a plugin only: the member plugin is required (ADR 0016 T2).
	opTailscaleStatus: {"v", "op", "correlation_id", "plugin"},
	opTailscaleUse:    {"v", "op", "correlation_id", "grant", "plugin", "preflight"},

	// The package operations take ids of 64 hexadecimal digits only (ADR 0016
	// T2); op.status names an operation by its correlation id.
	opTailscalePlan:    {"v", "op", "correlation_id", "grant", "plugin"},
	opTailscaleInstall: {"v", "op", "correlation_id", "grant", "plugin", "plan", "preflight"},
	opTailscaleRemove:  {"v", "op", "correlation_id", "grant", "plugin", "preflight"},
	opOperationStatus:  {"v", "op", "correlation_id", "operation"},

	// The engine operations: the member engine names one of a closed list.
	opEnginePlan:    {"v", "op", "correlation_id", "grant", "plugin", "engine"},
	opEngineInstall: {"v", "op", "correlation_id", "grant", "plugin", "engine", "plan", "preflight"},
	opEngineRemove:  {"v", "op", "correlation_id", "grant", "plugin", "engine", "preflight"},
	opMemorySwitch:  {"v", "op", "correlation_id", "grant", "plugin", "engine", "preflight"},

	// The updates of the operating system (ADR 0014, class os).
	opOSState:   {"v", "op", "correlation_id"},
	opOSRefresh: {"v", "op", "correlation_id", "grant"},
	opOSApply:   {"v", "op", "correlation_id", "grant", "plan", "group"},
	opOSRepair:  {"v", "op", "correlation_id", "grant"},

	// The containers: an engine, and for a step the id of a container.
	// The app list comes from a fixed place; nothing is chosen.
	opAppsListAccept:        {"v", "op", "correlation_id"},
	opContainersList:        {"v", "op", "correlation_id", "plugin", "engine"},
	opContainersSizes:       {"v", "op", "correlation_id", "plugin", "engine"},
	opContainersImages:      {"v", "op", "correlation_id", "plugin", "engine"},
	opContainersInspect:     {"v", "op", "correlation_id", "grant", "plugin", "engine", "container"},
	opContainersLogs:        {"v", "op", "correlation_id", "grant", "plugin", "engine", "container", "lines"},
	opContainersRecover:     {"v", "op", "correlation_id", "plugin", "engine"},
	opContainersImageRemove: {"v", "op", "correlation_id", "grant", "plugin", "engine", "image"},
	opContainersStart:       {"v", "op", "correlation_id", "grant", "plugin", "engine", "container"},
	opContainersStop:        {"v", "op", "correlation_id", "grant", "plugin", "engine", "container"},
	opContainersRestart:     {"v", "op", "correlation_id", "grant", "plugin", "engine", "container"},
	// A template with the four values of a choice; a removal names a container.
	opContainersDeploy:       {"v", "op", "correlation_id", "grant", "plugin", "engine", "deploy"},
	opContainersRemove:       {"v", "op", "correlation_id", "grant", "plugin", "engine", "container"},
	opContainersUpdate:       {"v", "op", "correlation_id", "grant", "plugin", "engine", "container"},
	opContainersUpdateBack:   {"v", "op", "correlation_id", "grant", "plugin", "engine", "container"},
	opContainersUpdateForget: {"v", "op", "correlation_id", "grant", "plugin", "engine", "container"},
	opContainersRemoveData:   {"v", "op", "correlation_id", "grant", "plugin", "engine", "container"},
	// Own containers (ADR 0023 D, E). What a person wrote, and a token, go to
	// the worker on the socket of the service and are no member here.
	opOwnFolders: {"v", "op", "correlation_id", "grant", "plugin", "engine"},
	opOwnPlan:    {"v", "op", "correlation_id", "grant", "plugin", "engine"},
	// Publishing (ADR 0030 V7; PUB1). The member plugin names the plugin
	// that holds publish.manage; no request carries a port, an address, a
	// path, an image or a line of configuration.
	opPublishStatus:        {"v", "op", "correlation_id", "plugin"},
	opPublishSetup:         {"v", "op", "correlation_id", "grant", "plugin", "base", "user", "password", "second"},
	opPublishAdd:           {"v", "op", "correlation_id", "grant", "plugin", "app", "sub", "login"},
	opPublishChange:        {"v", "op", "correlation_id", "grant", "plugin", "app", "login"},
	opPublishRemove:        {"v", "op", "correlation_id", "grant", "plugin", "app"},
	opPublishOff:           {"v", "op", "correlation_id", "grant", "plugin"},
	opPublishOn:            {"v", "op", "correlation_id", "grant", "plugin"},
	opPublishUnlock:        {"v", "op", "correlation_id", "grant", "plugin"},
	opPublishUpdate:        {"v", "op", "correlation_id", "grant", "plugin"},
	opPublishSecond:        {"v", "op", "correlation_id", "grant", "plugin", "second", "password"},
	opPublishSecondConfirm: {"v", "op", "correlation_id", "grant", "plugin", "password", "code"},
	opOwnCreate:            {"v", "op", "correlation_id", "grant", "plugin", "engine", "plan"},
	opRegistryList:         {"v", "op", "correlation_id", "plugin", "engine"},
	opRegistrySet:          {"v", "op", "correlation_id", "grant", "plugin", "engine"},
	opRegistryRemove:       {"v", "op", "correlation_id", "grant", "plugin", "engine", "id"},
	// The confirmed use of a Docker that was there before Oarfish.
	opContainersUse: {"v", "op", "correlation_id", "grant", "plugin", "engine", "preflight"},

	// The control operations have no argument (ADR 0016 T2).
	opTailscaleLogin:  {"v", "op", "correlation_id", "grant", "plugin"},
	opTailscaleUp:     {"v", "op", "correlation_id", "grant", "plugin"},
	opTailscaleDown:   {"v", "op", "correlation_id", "grant", "plugin"},
	opTailscaleLogout: {"v", "op", "correlation_id", "grant", "plugin"},
	// The kept shield (ADR 0012 A6 T-7): down needs the grant, up is the
	// core's own and needs none.
	opTailscaleShieldsDown: {"v", "op", "correlation_id", "grant", "plugin"},
	opTailscaleShieldsUp:   {"v", "op", "correlation_id", "plugin"},
	opTailscaleAdopt:       {"v", "op", "correlation_id", "grant", "plugin", "preflight"},
	opTailscalePurge:       {"v", "op", "correlation_id", "grant", "plugin", "preflight"},

	// Files (ADR 0017 F-5): a root of the table and a path below it. The root
	// and the path are checked by the operation, which answers its own codes.
	opFilesRoots: {"v", "op", "correlation_id"},
	opFilesList:  {"v", "op", "correlation_id", "root", "path", "after", "hidden"},
	opFilesView:  {"v", "op", "correlation_id", "root", "path"},
	opFilesRead:  {"v", "op", "correlation_id", "root", "path"},
	// The writing side (F3): the grant of the administration mode, the folder
	// and what is done. The worker checks all of it again.
	opFilesMkdir:      {"v", "op", "correlation_id", "grant", "root", "path", "name"},
	opFilesRename:     {"v", "op", "correlation_id", "grant", "root", "path", "names", "new_name", "replace"},
	opFilesMove:       {"v", "op", "correlation_id", "grant", "root", "path", "names", "dest_root", "dest_path", "replace", "expect"},
	opFilesCopy:       {"v", "op", "correlation_id", "grant", "root", "path", "names", "dest_root", "dest_path", "replace", "expect"},
	opFilesDelete:     {"v", "op", "correlation_id", "grant", "root", "path", "names", "expect", "trash_percent", "permanent"},
	opFilesCount:      {"v", "op", "correlation_id", "root", "path", "names"},
	opFilesTrashList:  {"v", "op", "correlation_id", "grant", "root", "path"},
	opFilesRestore:    {"v", "op", "correlation_id", "grant", "root", "path", "names"},
	opFilesTrashEmpty: {"v", "op", "correlation_id", "grant", "root", "path"},
	opFilesUpload:     {"v", "op", "correlation_id", "grant", "root", "path", "name", "size", "replace"},
	opFilesSave:       {"v", "op", "correlation_id", "grant", "root", "path", "name", "size", "base_size", "base_mtime", "trash_percent"},
	opFilesSymlink:    {"v", "op", "correlation_id", "grant", "root", "path", "name", "target"},
	opFilesChmod:      {"v", "op", "correlation_id", "grant", "root", "path", "names", "mode", "recursive", "expect"},
	opFilesPack:       {"v", "op", "correlation_id", "grant", "root", "path", "names", "name", "expect"},
	opFilesUnpack:     {"v", "op", "correlation_id", "grant", "root", "path", "names"},

	// The device name (ADR 0014 A9): the new name, checked by the operation;
	// revert and confirm take nothing.
	opHostnameSet:     {"v", "op", "correlation_id", "grant", "name"},
	opHostnameRevert:  {"v", "op", "correlation_id"},
	opHostnameConfirm: {"v", "op", "correlation_id"},

	// Storage (ADR 0018 ST-4): ids, one name, and values of fixed lists.
	opStorageDrives:      {"v", "op", "correlation_id"},
	opStorageHealth:      {"v", "op", "correlation_id"},
	opStorageMount:       {"v", "op", "correlation_id", "grant", "id", "name"},
	opStorageUnmount:     {"v", "op", "correlation_id", "grant", "id"},
	opStorageFormat:      {"v", "op", "correlation_id", "grant", "drives", "name", "fs", "erase"},
	opStorageArrayCreate: {"v", "op", "correlation_id", "grant", "level", "drives", "name", "fs", "erase"},
	opStorageArrayAdd:    {"v", "op", "correlation_id", "grant", "id", "drives", "erase"},
	opStorageArrayRemove: {"v", "op", "correlation_id", "grant", "id"},
	opStorageToolInstall: {"v", "op", "correlation_id", "grant", "tool"},
	// ADR 0018 A3.
	opStorageArrayFormat:    {"v", "op", "correlation_id", "grant", "id", "name", "fs", "erase"},
	opStorageArrayCheck:     {"v", "op", "correlation_id", "grant", "id"},
	opStorageArrayCheckStop: {"v", "op", "correlation_id", "grant", "id"},
	opSharesList:            {"v", "op", "correlation_id"},
	opNetworkWifi:           {"v", "op", "correlation_id"},
	opBackupCreate:          {"v", "op", "correlation_id", "grant"},
	opJournalRead:           {"v", "op", "correlation_id", "since", "priority", "unit", "before"},
	opSharesAdd:             {"v", "op", "correlation_id", "grant", "name", "kind", "host", "share", "user", "password"},
	opSharesRemove:          {"v", "op", "correlation_id", "grant", "id"},
	opSharesMount:           {"v", "op", "correlation_id", "grant", "id"},
	opSharesUnmount:         {"v", "op", "correlation_id", "grant", "id"},

	// The user of the hardware (ADR 0021). The password of key_add is empty
	// when the page was not asked for one.
	opAccountLinked:    {"v", "op", "correlation_id"},
	opAccountUsers:     {"v", "op", "correlation_id", "grant"},
	opAccountLink:      {"v", "op", "correlation_id", "grant", "name"},
	opAccountCreate:    {"v", "op", "correlation_id", "grant", "name"},
	opAccountUnlink:    {"v", "op", "correlation_id", "grant"},
	opAccountKeys:      {"v", "op", "correlation_id", "grant"},
	opAccountKeyAdd:    {"v", "op", "correlation_id", "grant", "key", "password"},
	opAccountKeyRemove: {"v", "op", "correlation_id", "grant", "fingerprint", "revision"},

	opSSHState:       {"v", "op", "correlation_id", "grant"},
	opSSHInstall:     {"v", "op", "correlation_id", "grant", "ssh_password", "password"},
	opSSHEnable:      {"v", "op", "correlation_id", "grant", "password"},
	opSSHDisable:     {"v", "op", "correlation_id", "grant"},
	opSSHPasswordSet: {"v", "op", "correlation_id", "grant", "ssh_password", "password"},

	opNetworkState:   {"v", "op", "correlation_id"},
	opNetworkDNSSet:  {"v", "op", "correlation_id", "grant", "interface", "servers"},
	opNetworkConfirm: {"v", "op", "correlation_id", "grant"},
	opNetworkRevert:  {"v", "op", "correlation_id", "grant"},
	opNetworkIPv4Set: {"v", "op", "correlation_id", "grant", "interface", "address", "router", "servers"},
	opNetworkCable:   {"v", "op", "correlation_id", "grant", "network_state"},
	opNetworkWifiAdd: {"v", "op", "correlation_id", "grant", "wifi_name", "wifi_password"},
	opNetworkForget:  {"v", "op", "correlation_id", "grant", "wifi_id"},
}

// optionalPlugin are the operations that may carry the member plugin besides
// their own members: the operations of a capability a plugin can be granted
// (ADR 0015 P4). A request made for a plugin names it; the core's own request
// does not. The operations of Files and of the network shares run only for a
// plugin; one without the member runs for the plugin Files (checkFiles).
var optionalPlugin = func() map[string]bool {
	m := map[string]bool{opServiceStart: true, opServiceStop: true, opServiceRestart: true}
	for _, rates := range []map[string]int{filesRate, filesWriteRate, sharesRate} {
		for op := range rates {
			m[op] = true
		}
	}
	return m
}()

// isWorkerOp is true for an operation that a worker carries (the catalogue).
func isWorkerOp(op string) bool {
	o, ok := lookupOp(op)
	return ok && o.Class != classBroker
}

// validGrantMinutes says whether admin.open may ask for this lifetime.
func validGrantMinutes(n int) bool {
	return n >= minGrantMinutes && n <= maxGrantMinutes || n == sessionGrantMinutes
}

func isServiceOp(op string) bool {
	return op == opServiceStart || op == opServiceStop || op == opServiceRestart
}

func isPowerOp(op string) bool { return op == opSystemReboot || op == opSystemPoweroff }

func isPluginOp(op string) bool {
	switch op {
	case opPluginList, opPluginInstall, opPluginGrant, opPluginRevoke, opPluginActivate, opPluginDeactivate,
		opPluginRemove, opPluginPurge, opPluginRun, opPluginStop, opPluginStopAll:
		return true
	}
	return false
}

func isAdminOp(op string) bool {
	switch op {
	case opAdminEnroll, opAdminOpen, opAdminClose, opAdminCloseAll, opAdminChange:
		return true
	}
	return false
}

// needsGrant is true for the operations that change something on the device:
// the broker checks the grant for each of them (ADR 0014 S3 item 3). The
// plugin operations of level Change are those of the catalogue with the
// proof admin.
func needsGrant(op string) bool {
	if o, ok := lookupOp(op); ok {
		return o.Proof == proofAdmin
	}
	return isServiceOp(op) || isPowerOp(op)
}

// errMalformed is the one decode failure; every cause maps to bad_request and
// the cause is not kept, so nothing of the request can be echoed.
var errMalformed = errors.New("malformed request")

// errUnknownOp: the request is well formed (v, op and a correlation id, no
// other member) and the operation has the form of a name but is not in the
// catalogue (ADR 0014 S2: operation_unknown). The returned request carries
// the correlation id only; the name is never kept.
var errUnknownOp = errors.New("unknown operation")

// request is a decoded request. Unit is set only for a service operation and
// is not validated by the decoder: rule 1 of B3 answers unit_invalid for it.
type request struct {
	Op            string
	Unit          string
	CorrelationID string
	Grant         string // 64 lowercase hexadecimal digits, checked by the decoder
	Password      string // admin.enroll, admin.open, admin.change (the old one); never logged or recorded
	NewPassword   string // admin.change
	Minutes       int    // admin.open, optional: the lifetime of the grant; 0 is the default
	// Plugin is the member plugin: an id of the compiled-in table (the decoder
	// checks only its form; pluginByID answers plugin_unknown). It is "" for
	// the core's own request (ADR 0015 P4).
	Plugin string
	// Capabilities: plugin.install, .grant and .revoke. Each has the form of a
	// capability id; whether the vocabulary and the ceiling allow it is checked
	// by the operation.
	Capabilities []string
	// Action and Preflight: host.probe (ADR 0015 P10 H4).
	Action    string
	Preflight string
	// Plan: tailscale.install. Operation: op.status, the correlation id of the
	// operation asked about.
	Plan      string
	Operation string
	// Group: os.apply.
	Group string
	// Since, Priority and Before: journal.read (ADR 0027), with Unit.
	Since    string
	Priority string
	Before   string
	// Engine: the engine operations; one of engines.
	Engine string
	// Lines: containers.logs.
	Lines int
	// Container: the id of a step on a container.
	Container string
	// Image: the id of an image to remove.
	Image string
	// Deploy: the choice of containers.deploy.
	Deploy *deployChoice
	// Root, Path, After and Hidden: the operations of files.
	Root   string
	Path   string
	After  string
	Hidden bool
	// The writing side of files (F3).
	Names        []string
	NewName      string
	DestRoot     string
	DestPath     string
	Replace      bool
	Permanent    bool
	Size         int
	Target       string
	Mode         int
	Recursive    bool
	BaseSize     int
	BaseMTime    int
	Expect       int
	TrashPercent int
	// Name: system.hostname_set, and the operations of storage that mount.
	Name string
	// The operations of storage: the id of a volume or an array, the ids of
	// drives, and values of the fixed lists.
	ID     string
	Drives []string
	FS     string
	Level  string
	Tool   string
	Erase  bool
	// shares.add: what a person types about a share; Name and Password too.
	Kind  string
	Host  string
	Share string
	User  string
	// network.dns_set; no servers: those of the network.
	Interface string
	Servers   []string
	// network.ipv4_set (both empty: by DHCP), .cable_only_set and the Wi-Fi ops.
	Address      string
	Router       string
	NetworkState string
	WifiName     string
	WifiPassword string
	WifiID       string
	// ssh.install, .password_set: the password sign-in wanted, "on" or "off".
	SSHPassword string
	// account.key_add, .key_remove.
	Key         string
	Fingerprint string
	Revision    string
	// The operations of publishing (ADR 0030 V7; PUB1, PUB2). Base is the base
	// name, App the app id, Sub the sub-name, Login "app" or "extra",
	// Second the second factor of the extra login. User and Password are
	// above (shares); the password of publish.setup, of publish.second and of
	// publish.secondconfirm, and the one-time code of publish.secondconfirm,
	// are never logged or recorded and never a member of the request to the
	// worker. Code is the one-time code of a confirmation.
	Base   string
	App    string
	Sub    string
	Login  string
	Second bool
	Code   string
}

// readRequest reads one newline-terminated request of at most maxRequestBytes
// including the newline and stops at the newline. Data after the newline, a
// missing newline, an end of input or a read error before the newline, and a
// longer request are all errMalformed.
func readRequest(r io.Reader) ([]byte, error) {
	buf := make([]byte, 0, maxRequestBytes+1)
	for len(buf) <= maxRequestBytes {
		prev := len(buf)
		n, err := r.Read(buf[prev:cap(buf)])
		buf = buf[:prev+n]
		if i := bytes.IndexByte(buf[prev:], '\n'); i >= 0 {
			end := prev + i
			if end+1 > maxRequestBytes || end+1 != len(buf) {
				return nil, errMalformed
			}
			return buf[:end], nil
		}
		if err != nil {
			return nil, errMalformed
		}
	}
	return nil, errMalformed
}

// decodeRequest is the strict decoder. It returns errMalformed for anything
// that is not exactly one JSON object with the member set of its operation:
// an unknown member (also a known name in another letter case), a repeated
// member, a missing member, `unit` where the operation takes none, a value of
// the wrong type or null, a `v` other than the integer 1, an unknown `op`, a
// correlation_id that is not 16 lowercase hexadecimal digits, and any data
// after the object.
func decodeRequest(line []byte) (request, error) {
	if len(line) >= maxRequestBytes {
		return request{}, errMalformed
	}
	m, err := requestMembers(line)
	if err != nil {
		return request{}, err
	}
	// The literal 1 only: not 1.0, 1e0, "1" or a larger number.
	if string(bytes.TrimSpace(m["v"])) != "1" {
		return request{}, errMalformed
	}
	var op *string
	if json.Unmarshal(m["op"], &op) != nil || op == nil {
		return request{}, errMalformed
	}
	want, ok := opKeys[*op]
	if !ok {
		var cid *string
		if len(m) == 3 && validOpForm(*op) && json.Unmarshal(m["correlation_id"], &cid) == nil && cid != nil && validCorrelationID(*cid) {
			return request{CorrelationID: *cid}, errUnknownOp
		}
		return request{}, errMalformed
	}
	if _, has := m["plugin"]; has && optionalPlugin[*op] {
		want = append(slices.Clone(want), "plugin")
	}
	if _, has := m["minutes"]; has && *op == opAdminOpen {
		want = append(slices.Clone(want), "minutes")
	}
	if len(m) != len(want) {
		return request{}, errMalformed
	}
	for _, k := range want {
		if _, present := m[k]; !present {
			return request{}, errMalformed
		}
	}
	r := request{Op: *op}
	var cid *string
	if json.Unmarshal(m["correlation_id"], &cid) != nil || cid == nil || !validCorrelationID(*cid) {
		return request{}, errMalformed
	}
	r.CorrelationID = *cid
	if raw, has := m["unit"]; has {
		var u *string
		if json.Unmarshal(raw, &u) != nil || u == nil {
			return request{}, errMalformed
		}
		r.Unit = *u
	}
	for name, into := range map[string]*string{"since": &r.Since, "priority": &r.Priority, "before": &r.Before} {
		if raw, has := m[name]; has {
			var v *string
			if json.Unmarshal(raw, &v) != nil || v == nil {
				return request{}, errMalformed
			}
			*into = *v
		}
	}
	if raw, has := m["grant"]; has {
		var g *string
		if json.Unmarshal(raw, &g) != nil || g == nil || !validGrant(*g) {
			return request{}, errMalformed
		}
		r.Grant = *g
	}
	if raw, has := m["plugin"]; has {
		var p *string
		if json.Unmarshal(raw, &p) != nil || p == nil || !validPluginForm(*p) {
			return request{}, errMalformed
		}
		r.Plugin = *p
	}
	if raw, has := m["capabilities"]; has {
		caps, ok := decodeCapabilities(raw)
		if !ok {
			return request{}, errMalformed
		}
		r.Capabilities = caps
	}
	if raw, has := m["action"]; has {
		var a *string
		if json.Unmarshal(raw, &a) != nil || a == nil || (*a != hostActionClaim && *a != hostActionRelease) {
			return request{}, errMalformed
		}
		r.Action = *a
	}
	if raw, has := m["preflight"]; has {
		var p *string
		if json.Unmarshal(raw, &p) != nil || p == nil || !validPreflight(*p) {
			return request{}, errMalformed
		}
		r.Preflight = *p
	}
	if raw, has := m["plan"]; has {
		var p *string
		if json.Unmarshal(raw, &p) != nil || p == nil || !validPreflight(*p) {
			return request{}, errMalformed
		}
		r.Plan = *p
	}
	if raw, has := m["group"]; has {
		var g *string
		if json.Unmarshal(raw, &g) != nil || g == nil || !slices.Contains(osGroups, *g) {
			return request{}, errMalformed
		}
		r.Group = *g
	}
	if raw, has := m["engine"]; has {
		var e *string
		allowed := engines
		if isContainersOp(r.Op) {
			allowed = containerEngines
		}
		if json.Unmarshal(raw, &e) != nil || e == nil || !slices.Contains(allowed, *e) {
			return request{}, errMalformed
		}
		r.Engine = *e
	}
	if raw, has := m["lines"]; has {
		var n *int
		if json.Unmarshal(raw, &n) != nil || n == nil || !slices.Contains(containerview.LineCounts, *n) {
			return request{}, errMalformed
		}
		r.Lines = *n
	}
	if raw, has := m["container"]; has {
		var id *string
		if json.Unmarshal(raw, &id) != nil || id == nil || !reContainerID.MatchString(*id) {
			return request{}, errMalformed
		}
		r.Container = *id
	}
	if raw, has := m["image"]; has {
		var id *string
		if json.Unmarshal(raw, &id) != nil || id == nil || !reContainerID.MatchString(*id) {
			return request{}, errMalformed
		}
		r.Image = *id
	}
	if raw, has := m["deploy"]; has {
		c, ok := decodeDeploy(raw)
		if !ok {
			return request{}, errMalformed
		}
		r.Deploy = c
	}
	if raw, has := m["operation"]; has {
		var o *string
		if json.Unmarshal(raw, &o) != nil || o == nil || !validCorrelationID(*o) {
			return request{}, errMalformed
		}
		r.Operation = *o
	}
	for _, f := range []struct {
		key string
		dst *string
	}{{"root", &r.Root}, {"path", &r.Path}, {"after", &r.After}, {"dest_root", &r.DestRoot}, {"dest_path", &r.DestPath}, {"new_name", &r.NewName}, {"target", &r.Target}} {
		if raw, has := m[f.key]; has {
			var s *string
			if json.Unmarshal(raw, &s) != nil || s == nil {
				return request{}, errMalformed
			}
			*f.dst = *s
		}
	}
	if raw, has := m["name"]; has {
		var n *string
		if json.Unmarshal(raw, &n) != nil || n == nil || len(*n) > 255 {
			return request{}, errMalformed
		}
		r.Name = *n
	}
	for _, f := range []struct {
		key string
		dst *bool
	}{{"hidden", &r.Hidden}, {"erase", &r.Erase}, {"replace", &r.Replace}, {"permanent", &r.Permanent}, {"recursive", &r.Recursive}} {
		if raw, has := m[f.key]; has {
			var h *bool
			if json.Unmarshal(raw, &h) != nil || h == nil {
				return request{}, errMalformed
			}
			*f.dst = *h
		}
	}
	for _, f := range []struct {
		key  string
		dst  *string
		good func(string) bool
	}{{"id", &r.ID, storageIDForm.MatchString},
		{"fs", &r.FS, func(s string) bool { return slices.Contains(storageFilesystems, s) }},
		{"level", &r.Level, func(s string) bool { return s == "raid1" }},
		{"tool", &r.Tool, func(s string) bool { return slices.Contains(storageTools, s) }},
		{"key", &r.Key, func(s string) bool { return s != "" && len(s) <= maxAccountKey }},
		{"fingerprint", &r.Fingerprint, fingerprintForm.MatchString},
		{"revision", &r.Revision, revisionForm.MatchString},
		{"interface", &r.Interface, interfaceForm.MatchString},
		{"address", &r.Address, func(s string) bool { return s == "" || len(s) <= 18 }},
		{"router", &r.Router, func(s string) bool { return len(s) <= 15 }},
		{"network_state", &r.NetworkState, func(s string) bool { return s == "on" || s == "off" }},
		{"wifi_name", &r.WifiName, usableWifiName},
		{"wifi_password", &r.WifiPassword, usableWifiPassword},
		{"wifi_id", &r.WifiID, wifiIDForm.MatchString},
		{"ssh_password", &r.SSHPassword, func(s string) bool { return s == "on" || s == "off" }}} {
		if raw, has := m[f.key]; has {
			var s *string
			if json.Unmarshal(raw, &s) != nil || s == nil || !f.good(*s) {
				return request{}, errMalformed
			}
			*f.dst = *s
		}
	}
	// The forms are checked by the operation, which names what is wrong.
	for _, f := range []struct {
		key string
		dst *string
	}{{"kind", &r.Kind}, {"host", &r.Host}, {"share", &r.Share}, {"user", &r.User},
		{"base", &r.Base}, {"app", &r.App}, {"sub", &r.Sub}, {"login", &r.Login}, {"code", &r.Code}} {
		if raw, has := m[f.key]; has {
			var s *string
			if json.Unmarshal(raw, &s) != nil || s == nil || len(*s) > 1024 {
				return request{}, errMalformed
			}
			*f.dst = *s
		}
	}
	if raw, has := m["second"]; has {
		var b *bool
		if json.Unmarshal(raw, &b) != nil || b == nil {
			return request{}, errMalformed
		}
		r.Second = *b
	}
	if raw, has := m["servers"]; has {
		var list []string
		if json.Unmarshal(raw, &list) != nil || list == nil || !validServers(list) {
			return request{}, errMalformed
		}
		r.Servers = list
	}
	if raw, has := m["names"]; has {
		if json.Unmarshal(raw, &r.Names) != nil || len(r.Names) < 1 || len(r.Names) > maxChangeNames {
			return request{}, errMalformed
		}
	}
	for _, f := range []struct {
		key  string
		dst  *int
		most int
	}{{"expect", &r.Expect, 10_000}, {"trash_percent", &r.TrashPercent, 20}, {"size", &r.Size, 1 << 30},
		{"mode", &r.Mode, 0o777}, {"base_size", &r.BaseSize, 1 << 20}, {"base_mtime", &r.BaseMTime, 1 << 40}} {
		if raw, has := m[f.key]; has {
			var n *int
			if json.Unmarshal(raw, &n) != nil || n == nil || *n < 0 || *n > f.most {
				return request{}, errMalformed
			}
			*f.dst = *n
		}
	}
	if raw, has := m["minutes"]; has {
		var n *int
		if json.Unmarshal(raw, &n) != nil || n == nil || !validGrantMinutes(*n) {
			return request{}, errMalformed
		}
		r.Minutes = *n
	}
	if raw, has := m["drives"]; has {
		least, most := 1, 1
		if *op == opStorageArrayCreate {
			least, most = 2, maxMembers
		}
		if json.Unmarshal(raw, &r.Drives) != nil || len(r.Drives) < least || len(r.Drives) > most {
			return request{}, errMalformed
		}
		for i, id := range r.Drives {
			if !storageIDForm.MatchString(id) || slices.Contains(r.Drives[:i], id) {
				return request{}, errMalformed
			}
		}
	}
	for _, f := range []struct {
		key string
		dst *string
	}{{"password", &r.Password}, {"new_password", &r.NewPassword}} {
		if raw, has := m[f.key]; has {
			var s *string
			if json.Unmarshal(raw, &s) != nil || s == nil || len(*s) < 1 && !((*op == opSharesAdd || *op == opAccountKeyAdd || *op == opSSHPasswordSet || *op == opPublishSetup) && f.key == "password") || len(*s) > maxPassword {
				return request{}, errMalformed
			}
			*f.dst = *s
		}
	}
	// network.ipv4_set: by DHCP names nothing, a fixed address everything.
	if *op == opNetworkIPv4Set && !(r.Address == "" && r.Router == "" && len(r.Servers) == 0 || usableAddress(r.Address, r.Router) && len(r.Servers) > 0) {
		return request{}, errMalformed
	}
	return r, nil
}

// validGrant is the form of a grant: exactly 64 lowercase hexadecimal digits.
func validGrant(s string) bool { return len(s) == grantHexLen && isLowerHex(s) }

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// requestMembers splits the line into its members. It closes two gaps of
// encoding/json: object keys would match case-insensitively, and the last of
// two equal keys would win.
func requestMembers(line []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errMalformed
	}
	m := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok {
			return nil, errMalformed
		}
		switch key {
		case "v", "op", "unit", "correlation_id", "grant", "password", "new_password",
			"plugin", "capabilities", "action", "preflight", "plan", "operation",
			"root", "path", "after", "hidden", "name",
			"names", "new_name", "dest_root", "dest_path", "replace", "permanent", "expect", "trash_percent", "size", "target", "mode", "recursive", "base_size", "base_mtime",
			"id", "drives", "fs", "level", "tool", "erase", "engine", "container", "image", "deploy",
			"kind", "host", "share", "user", "key", "fingerprint", "revision", "minutes", "group",
			"since", "priority", "before", "lines", "ssh_password", "interface", "servers", "address", "router", "network_state", "wifi_name", "wifi_password", "wifi_id",
			"base", "app", "sub", "login", "second", "code":
		default:
			return nil, errMalformed
		}
		if _, dup := m[key]; dup {
			return nil, errMalformed
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, errMalformed
		}
		m[key] = value
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, errMalformed
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errMalformed // trailing data
	}
	if _, ok := m["v"]; !ok {
		return nil, errMalformed
	}
	if _, ok := m["op"]; !ok {
		return nil, errMalformed
	}
	return m, nil
}

// validCorrelationID is the bound of correlation_id: exactly 16 lowercase
// hexadecimal digits, the form the service already uses for the helper.
func validCorrelationID(s string) bool {
	return len(s) == cidLength && isLowerHex(s)
}

// code is one result code of the closed set of B2 (as amended by A3 and
// D-C89), plus success and accepted (D-C89). TestCodesMatchTheADR compares the
// error codes with the table of B2.
type code string

const (
	codeSuccess  code = "success"  // a service operation, or status
	codeAccepted code = "accepted" // a power operation that systemd queued, or a worker of files that was started

	codeBadRequest          code = "bad_request"
	codeBusy                code = "busy"
	codeRateLimited         code = "rate_limited"
	codeUnitInvalid         code = "unit_invalid"
	codeUnitUnknown         code = "unit_unknown"
	codeUnitNotCanonical    code = "unit_not_canonical"
	codeUnitDenied          code = "unit_denied"
	codeUnitMasked          code = "unit_masked"
	codeUnitTransient       code = "unit_transient"
	codeUnitOneshot         code = "unit_oneshot"
	codeUnitTemplate        code = "unit_template"
	codeRefusedByUnit       code = "refused_by_unit"
	codeOperationNotOffered code = "operation_not_offered"
	codeAlreadyInState      code = "already_in_state"
	codeJobFailed           code = "job_failed"
	codeTimeout             code = "timeout"
	codeStateUnexpected     code = "state_unexpected"
	codeUpdateRunning       code = "update_running"
	codeAlreadyRequested    code = "already_requested"
	codeInternal            code = "internal"

	// The administration mode and the power rule (ADR 0014 S3, S8; TR1b-1).
	codeAdminRequired   code = "admin_required"    // no grant, an unknown one, or an expired one
	codeWrongPassword   code = "wrong_password"    // admin.open, admin.change
	codeTooManyGrants   code = "too_many_grants"   // the 9th grant
	codeAlreadyEnrolled code = "already_enrolled"  // admin.enroll with a verifier present
	codeNotEnrolled     code = "not_enrolled"      // admin.open, admin.change without a verifier
	codeTooEarly        code = "too_early"         // reboot or power-off in the first 180 s after boot
	codeOpenRateLimited code = "open_rate_limited" // admin.open, admin.change over the open window

	// The catalogue and the workers (ADR 0014 S2, S1; TR1b-2).
	codeOperationUnknown   code = "operation_unknown"    // a well formed name that is not in the catalogue
	codeEndedWithoutResult code = "ended_without_result" // the worker's unit ended and left no result file (X4)
	codeResultInvalid      code = "result_invalid"       // the result file is oversize or not the strict form

	// The plugin system (ADR 0015 P4, P6; G8.2).
	codePluginsDisabled      code = "plugins_disabled"       // the emergency switch /etc/oarfish/no-plugins is present
	codePluginUnknown        code = "plugin_unknown"         // a plugin id of the right form that the table does not hold
	codePluginInactive       code = "plugin_inactive"        // the registry says not installed or not active
	codeCapabilityNotGranted code = "capability_not_granted" // not granted, outside the ceiling, or a plugin capability without plugin
	codePlatformNotAllowed   code = "platform_not_allowed"   // the plugin's platforms do not include this board and OS

	// The host preflight (ADR 0015 P10 H4 rule 5; G8.2).
	codeHostForeignPresent         code = "host_foreign_present"
	codeHostUseNotConfirmed        code = "host_use_not_confirmed"
	codeHostNotManaged             code = "host_not_managed"
	codeHostPortInUse              code = "host_port_in_use"
	codeHostProviderConflict       code = "host_provider_conflict"
	codeHostNetworkManagerConflict code = "host_network_manager_conflict"
	codeHostFirewallConflict       code = "host_firewall_conflict"
	codeHostChanged                code = "host_changed"
	codeHostUnknown                code = "host_unknown"

	// Tailscale (ADR 0016 T2; G9.1).
	codeTailscaleNotInstalled      code = "tailscale_not_installed"
	codeTailscaleDaemonUnreachable code = "tailscale_daemon_unreachable"
	codeTailscaleOutputInvalid     code = "tailscale_output_invalid"
	codeTailscaleCLIFailed         code = "tailscale_cli_failed"
	codeTailscaleState             code = "tailscale_state" // the daemon's state does not allow it
	codeTailscaleLoginURLInvalid   code = "tailscale_login_url_invalid"

	// Package operations (ADR 0016 T2; G9.2).
	codeOSBusy               code = "os_busy"                // another package operation or an Oarfish update runs
	codePackageSourceUnknown code = "package_source_unknown" // no entry for this OS release
	codeSourceUnreachable    code = "source_unreachable"
	codePackageKeyMismatch   code = "package_key_mismatch" // the source's signature does not fit the compiled-in key
	codeNotEnoughSpace       code = "not_enough_space"
	codePlanChanged          code = "plan_changed"
	codePackageInstallFailed code = "package_install_failed"
	codePartial              code = "partial" // part of the change was made
	codeOperationNotFound    code = "operation_not_found"

	// Files (ADR 0017 F-5; F2).
	codeFilesRootUnknown       code = "files_root_unknown"
	codeFilesRootMissing       code = "files_root_missing"
	codeFilesPathInvalid       code = "files_path_invalid"
	codeFilesBlocked           code = "files_blocked"
	codeFilesNotFound          code = "files_not_found"
	codeFilesNotADirectory     code = "files_not_a_directory"
	codeFilesNotAFile          code = "files_not_a_file"
	codeFilesNotText           code = "files_not_text"
	codeFilesTooLarge          code = "files_too_large"
	codeFilesDirectoryTooLarge code = "files_directory_too_large"
	codeFilesReadFailed        code = "files_read_failed"
	codeFilesClientGone        code = "files_client_gone"
	// Of a change: a container uses the folder (ADR 0017 A5).
	codeFilesInUse code = "files_in_use"

	// The device name (ADR 0014 A9; ONB2).
	codeHostnameInvalid     code = "hostname_invalid"     // the name does not pass the rule
	codeHostnamePending     code = "hostname_pending"     // a change waits for its confirmation
	codeHostnameUnsupported code = "hostname_unsupported" // no interface of the system, or a name that cannot be kept
	codeHostnameFailed      code = "hostname_failed"      // the system refused, or the name read afterwards is another

	// Storage (ADR 0018 ST-4; ST2).
	codeDriveUnknown          code = "drive_unknown"
	codeDriveChanged          code = "drive_changed" // not what the page showed
	codeDriveSystem           code = "drive_system"
	codeDriveBusy             code = "drive_busy"
	codeDriveNotEmpty         code = "drive_not_empty" // without erase
	codeDriveTooSmall         code = "drive_too_small"
	codeNameInvalid           code = "name_invalid"
	codeNameTaken             code = "name_taken"
	codeFilesystemUnsupported code = "filesystem_unsupported"
	codeVolumeInUse           code = "volume_in_use" // open files
	codeArrayUnsupported      code = "array_unsupported"
	codeArrayTooSmall         code = "array_too_small" // the new drive is smaller than the array
	codeStorageFailed         code = "storage_failed"  // a step did not work
	// Network shares (ADR 0020).
	codeShareHost        code = "share_host_not_allowed" // not an address of a private network
	codeShareUnreachable code = "share_unreachable"      // nothing answers on the port
	codeShareMountFailed code = "share_mount_failed"     // wrong name of the share, user or password
	codeShareToolMissing code = "share_tool_missing"
	codeShareUnknown     code = "share_unknown"
	codeShareFailed      code = "share_failed"
	// The user of the hardware (ADR 0021).
	codeAccountName       code = "account_name_invalid"
	codeAccountTaken      code = "account_name_taken"
	codeAccountUnknown    code = "account_user_unknown" // no ordinary user, or not the one that was linked
	codeAccountLinked     code = "account_linked"       // a user is linked already
	codeAccountNotLinked  code = "account_not_linked"
	codeAccountCreate     code = "account_create_failed"
	codeAccountHome       code = "account_home_unsafe" // a link, or writable for others: the SSH server would refuse it too
	codeAccountKey        code = "account_key_invalid"
	codeAccountKeyWeak    code = "account_key_weak"
	codeAccountChanged    code = "account_keys_changed" // not what the page showed
	codeAccountFull       code = "account_keys_full"
	codeAccountKeyUnknown code = "account_key_unknown"
	codeAccountSSH        code = "account_ssh_unsupported"
	codeAccountFailed     code = "account_failed"
	codePasswordRequired  code = "password_required" // the user can become root
	// SSH access (ADR 0028 W7).
	codeSSHNotInstalled code = "ssh_not_installed"
	codeSSHConfig       code = "ssh_config_invalid"
	codeSSHOverridden   code = "ssh_config_overridden" // something else wins; the old state came back
	codeSSHNoKey        code = "ssh_no_key"
	codeSSHFailed       code = "ssh_failed"
	// Network settings (ADR 0028 W3).
	codeNetworkUnsupported code = "network_unsupported"
	codeNetworkInterface   code = "network_interface_unknown"
	codeNetworkAddress     code = "network_address_unusable"
	codeNetworkOverridden  code = "network_dns_overridden" // something else wins; taken back
	codeNetworkFailed      code = "network_failed"
	codeNetworkPending     code = "network_change_pending"
	codeNetworkExpired     code = "network_change_expired" // not confirmed in time
	codeNetworkForeign     code = "network_config_foreign" // fixed by something else
	codeNetworkDNSNeeded   code = "network_dns_needed"
	codeNetworkNoWifi      code = "network_no_wifi"
	codeNetworkNoCable     code = "network_no_cable"
	codeWifiExists         code = "network_wifi_exists"
	codeWifiFull           code = "network_wifi_full"
	codeWifiUnknown        code = "network_wifi_unknown"
	codeWifiActive         code = "network_wifi_active"
)

// allCodes is every code the broker can answer.
var allCodes = []code{
	codeSuccess, codeAccepted,
	codeBadRequest, codeBusy, codeRateLimited, codeUnitInvalid, codeUnitUnknown, codeUnitNotCanonical,
	codeUnitDenied, codeUnitMasked, codeUnitTransient, codeUnitOneshot, codeUnitTemplate, codeRefusedByUnit,
	codeOperationNotOffered, codeAlreadyInState, codeJobFailed, codeTimeout, codeStateUnexpected,
	codeUpdateRunning, codeAlreadyRequested, codeInternal,
	codeAdminRequired, codeWrongPassword, codeTooManyGrants, codeAlreadyEnrolled, codeNotEnrolled, codeTooEarly, codeOpenRateLimited,
	codeOperationUnknown, codeEndedWithoutResult, codeResultInvalid,
	codePluginsDisabled, codePluginUnknown, codePluginInactive, codeCapabilityNotGranted, codePlatformNotAllowed,
	codeHostForeignPresent, codeHostUseNotConfirmed, codeHostNotManaged, codeHostPortInUse, codeHostProviderConflict,
	codeHostNetworkManagerConflict, codeHostFirewallConflict, codeHostChanged, codeHostUnknown,
	codeTailscaleNotInstalled, codeTailscaleDaemonUnreachable, codeTailscaleOutputInvalid, codeTailscaleCLIFailed,
	codeTailscaleState, codeTailscaleLoginURLInvalid,
	codeOSBusy, codePackageSourceUnknown, codeSourceUnreachable, codePackageKeyMismatch, codeNotEnoughSpace,
	codePlanChanged, codePackageInstallFailed, codePartial, codeOperationNotFound,
	codeFilesRootUnknown, codeFilesRootMissing, codeFilesPathInvalid, codeFilesBlocked, codeFilesNotFound,
	codeFilesNotADirectory, codeFilesNotAFile, codeFilesNotText, codeFilesTooLarge, codeFilesDirectoryTooLarge,
	codeFilesReadFailed, codeFilesClientGone,
	codeHostnameInvalid, codeHostnamePending, codeHostnameUnsupported, codeHostnameFailed,
	codeDriveUnknown, codeDriveChanged, codeDriveSystem, codeDriveBusy, codeDriveNotEmpty, codeDriveTooSmall, codeNameInvalid, codeNameTaken, codeFilesystemUnsupported, codeVolumeInUse, codeArrayUnsupported, codeArrayTooSmall, codeStorageFailed,
	codeShareHost, codeShareUnreachable, codeShareMountFailed, codeShareToolMissing, codeShareUnknown, codeShareFailed,
	codeAccountName, codeAccountTaken, codeAccountUnknown, codeAccountLinked, codeAccountNotLinked, codeAccountCreate, codeAccountHome,
	codeAccountKey, codeAccountKeyWeak, codeAccountChanged, codeAccountFull, codeAccountKeyUnknown, codeAccountSSH, codeAccountFailed, codePasswordRequired,
	codeSSHNotInstalled, codeSSHConfig, codeSSHOverridden, codeSSHNoKey, codeSSHFailed,
	codeNetworkUnsupported, codeNetworkInterface, codeNetworkAddress, codeNetworkOverridden, codeNetworkFailed, codeNetworkPending, codeNetworkExpired,
	codeNetworkForeign, codeNetworkDNSNeeded, codeNetworkNoWifi, codeNetworkNoCable, codeWifiExists, codeWifiFull, codeWifiUnknown, codeWifiActive,
	codeAppListMissing, codeAppListInvalid, codeAppListSignature, codeAppListOld, codeAppListConflict,
}

// answer is the reply to every request except status. State is a word of the
// closed set of ActiveState values (activeStates), never a raw string from
// systemd; it is set on success of a service operation and, where B2 says so,
// on job_failed, timeout and state_unexpected when the state could be read.
// RetryAfterS is set on rate_limited only. Nothing of the request, no path,
// no operating-system error text and no systemctl output is ever in it.
type answer struct {
	V           int    `json:"v"`
	Code        code   `json:"code"`
	State       string `json:"state,omitempty"`
	RetryAfterS int    `json:"retry_after_s,omitempty"`
	// Grant and ExpiresInS are set by a successful admin.open only. The grant
	// is a secret: the journal and the record never see it.
	Grant      string `json:"grant,omitempty"`
	ExpiresInS int    `json:"expires_in_s,omitempty"`
	// Set by a successful worker.probe only: what the worker answered.
	Class            string `json:"class,omitempty"`
	CatalogueVersion int    `json:"catalogue_version,omitempty"`
	WorkerVersion    string `json:"worker_version,omitempty"`
	// Set by a successful plugin.list only: one entry per plugin of the table.
	Plugins []pluginState `json:"plugins,omitempty"`
	// Set by a successful host.ledger only: the entries (possibly none, then
	// the member is an empty list, so that "none" and "not answered" differ).
	Ledger *[]ledgerEntry `json:"ledger,omitempty"`
	// HostState is set by host.probe when the worker read the facts: the
	// state of the diagnostic object after the operation (ADR 0015 P10 H3).
	HostState string `json:"host_state,omitempty"`
	// Set by a successful tailscale.status only.
	Tailscale *tailscaleStatus `json:"tailscale,omitempty"`
	// Set by a successful op.status only.
	Operation *operationState `json:"operation,omitempty"`
	// Set by a successful os.state only.
	OS *osState `json:"os,omitempty"`
	// Set by a successful files.roots only: the ids of the roots that exist,
	// possibly none.
	Roots *[]string `json:"roots,omitempty"`
	// Set by an accepted files.list only, when containers use something there.
	Used []usedEntry `json:"used,omitempty"`
	// Set by a successful storage.drives and storage.health only.
	Storage *storageList     `json:"storage,omitempty"`
	Health  *[]storageHealth `json:"health,omitempty"`
	// Set by a successful containers.list only.
	Containers *containerList `json:"containers,omitempty"`
	// Set by a successful containers.sizes only.
	Sizes *[]containerSize `json:"sizes,omitempty"`
	// Set by a successful containers.images only.
	Images *[]containerImage `json:"images,omitempty"`
	// Set by a successful containers.inspect and containers.logs only.
	Details *containerview.Details `json:"details,omitempty"`
	Log     *containerview.Log     `json:"log,omitempty"`
	// Registries: the sign-ins of containers.registry_list, without a token.
	Registries *[]registryRow `json:"registries,omitempty"`
	// Set by a successful network.wifi only.
	Wifi *[]wifiNetwork `json:"wifi,omitempty"`
	// Set by a successful shares.list only.
	Shares *[]shareEntry `json:"shares,omitempty"`
	// Set by a successful operation on the user of the hardware only.
	Account *accountAnswer `json:"account,omitempty"`
	// Set by a successful operation on SSH access but the installation.
	SSH *sshAnswer `json:"ssh,omitempty"`
	// Set by a successful network.state only.
	Network *networkAnswer `json:"network,omitempty"`
	// Set by a successful publish.status and publish.setup only (ADR 0030 V7).
	Publish *publishState `json:"publish,omitempty"`
	// ran is not part of the answer: systemctl was asked to do a job, so the
	// record keeps a line of its own whatever the code.
	ran bool
}

// statusAnswer is the reply to status (B2): the protocol range, the build id,
// whether a power operation was accepted in this broker's lifetime (D-C89 item
// 6) and whether an operation runs now.
type statusAnswer struct {
	V              int    `json:"v"`
	Code           code   `json:"code"`
	ProtocolMin    int    `json:"protocol_min"`
	ProtocolMax    int    `json:"protocol_max"`
	BuildID        string `json:"build_id"`
	PowerRequested bool   `json:"power_requested"`
	Busy           bool   `json:"busy"`
	// TR1b-2, additive: the version of the catalogue and the names of its
	// operations. The service shows a function only when its operation is here.
	CatalogueVersion int      `json:"catalogue_version"`
	Operations       []string `json:"operations"`
	// G8.2, additive: whether the emergency switch /etc/oarfish/no-plugins is
	// present (ADR 0015 P6); an unreadable switch counts as present.
	PluginsDisabled bool `json:"plugins_disabled"`
}

// encode returns the newline-terminated JSON of v. Every value is a plain
// struct, so Marshal cannot fail.
func encode(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic("encode: " + err.Error())
	}
	return append(b, '\n')
}
