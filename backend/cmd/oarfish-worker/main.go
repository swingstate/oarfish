// Command oarfish-worker is the one program of the workers of ADR 0014 S1. The
// privilege broker starts it as a transient systemd unit with the class as the
// only argument, `oarfish-worker <class>`, inside the sandbox of that class. It
// has no socket and no protocol: it reads the request file the broker wrote
// before the start and writes one result file. It writes no other file. The
// file operations send content over a socket that systemd opened for them.
//
// It carries two diagnostic operations of class hostread: worker.probe
// (TR1b-2) and host.probe (G8.2, the preflight of ADR 0015 P10 H4 on the
// diagnostic object of the ledger), the two operations of class tailscale
// (G9.1, tailscale.go), the three of class packages for Tailscale (G9.2,
// packages.go), the four that read files (F2, files.go) and the two of class
// hostname that set the device name (ONB2, hostname.go), and those of storage
// (ST2, storage*.go). The operations of the other classes come later.
//
// The locations are constants, and the program reads neither a flag nor the
// environment: nothing in how it runs comes from a request. It is standard
// library only.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/containerview"
)

const (
	// The numbers of the catalogue of the broker that this program belongs to,
	// and its own. The broker's test compares catalogueVersion with the
	// broker's constant.
	catalogueVersion = 42
	workerVersion    = "worker-34"

	stateDir   = "/var/lib/oarfish-broker"
	requestsIn = "requests"
	resultsOut = "results"

	maxFileBytes = 4 << 10
	cidLength    = 16

	// hostProbeMarker is the host part of the diagnostic object of host.probe
	// (kind diagnostic, ref probe): a file that nothing of Oarfish makes. The
	// worker only looks at it.
	hostProbeMarker = "/run/oarfish-host-probe"
)

// The exit codes. 0 is a result written; the others write no result, so the
// broker answers ended_without_result.
// The engine operations of the containers plugin (ADR 0019 A1).
const (
	opEnginePlan    = "containers.engine_plan"
	opEngineInstall = "containers.engine_install"
	opEngineRemove  = "containers.engine_remove"
	opMemorySwitch  = "containers.memory_switch_on"
)

const (
	exitOK           = 0
	exitUsage        = 2  // not exactly one argument
	exitUnknownClass = 64 // the class is not one of the closed list
	exitNoRequest    = 65 // no usable request for this class
	exitWrongClass   = 67 // the operation is not carried by this class
	exitNoResult     = 66 // the result could not be written
)

// members are the names a request file may carry.
var members = []string{"v", "op", "class", "correlation_id", "action", "preflight", "managed", "plan", "shields", "engine", "container", "image", "deploy", "settings",
	"root", "path", "after", "hidden", "name", "storage", "change", "share", "shares", "account", "group", "journal", "lines", "ssh", "network", "monitor"}

var classes = []string{"packages", "hostread", "netread", "tailscale", classFiles, classTransfer, classFilesWrite, classHostname, classContainers, classContainersRoot, classContainersDeploy, classContainersSizes, classContainersOwn,
	classStorageRead, classStorageHealth, classStorage, classStorageTools, classShares, classAccounts, classAccountKeys, classBackup, classJournal, classAppsList, classOS, classMonitor, classSSH, classSSHInstall, classNetwork, classNetworkRevert, classNetworkRadio}

// operations is the worker's side of the catalogue: the operations it carries
// and the class of each.
var operations = map[string]string{opBackupCreate: classBackup, opJournalRead: classJournal, opNetworkWifi: "netread", "worker.probe": "hostread", "host.probe": "hostread",
	"tailscale.status": "tailscale", "tailscale.use": "tailscale", "tailscale.login_start": "tailscale",
	"tailscale.up": "tailscale", "tailscale.down": "tailscale", "tailscale.logout": "tailscale",
	"tailscale.adopt": "tailscale", "tailscale.shields_down": "tailscale", "tailscale.shields_up": "tailscale", "tailscale.purge": "packages",
	"tailscale.plan": "packages", "tailscale.install": "packages", "tailscale.remove": "packages",
	opEnginePlan: "packages", opEngineInstall: "packages", opEngineRemove: "packages",
	opMemorySwitch: "packages",
	opFilesRoots:   classFiles, opFilesList: classFiles, opFilesView: classFiles, opFilesRead: classTransfer,
	opFilesMkdir: classFilesWrite, opFilesRename: classFilesWrite, opFilesMove: classFilesWrite, opFilesCopy: classFilesWrite,
	opFilesDelete: classFilesWrite, opFilesCount: classFilesWrite,
	opFilesTrashList: classFilesWrite, opFilesRestore: classFilesWrite, opFilesTrashEmpty: classFilesWrite,
	opFilesUpload: classFilesWrite, opFilesSave: classFilesWrite, opFilesSymlink: classFilesWrite,
	opFilesChmod: classFilesWrite, opFilesPack: classFilesWrite, opFilesUnpack: classFilesWrite,
	opHostnameSet: classHostname, opHostnameRevert: classHostname,
	opStorageDrives: classStorageRead, opStorageHealth: classStorageHealth, opStorageMount: classStorage, opStorageUnmount: classStorage,
	opStorageFormat: classStorage, opStorageArrayCreate: classStorage, opStorageArrayAdd: classStorage, opStorageArrayRemove: classStorage,
	opStorageArrayFormat: classStorage, opStorageArrayCheck: classStorage, opStorageArrayCheckStop: classStorage,
	opStorageToolInstall: classStorageTools,
	opSSHState:           classSSH, opSSHEnable: classSSH, opSSHDisable: classSSH, opSSHPasswordSet: classSSH, opSSHInstall: classSSHInstall,
	opNetworkState: classNetwork, opNetworkDNSSet: classNetwork, opNetworkConfirm: classNetwork,
	opNetworkIPv4Set: classNetwork, opNetworkCable: classNetwork, opNetworkWifiAdd: classNetwork, opNetworkForget: classNetwork,
	opSharesAdd: classShares, opSharesRemove: classShares, opSharesMount: classShares, opSharesUnmount: classShares,
	opAccountUsers: classAccountKeys, opAccountLink: classAccountKeys, opAccountCreate: classAccounts,
	opAccountKeys: classAccountKeys, opAccountKeyAdd: classAccountKeys, opAccountKeyRemove: classAccountKeys,
	opAppsListAccept:  classAppsList,
	opMonitorPlaceSet: classMonitor, opMonitorHistoryStore: classMonitor,
	opOSCheck: classOS, opOSRefresh: classOS, opOSApply: classOS, opOSRepair: classOS,
	// The containers: by the engine of the request, one of two classes.
	opContainersList: classContainers, opContainersSizes: classContainersSizes, opContainersOwnCheck: classContainersSizes,
	opContainersImages: classContainers, opContainersImageRemove: classContainers, opContainersStart: classContainers, opContainersStop: classContainers,
	opContainersRestart: classContainers, opContainersUse: classContainersRoot,
	opContainersSettings: classContainers, opContainersSettingsSet: classContainersDeploy,
	opContainersInspect: classContainers, opContainersLogs: classContainers, opContainersRecover: classContainersDeploy,
	opContainersDeploy: classContainersDeploy, opContainersRemove: classContainers,
	opContainersUpdate: classContainersDeploy, opContainersAutoUpdate: classContainersDeploy, opContainersAutoSet: classContainers, opContainersUpdateBack: classContainersDeploy, opContainersUpdateForget: classContainersDeploy, opContainersRemoveData: classContainersDeploy, opOwnCreate: classContainersDeploy,
	opOwnPlan: classContainersOwn, opOwnSettings: classContainersOwn, opOwnFolders: classContainersOwn, opRegistrySet: classContainersOwn}

func main() {
	os.Exit(run(os.Args[1:], stateDir, hostProbeMarker, productionVendor, productionPackages, time.Now, os.Stderr))
}

// run is main without the process: the state directory, the marker and the
// vendor's locations are parameters so that the tests can use temporary ones. The production call
// passes the constants.
func run(args []string, dir, marker string, ts vendor, pkg packageHost, now func() time.Time, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: oarfish-worker <class>")
		return exitUsage
	}
	class := args[0]
	if !slices.Contains(classes, class) {
		fmt.Fprintln(stderr, "oarfish-worker: unknown class")
		return exitUnknownClass
	}
	// The repeated timer of "Wi-Fi off with cable" runs without a request.
	if class == classNetworkRadio {
		if networkSystem.cableSync() == refusalNetworkFailed {
			return exitNoResult
		}
		return exitOK
	}
	req, err := findRequest(filepath.Join(dir, requestsIn), filepath.Join(dir, resultsOut), class)
	if err != nil {
		fmt.Fprintln(stderr, "oarfish-worker: no request")
		return exitNoRequest
	}
	want := operations[req.Op]
	// Taking a change back runs in a class of its own when the timer does it.
	if req.Op == opNetworkRevert {
		want = classNetwork
		if class == classNetworkRevert {
			want = classNetworkRevert
		}
	}
	if isContainersOp(req.Op) && req.Op != opContainersDeploy && !isUpdateOp(req.Op) && req.Op != opContainersSizes && req.Op != opContainersOwnCheck && req.Op != opContainersRecover && req.Op != opOwnCreate && !isOwnStream(req.Op) {
		want = containersClass(req.Engine)
	}
	if want != class {
		fmt.Fprintln(stderr, "oarfish-worker: operation not carried by this class")
		return exitWrongClass
	}
	// The class containers-own answers on its stream only: what it gets holds
	// secrets (ADR 0023 D and E).
	if isOwnStream(req.Op) {
		out, err := streamOut()
		if err != nil {
			return exitNoResult
		}
		defer out.Close()
		both, ok := out.(io.ReadWriter)
		if !ok {
			return exitNoResult
		}
		ownRequest(pkg, req.Op, both, now())
		return exitOK
	}
	// The class journal answers on its stream only (ADR 0027).
	if req.Op == opJournalRead {
		out, err := streamOut()
		if err != nil {
			return exitNoResult
		}
		defer out.Close()
		both, ok := out.(io.ReadWriter)
		if !ok {
			return exitNoResult
		}
		debug.SetMemoryLimit(journalMemLimit)
		journalRead(*req.Journal, both, runJournalctl, now())
		return exitOK
	}
	// The class backup answers on its stream only, as the writes of Files do.
	if req.Op == opBackupCreate {
		out, err := streamOut()
		if err != nil {
			return exitNoResult
		}
		defer out.Close()
		both, ok := out.(io.ReadWriter)
		if !ok {
			return exitNoResult
		}
		debug.SetMemoryLimit(backupMemLimit)
		hardware, _ := os.Hostname()
		backupCreate(dir, both, hardware, now(), backup.DefaultParams)
		return exitOK
	}
	res := result{V: 1, CorrelationID: req.CorrelationID, Op: req.Op, Class: class, Code: "success",
		CatalogueVersion: catalogueVersion, WorkerVersion: workerVersion}
	if req.Op == "host.probe" {
		refusal, state := hostProbe(req, marker)
		res.Refusal, res.HostState = &refusal, &state
	}
	none := refusalNone
	switch req.Op {
	case opNetworkWifi:
		list := wifiNetworks()
		res.Refusal, res.Wifi = &none, &list
	case "tailscale.status":
		refusal, st := ts.status()
		res.Refusal, res.Tailscale = &refusal, st
	case "tailscale.use":
		refusal := ts.use(req.Preflight)
		res.Refusal = &refusal
	case "tailscale.adopt":
		refusal := ts.adopt(req.Preflight)
		res.Refusal = &refusal
	case "tailscale.login_start", "tailscale.up", "tailscale.down", "tailscale.logout", "tailscale.shields_down", "tailscale.shields_up":
		refusal := ts.control(req.Op, *req.Managed, req.Shields == shieldsDown)
		res.Refusal = &refusal
	case "tailscale.plan", "tailscale.install", "tailscale.remove", "tailscale.purge", opEnginePlan, opEngineInstall, opEngineRemove, opMemorySwitch:
		pkg.phase = phaseWriter(filepath.Join(dir, resultsOut), req.CorrelationID)
		runPackages(pkg, req, &res)
	case opContainersList, opContainersSizes, opContainersOwnCheck, opContainersImages, opContainersImageRemove, opContainersStart, opContainersStop, opContainersRestart, opContainersUse, opContainersDeploy, opContainersRemove, opContainersUpdate, opContainersAutoSet, opContainersAutoUpdate, opContainersUpdateBack, opContainersUpdateForget, opContainersRemoveData, opOwnCreate, opContainersInspect, opContainersLogs, opContainersRecover, opContainersSettings, opContainersSettingsSet:
		// The apps are those of the list in use.
		containerTemplates = appListFrom(dir).templates()
		if req.Engine == engineDocker {
			pkg.logs = tailAsRoot
		}
		if req.Op == opContainersDeploy || isUpdateOp(req.Op) || req.Op == opOwnCreate {
			pkg.phase = phaseWriter(filepath.Join(dir, resultsOut), req.CorrelationID)
		}
		runContainers(pkg, req, &res)
	case opHostnameSet, opHostnameRevert:
		refusal := names.setName(req.Name)
		res.Refusal = &refusal
	case opOSCheck, opOSRefresh, opOSApply, opOSRepair:
		pkg.phase = phaseWriter(filepath.Join(dir, resultsOut), req.CorrelationID)
		runOS(osHost{packageHost: pkg, dir: dir, now: now}, req, &res)
	case opMonitorPlaceSet, opMonitorHistoryStore:
		refusal := monitorStore{h: pkg, source: monitorSource}.run(req.Op, *req.Monitor)
		res.Refusal = &refusal
	case opAppsListAccept:
		refusal := appListFrom(dir).accept()
		res.Refusal = &refusal
	case opSharesAdd, opSharesRemove, opSharesMount, opSharesUnmount:
		refusal := sharesFrom().change(req.Op, *req.Share)
		res.Refusal = &refusal
	case opAccountUsers, opAccountLink, opAccountCreate, opAccountKeys, opAccountKeyAdd, opAccountKeyRemove:
		refusal, facts := accountsHost.change(req.Op, *req.Account)
		res.Refusal, res.Account = &refusal, facts
	case opNetworkState:
		ctx, cancel := context.WithTimeout(context.Background(), networkTimeout)
		defer cancel()
		state := networkSystem.state(ctx)
		res.Refusal, res.Network = &none, &state
	case opNetworkDNSSet, opNetworkConfirm, opNetworkRevert, opNetworkIPv4Set, opNetworkCable, opNetworkWifiAdd, opNetworkForget:
		refusal := networkSystem.change(req.Op, *req.Network)
		res.Refusal = &refusal
	case opSSHState, opSSHEnable, opSSHDisable, opSSHPasswordSet:
		refusal, state := accountsHost.ssh(req.Op, *req.SSH)
		res.Refusal, res.SSH = &refusal, state
	case opSSHInstall:
		ctx, cancel := context.WithTimeout(context.Background(), installDeadline)
		defer cancel()
		refusal := pkg.installSSH(ctx, req.SSH.Login)
		res.Refusal = &refusal
	case opStorageDrives:
		list := storageFrom().look(nil)
		res.Refusal, res.Storage = &none, &list
	case opStorageHealth:
		readings := storageFrom().health()
		res.Refusal, res.Health = &none, &readings
	case opStorageToolInstall:
		ctx, cancel := context.WithTimeout(context.Background(), installDeadline)
		defer cancel()
		refusal := pkg.installTool(ctx, req.Storage.Tool)
		res.Refusal = &refusal
	case opStorageMount, opStorageUnmount, opStorageFormat, opStorageArrayCreate, opStorageArrayAdd, opStorageArrayRemove,
		opStorageArrayFormat, opStorageArrayCheck, opStorageArrayCheckStop:
		refusal, made := storageFrom().change(req.Op, *req.Storage)
		res.Refusal, res.Made = &refusal, made
	case opFilesMkdir, opFilesRename, opFilesMove, opFilesCopy, opFilesDelete, opFilesCount, opFilesTrashList, opFilesRestore, opFilesTrashEmpty, opFilesUpload,
		opFilesSave, opFilesSymlink, opFilesChmod, opFilesPack, opFilesUnpack:
		debug.SetMemoryLimit(filesMemLimit)
		filesWriteRequest(req, streamOut)
	case opFilesRoots, opFilesList, opFilesView, opFilesRead:
		debug.SetMemoryLimit(filesMemLimit)
		src := filesFrom()
		if h, ok := src.(sharing); ok {
			h.allowShares(req.Shares)
		}
		refusal, roots := filesRequest(src, req, streamOut)
		res.Refusal = &refusal
		if req.Op == opFilesRoots {
			res.Roots = &roots
		}
	}
	// A write ends as the owner of the folder, who cannot write into the results
	// folder; its end is on the stream, and there is no result file.
	if isFilesWrite(req.Op) {
		return exitOK
	}
	if err := writeResult(filepath.Join(dir, resultsOut), res); err != nil {
		fmt.Fprintln(stderr, "oarfish-worker: result not written")
		return exitNoResult
	}
	return exitOK
}

// filesFrom and streamOut are the file system and the stream of the file
// operations. Only tests replace them.
var (
	filesFrom = productionFiles
	streamOut = inheritedStream
)

// productionPackages is the system of the device.
var productionPackages = packageHost{stateDir: stateDir, updateDir: updateDir, run: runSystem, answersHTTP: localPage,
	addresses: systemAddresses, rules: systemRules, free: freeBytes}

// runPackages carries the three package operations. Each has its deadline.
func runPackages(h packageHost, req request, res *result) {
	deadline := planDeadline
	switch req.Op {
	case "tailscale.install", opEngineInstall:
		deadline = installDeadline
	case "tailscale.remove", "tailscale.purge", opEngineRemove:
		deadline = removeDeadline
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	var refusal string
	switch req.Op {
	case "tailscale.plan":
		refusal, res.Plan = h.plan(ctx)
	case "tailscale.install":
		refusal = h.install(ctx, req.Plan, req.Preflight)
	case "tailscale.remove":
		var failed bool
		if refusal, failed = h.remove(ctx, req.Preflight); failed {
			res.Code = "failed"
		}
	case "tailscale.purge":
		var failed bool
		if refusal, failed = h.purge(ctx, req.Preflight); failed {
			res.Code = "failed"
		}
	case opEnginePlan:
		refusal, res.Plan = h.enginePlan(ctx)
	case opEngineInstall:
		refusal = h.engineInstall(ctx, req.Plan, req.Preflight)
	case opEngineRemove:
		var failed bool
		if refusal, failed = h.engineRemove(ctx, req.Preflight); failed {
			res.Code = "failed"
		}
	case opMemorySwitch:
		refusal = h.engineMemorySwitch(ctx, req.Preflight)
	}
	res.Refusal = &refusal
}

// phaseWriter names the step a package operation is at, in one word that the
// broker hands on. A word that cannot be written is not an error.
func phaseWriter(dir, cid string) func(string) {
	return func(word string) {
		_ = os.WriteFile(filepath.Join(dir, cid+".phase"), []byte(word), 0o666)
	}
}

// request is the file of the broker. Action belongs to host.probe only, Managed
// to it and to login_start, up, down, logout, shields_down and shields_up; Preflight to host.probe, tailscale.use, .install and .remove; Plan to
// tailscale.install; Shields (the kept shield, up or down) to login_start and up;
// Root, Path, After and Hidden to the file operations.
type request struct {
	V             int    `json:"v"`
	Op            string `json:"op"`
	Class         string `json:"class"`
	CorrelationID string `json:"correlation_id"`
	Action        string `json:"action,omitempty"`
	Preflight     string `json:"preflight,omitempty"`
	Managed       *bool  `json:"managed,omitempty"`
	Plan          string `json:"plan,omitempty"`
	// Group: os.apply, which also has Plan.
	Group   string       `json:"group,omitempty"`
	Monitor *monitorWork `json:"monitor,omitempty"`
	Journal *journalWork `json:"journal"`
	// Engine: the engine operations; the one engine of the MVP.
	Engine string `json:"engine,omitempty"`
	// Container: the id of a lifecycle step.
	Container string `json:"container,omitempty"`
	// Lines: containers.logs.
	Lines int `json:"lines,omitempty"`
	// Auto: containers.auto_set.
	Auto bool `json:"auto,omitempty"`
	// Image: the id of an image to remove.
	Image string `json:"image,omitempty"`
	// Deploy: the choice of a deploy.
	Deploy *deployChoice `json:"deploy,omitempty"`
	// Settings: containers.settings_set.
	Settings *appsettings.Settings `json:"settings,omitempty"`
	Shields  string                `json:"shields,omitempty"`
	Root     string                `json:"root,omitempty"`
	Path     string                `json:"path,omitempty"`
	After    string                `json:"after,omitempty"`
	Hidden   bool                  `json:"hidden,omitempty"`
	// Name: the device name to set (system.hostname_set, .hostname_revert).
	Name string `json:"name,omitempty"`
	// Storage: the drives and choices of a change of storage.
	Storage *storageRequest `json:"storage,omitempty"`
	// Change: what a write of Files does (F3); its action is the operation's.
	Change *changeWork `json:"change,omitempty"`
	// Share: the operations of network shares. Shares: the mounted shares, for
	// the operations of files.
	Share  *shareRequest `json:"share,omitempty"`
	Shares []string      `json:"shares,omitempty"`
	// Account: the operations on the user of the hardware (ADR 0021).
	Account *accountRequest `json:"account,omitempty"`
	// SSH: the operations of SSH access (ADR 0028 W7).
	SSH *sshRequest `json:"ssh,omitempty"`
	// Network: the operations of the network settings (ADR 0028).
	Network *networkRequest `json:"network,omitempty"`
}

// result is the file of the worker. The members are fixed per operation:
// host.probe adds refusal and host_state, tailscale.use adds refusal,
// tailscale.status adds refusal and, when it refused nothing, tailscale;
// the package operations add refusal, and tailscale.plan adds plan when it
// refused nothing. The file operations add refusal, and files.roots adds roots.
// The storage operations add refusal; storage.drives adds storage,
// storage.health health, and a change that made a volume made.
type result struct {
	V                int                    `json:"v"`
	CorrelationID    string                 `json:"correlation_id"`
	Op               string                 `json:"op"`
	Class            string                 `json:"class"`
	Code             string                 `json:"code"`
	CatalogueVersion int                    `json:"catalogue_version"`
	WorkerVersion    string                 `json:"worker_version"`
	Refusal          *string                `json:"refusal,omitempty"`
	HostState        *string                `json:"host_state,omitempty"`
	Tailscale        *tailscaleStatus       `json:"tailscale,omitempty"`
	Plan             *packagePlan           `json:"plan,omitempty"`
	Roots            *[]string              `json:"roots,omitempty"`
	Storage          *driveList             `json:"storage,omitempty"`
	Health           *[]driveHealth         `json:"health,omitempty"`
	Made             *storageMade           `json:"made,omitempty"`
	Containers       *containerList         `json:"containers,omitempty"`
	Sizes            *[]containerSize       `json:"sizes,omitempty"`
	OwnImages        *[]ownImage            `json:"own_images,omitempty"`
	Images           *[]imageRow            `json:"images,omitempty"`
	Details          *containerview.Details `json:"details,omitempty"`
	Log              *containerview.Log     `json:"log,omitempty"`
	Settings         *appsettings.View      `json:"settings,omitempty"`
	Account          *accountResult         `json:"account,omitempty"`
	Wifi             *[]wifiNetwork         `json:"wifi,omitempty"`
	// SSH: the operations of the class ssh, when nothing was refused.
	SSH *sshState `json:"ssh,omitempty"`
	// Network: network.state, when nothing was refused.
	Network *networkState `json:"network,omitempty"`
}

var errNoRequest = errors.New("no request")

// findRequest picks the request of this class: of the files <cid>.json in the
// requests folder that are regular, private, small, strict and of this class,
// and that have no result yet, the newest. The broker lets one worker of a
// class run at a time, so there is one; the newest wins when an earlier start
// failed after its request was written.
func findRequest(reqDir, resDir, class string) (request, error) {
	ents, err := os.ReadDir(reqDir)
	if err != nil {
		return request{}, errNoRequest
	}
	var best request
	var bestTime time.Time
	found := false
	for _, e := range ents {
		n := e.Name()
		if len(n) != cidLength+5 || n[cidLength:] != ".json" || !lowerHex(n[:cidLength]) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(resDir, n)); err == nil {
			continue // has its result already
		}
		r, mod, err := readRequest(filepath.Join(reqDir, n), n[:cidLength])
		if err != nil || r.Class != class {
			continue
		}
		if !found || mod.After(bestTime) {
			best, bestTime, found = r, mod, true
		}
	}
	if !found {
		return request{}, errNoRequest
	}
	return best, nil
}

func lowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// readRequest reads and checks one request file: a regular file, no link, no
// access for group or others, at most maxFileBytes, the known members each once
// and written exactly (no case variant, no repeat),
// v 1, and the correlation id equal to the file name.
func readRequest(path, cid string) (request, time.Time, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return request{}, time.Time{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 || fi.Size() > maxFileBytes {
		return request{}, time.Time{}, errNoRequest
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil || len(data) > maxFileBytes {
		return request{}, time.Time{}, errNoRequest
	}
	if !strictMembers(data) {
		return request{}, time.Time{}, errNoRequest
	}
	var r request
	if json.Unmarshal(data, &r) != nil {
		return request{}, time.Time{}, errNoRequest
	}
	if r.V != 1 || r.CorrelationID != cid || r.Op == "" || r.Class == "" {
		return request{}, time.Time{}, errNoRequest
	}
	// The members of host.probe are there for it and for nothing else;
	// tailscale.use, .install and .remove have the preflight id, .install the
	// plan id too.
	probe := r.Op == "host.probe"
	control := r.Op == "tailscale.login_start" || r.Op == "tailscale.up" || r.Op == "tailscale.down" || r.Op == "tailscale.logout" ||
		r.Op == "tailscale.shields_down" || r.Op == "tailscale.shields_up"
	shields := r.Op == "tailscale.login_start" || r.Op == "tailscale.up"
	withPath := r.Op == opFilesList || r.Op == opFilesView || r.Op == opFilesRead || isFilesWrite(r.Op)
	named := r.Op == opHostnameSet || r.Op == opHostnameRevert
	switch {
	case (r.Monitor != nil) != (r.Op == opMonitorPlaceSet || r.Op == opMonitorHistoryStore), r.Monitor != nil && !r.Monitor.valid(r.Op):
		return request{}, time.Time{}, errNoRequest
	case (r.Share != nil) != strings.HasPrefix(r.Op, "shares."), r.Share != nil && !r.Share.valid():
		return request{}, time.Time{}, errNoRequest
	case (r.Network != nil) != isNetworkOp(r.Op), r.Network != nil && !r.Network.valid(r.Op):
		return request{}, time.Time{}, errNoRequest
	case (r.SSH != nil) != isSSHOp(r.Op), r.SSH != nil && !r.SSH.valid(r.Op):
		return request{}, time.Time{}, errNoRequest
	case (r.Account != nil) != isAccountOp(r.Op), r.Account != nil && !r.Account.valid(r.Op):
		return request{}, time.Time{}, errNoRequest
	case r.Shares != nil && !strings.HasPrefix(r.Op, "files."):
		return request{}, time.Time{}, errNoRequest
	case (r.Change != nil) != isFilesWrite(r.Op):
		return request{}, time.Time{}, errNoRequest
	case (r.Storage != nil) != (strings.HasPrefix(r.Op, "storage.") && r.Op != opStorageDrives && r.Op != opStorageHealth):
		return request{}, time.Time{}, errNoRequest
	case (r.Journal != nil) != (r.Op == opJournalRead), r.Journal != nil && !r.Journal.valid():
		return request{}, time.Time{}, errNoRequest
	case (r.Name != "") != named:
		return request{}, time.Time{}, errNoRequest
	case (r.Root != "") != withPath, r.Path != "" && !withPath, (r.After != "" || r.Hidden) && r.Op != opFilesList:
		return request{}, time.Time{}, errNoRequest
	case (r.Shields != "") != shields, shields && r.Shields != shieldsUp && r.Shields != shieldsDown:
		return request{}, time.Time{}, errNoRequest
	case (r.Engine != "") != (isEngineRequest(r.Op) || isContainersOp(r.Op)),
		isEngineRequest(r.Op) && r.Engine != engineRef,
		isContainersOp(r.Op) && r.Engine != engineRef && r.Engine != engineDocker,
		r.Op == opContainersUse && r.Engine != engineDocker:
		return request{}, time.Time{}, errNoRequest
	case (r.Deploy != nil) != (r.Op == opContainersDeploy), r.Deploy != nil && !r.Deploy.valid(),
		(r.Op == opContainersRecover || r.Op == opContainersDeploy || r.Op == opContainersRemove || r.Op == opContainersAutoSet || isUpdateOp(r.Op) || r.Op == opContainersSizes || r.Op == opContainersOwnCheck || r.Op == opContainersImages || r.Op == opContainersImageRemove || r.Op == opOwnCreate || r.Op == opContainersSettings || isOwnStream(r.Op)) && r.Engine != engineRef:
		return request{}, time.Time{}, errNoRequest
	case (r.Settings != nil) != (r.Op == opContainersSettingsSet), r.Settings != nil && !r.Settings.Valid():
		return request{}, time.Time{}, errNoRequest
	case (r.Image != "") != (r.Op == opContainersImageRemove), r.Image != "" && !reContainerID.MatchString(r.Image):
		return request{}, time.Time{}, errNoRequest
	case r.Auto && r.Op != opContainersAutoSet:
		return request{}, time.Time{}, errNoRequest
	case (r.Lines != 0) != (r.Op == opContainersLogs), r.Lines != 0 && !slices.Contains(containerview.LineCounts, r.Lines):
		return request{}, time.Time{}, errNoRequest
	case (r.Container != "") != (isLifecycleOp(r.Op) || r.Op == opContainersRemove || r.Op == opContainersAutoSet || isUpdateOp(r.Op) || r.Op == opContainersInspect || r.Op == opContainersLogs || r.Op == opContainersSettings), r.Container != "" && !reContainerID.MatchString(r.Container):
		return request{}, time.Time{}, errNoRequest
	case (r.Action != "") != probe, (r.Managed != nil) != (probe || control),
		(r.Preflight != "") != (probe || r.Op == "tailscale.use" || r.Op == "tailscale.adopt" || r.Op == "tailscale.install" || r.Op == "tailscale.remove" || r.Op == "tailscale.purge" || r.Op == opEngineInstall || r.Op == opEngineRemove || r.Op == opMemorySwitch || r.Op == opContainersUse),
		(r.Plan != "") != (r.Op == "tailscale.install" || r.Op == opEngineInstall || r.Op == opOwnCreate || r.Op == opOSApply),
		(r.Group != "") != (r.Op == opOSApply), r.Group != "" && r.Group != osGroupSecurity && r.Group != osGroupAll && r.Group != osGroupTailscale && r.Group != osGroupKernel:
		return request{}, time.Time{}, errNoRequest
	}
	return r, fi.ModTime(), nil
}

// isEngineRequest: the operations that carry the member engine.
func isEngineRequest(op string) bool {
	return op == opEnginePlan || op == opEngineInstall || op == opEngineRemove || op == opMemorySwitch
}

// strictMembers checks the top level of the request the way the broker's reader
// does, closing the two gaps of encoding/json: a member name matches without
// regard to letter case, and the last of two equal names wins. It accepts one
// object whose member names are among the known ones, each exactly as written
// and at most once, and nothing after it. The values are checked by the decode
// that follows and by readRequest.
func strictMembers(data []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for dec.More() {
		t, err := dec.Token()
		name, ok := t.(string)
		if err != nil || !ok || !slices.Contains(members, name) || seen[name] {
			return false
		}
		seen[name] = true
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			return false
		}
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}

// writeResult writes <cid>.json atomically: a temporary file created with
// O_EXCL (the folder's group comes from its setgid bit and the mode from the
// unit's UMask=0027), synced, renamed into place, and the folder synced. A
// result that exists already is never replaced: one result per correlation id.
func writeResult(dir string, r result) error {
	final := filepath.Join(dir, r.CorrelationID+".json")
	if _, err := os.Lstat(final); err == nil {
		return errors.New("result exists")
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := filepath.Join(dir, "."+r.CorrelationID+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
