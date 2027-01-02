// The operations on the containers of an engine (ADR 0019 C4). The broker takes
// an engine of a closed list and, for a step, the id of a container, and never
// a name, an image or a command. The class containers runs the engine's program
// as the engine's user; the worker lists again before it acts.

package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/applist"
	"github.com/swingstate/oarfish/backend/internal/containerview"
	"github.com/swingstate/oarfish/backend/internal/sticks"
)

const (
	opContainersList = "containers.list"
	// opContainersSizes adds up the room the containers take, in a class of its
	// own so that it holds up nothing (ADR 0019 A16).
	opContainersSizes = "containers.sizes"
	// opContainersOwnCheck asks the registries whether the tag of an own
	// container names another image now (ADR 0031 M6).
	opContainersOwnCheck = "containers.own_check"
	// The images Podman keeps, and removing one that nothing uses (A18).
	opContainersImages      = "containers.images"
	opContainersImageRemove = "containers.image_remove"

	opContainersStart   = "containers.start"
	opContainersStop    = "containers.stop"
	opContainersRestart = "containers.restart"

	// A template is deployed by a class with time for a download; the answer
	// is accepted and op.status follows it. Only what Oarfish deployed is
	// removed (ADR 0019 A8).
	opContainersDeploy = "containers.deploy"
	// The settings of an app that is set up (ADR 0019 A30): reading them and
	// changing them, which makes its container anew.
	opContainersSettings    = "containers.settings"
	opContainersSettingsSet = "containers.settings_set"
	opContainersRemove      = "containers.remove"
	opContainersUpdate      = "containers.update"
	// Automatic updates (ADR 0031 M7): a person's consent for one app, and
	// the update the scheduler asks for. Both need the plugin monitor.
	opContainersAutoSet    = "containers.auto_set"
	opContainersAutoUpdate = "containers.auto_update"
	// Back to the version before the last update, and deleting that version
	// (ADR 0023 B2).
	opContainersUpdateBack   = "containers.update_back"
	opContainersUpdateForget = "containers.update_forget"
	opContainersRemoveData   = "containers.remove_data"

	opContainersUse = "containers.engine_use"

	// The settings and the end of the log of one container (ADR 0019 A21):
	// content, so they need the administration mode.
	opContainersInspect = "containers.inspect"
	opContainersLogs    = "containers.logs"
	// Finishing an update a power cut left open (A22): the service asks when
	// it starts; no argument, and nothing happens without such a record.
	opContainersRecover = "containers.recover"

	classContainers     = "containers"
	classContainersRoot = "containers-root"
	// classContainersDeploy is the class containers with time for a download.
	classContainersDeploy = "containers-deploy"
	classContainersSizes  = "containers-sizes"
	// classContainersOwn has the socket of the service (own.go).
	classContainersOwn = "containers-own"

	// dockerRef is the ref of Docker in the software table and the ledger,
	// dockerProgram the program the root class runs.
	dockerRef     = "docker"
	dockerProgram = "/usr/bin/docker"

	capContainerRead    = "container.read"
	capContainerControl = "container.control"
	capContainerDeploy  = "container.deploy"

	containersPerMinute = 20
	ownChecksPerMinute  = 2 // each one asks the registries
	maxRestarts         = 1 << 20
	// stepsPerContainer: at most this many steps a minute on one container.
	stepsPerContainer = 6
	// The folder of the worker's records of apps, and the most one holds.
	appsFolderName = "apps"
	maxRecordFile  = 512 << 10
	// readsPerContainer: at most this many looks at one container a minute.
	readsPerContainer = 12

	maxContainers    = 64
	maxContainerList = 32 << 10
	// maxLogResult holds the lines of containerview.MaxEncoded and the rest.
	maxLogResult = containerview.MaxEncoded + 4<<10
)

const (
	codeEngineMissing code = "engine_not_installed"
	codeEngineOutput  code = "engine_output_invalid"
	codeEngineFailed  code = "engine_cli_failed"
	codeContainerGone code = "container_gone"
	codeNoMemoryLimit code = "memory_limit_unavailable"
	codeImageDownload code = "image_download_failed"
	codeAppFolder     code = "app_folder_unusable"
	codeAppDataKept   code = "app_data_kept"
	codeHardwareSmall code = "hardware_too_small"
	codeAppSetup      code = "app_setup_failed"
	// An update (ADR 0023 B): the old version runs again, or neither does.
	codeUpdateRolledBack code = "update_rolled_back"
	codeUpdateFailed     code = "update_failed"
	codeAccountRequired  code = "account_required"
	codeDNSExists        code = "dns_app_exists"
	codeStickMissing     code = "stick_missing"
	// An automatic update (ADR 0031 M7).
	codeAutoNotAllowed code = "auto_not_allowed"
	codeVersionRefused code = "version_refused"
	codeAppStopped     code = "app_stopped"
	codeVarLocked      code = "variable_locked"
	codeFolderLocked   code = "folder_locked"
	codeFolderMissing  code = "folder_missing"
)

// containersRefusals are the refusals a worker may give for these operations.
var containersRefusals = []code{codeEngineMissing, codeEngineOutput, codeEngineFailed, codeContainerGone, codeHostChanged}

// deployRefusals are the further refusals of a deploy.
var deployRefusals = append(slices.Clone(ownRefusals), codeUpdateRolledBack, codeUpdateFailed, codeAccountRequired, codeNotEnoughSpace, codeHostPortInUse, codeNoMemoryLimit, codeAlreadyInState, codeImageDownload, codeAppFolder, codeHardwareSmall, codeAppSetup, codeDNSExists, codeStickMissing, codeAutoNotAllowed, codeVersionRefused, codeAppStopped, codeVarLocked, codeFolderLocked, codeFolderMissing)

// The closed lists of a choice; the worker holds the same ones and the
// templates themselves. The apps are those of the app list (ADR 0023).
var (
	deployTemplates = applist.FloorIDs()
	deployLogMB     = []int{1, 5, 10, 50}
	deployMinFreeGB = []int{1, 2, 5, 10}
)

const (
	firstDeployPort = 8080
	lastDeployPort  = 8099
)

// deployChoice is what a person chose.
type deployChoice struct {
	Template  string `json:"template"`
	Port      int    `json:"port"`
	LogMB     int    `json:"log_mb"`
	MinFreeGB int    `json:"min_free_gb"`
	Place     string `json:"place,omitempty"`
	Host      string `json:"host,omitempty"`
	Email     string `json:"email,omitempty"`
	Password  string `json:"password,omitempty"`
	User      string `json:"user,omitempty"`
	Stick     string `json:"stick,omitempty"`
}

// decodeDeploy takes the four members with values of the lists, and the place
// of the data when it is not the system card.
func decodeDeploy(raw []byte) (*deployChoice, bool) {
	m, err := strictMembers(raw, []string{"template", "port", "log_mb", "min_free_gb", "place", "host", "email", "password", "user", "stick"})
	var c deployChoice
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return nil, false
	}
	return &c, slices.Contains(deployTemplates, c.Template) && c.Port >= firstDeployPort && c.Port <= lastDeployPort &&
		slices.Contains(deployLogMB, c.LogMB) && slices.Contains(deployMinFreeGB, c.MinFreeGB) &&
		c.validParts(m)
}

// validParts: the four members, the place when it is not the system card, and
// for Safebucket the address and the first account, for PhotoPrism and
// Paperless-ngx the user name and password, and for LibreChat additionally
// the e-mail address of the first account.
func (c deployChoice) validParts(m map[string]json.RawMessage) bool {
	n := 4
	if c.Place != "" {
		if !rePlace.MatchString(c.Place) {
			return false
		}
		n++
	}
	if c.Template == "safebucket" {
		if !reAppHost.MatchString(c.Host) || !reAppEmail.MatchString(c.Email) || !reAppPassword.MatchString(c.Password) {
			return false
		}
		n += 3
	}
	if c.Template == "photoprism" || c.Template == "paperless-ngx" {
		if !reAppUser.MatchString(c.User) || !reAppPassword.MatchString(c.Password) {
			return false
		}
		n += 2
	}
	if c.Template == "affine" && len(c.Password) > 32 {
		return false
	}
	if c.Template == "librechat" || c.Template == "affine" {
		if !reAppUser.MatchString(c.User) || !reAppEmail.MatchString(c.Email) || !reAppPassword.MatchString(c.Password) {
			return false
		}
		n += 3
	}
	if c.Stick != "" {
		if _, _, _, _, ok := sticks.Parts(c.Stick); !ok || c.Template != "home-assistant" {
			return false
		}
		n++
	}
	return len(m) == n
}

var (
	reAppHost     = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	reAppEmail    = regexp.MustCompile(`^[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,185}$`)
	reAppPassword = regexp.MustCompile(`^[!-~]{12,72}$`)
	reAppUser     = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,31}$`)
)

// rePlace is a volume name of the storage (ADR 0018).
var rePlace = regexp.MustCompile(`^[a-z][a-z0-9]{0,10}$`)

var reContainerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// isUpdateOp: an update, the two steps on the version before it, and removing
// an app with its data: they run beside the request.
func isUpdateOp(op string) bool {
	return op == opContainersUpdate || op == opContainersAutoUpdate || op == opContainersUpdateBack || op == opContainersUpdateForget || op == opContainersRemoveData || op == opContainersSettingsSet
}

func isContainersOp(op string) bool {
	return isOwnOp(op) || isReadOp(op) || op == opContainersSettings || op == opContainersRecover || op == opContainersList || op == opContainersSizes || op == opContainersOwnCheck || op == opContainersImages || op == opContainersImageRemove || op == opContainersUse || op == opContainersDeploy || op == opContainersRemove || op == opContainersAutoSet || isUpdateOp(op) || isLifecycleOp(op)
}

// containerEngines is the closed list of engines of the containers operations.
var containerEngines = []string{podmanRef, dockerRef}

// containersOpClass is the class that carries an operation on an engine.
func containersOpClass(op, engine string) string {
	switch {
	case op == opContainersSizes || op == opContainersOwnCheck:
		return classContainersSizes
	case isOwnStream(op):
		return classContainersOwn
	case op == opRegistryList || op == opRegistryRemove:
		return classBroker
	}
	if engine == dockerRef {
		return classContainersRoot
	}
	return classContainers
}

// isReadOp: reading the content of one container.
func isReadOp(op string) bool { return op == opContainersInspect || op == opContainersLogs }

func isLifecycleOp(op string) bool {
	return op == opContainersStart || op == opContainersStop || op == opContainersRestart
}

// containerRow is one container of the list; containerList the member
// containers of an answer and of a worker's result.
type containerRow struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
	State string `json:"state"`
	// Template and Port: set for a container Oarfish deployed.
	Template string `json:"template,omitempty"`
	Port     int    `json:"port,omitempty"`
	// HTTPS: the service answers HTTPS on that port (ADR 0012 A10).
	HTTPS bool `json:"https,omitempty"`
	// Own: the name of an own container (ADR 0023 D).
	Own string `json:"own,omitempty"`
	// What a running container uses (ADR 0019 A14).
	MemoryKiB  int64 `json:"memory_kib,omitempty"`
	CPUPercent int   `json:"cpu_percent,omitempty"`
	// Update: the app list has another version of this app.
	Update bool `json:"update,omitempty"`
	// Current: it runs the version the app list has.
	Current bool `json:"current,omitempty"`
	// Previous: the version before the last update is kept.
	Previous bool `json:"previous,omitempty"`
	// Settable: its settings can be changed.
	Settable bool `json:"settable,omitempty"`
	// PartID: the second container of an app.
	PartID  string   `json:"part_id,omitempty"`
	PartIDs []string `json:"part_ids,omitempty"`
	// Health, Restarts, Expected (it should run, ADR 0019 A27) and PartDown
	// of an app (ADR 0031 M6).
	Health   string `json:"health,omitempty"`
	Restarts int    `json:"restarts,omitempty"`
	Expected bool   `json:"expected,omitempty"`
	PartDown bool   `json:"part_down,omitempty"`
	// Auto: a person allowed automatic updates; Held: the version of the
	// list is not installed by itself (ADR 0031 M7).
	Auto bool `json:"auto,omitempty"`
	Held bool `json:"held,omitempty"`
}

// containerImage is one image Podman keeps (ADR 0019 A18).
type containerImage struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Version string   `json:"version,omitempty"`
	SizeKiB int64    `json:"size_kib"`
	Used    []string `json:"used,omitempty"`
	Kept    bool     `json:"kept,omitempty"`
}

func validImages(l *[]containerImage) bool {
	if l == nil || *l == nil || len(*l) > maxContainers {
		return false
	}
	return !slices.ContainsFunc(*l, func(i containerImage) bool {
		return !reContainerID.MatchString(i.ID) || i.SizeKiB < 0 || i.SizeKiB > 1<<42 || len(i.Name) > 4*200 || len(i.Version) > 4*40 ||
			len(i.Used) > maxContainers || slices.ContainsFunc(i.Used, func(id string) bool { return !reContainerID.MatchString(id) })
	})
}

// containerSize is the room one container takes (ADR 0019 A16).
type containerSize struct {
	ID      string `json:"id"`
	AppKiB  int64  `json:"app_kib"`
	DataKiB *int64 `json:"data_kib,omitempty"`
	Folder  string `json:"folder,omitempty"`
	// ImageKiB and Version: the image alone, and the version it says it has.
	ImageKiB int64  `json:"image_kib,omitempty"`
	Version  string `json:"version,omitempty"`
	// PreviousKiB: the kept version before the last update.
	PreviousKiB *int64 `json:"previous_kib,omitempty"`
}

// reAppFolder is the one form of an app's own folder.
var reAppFolder = regexp.MustCompile(`^(?:/srv|/mnt/[a-z][a-z0-9]{0,10})/oarfish-apps/(?:[a-z][a-z-]{0,30}|own-[a-z0-9-]{1,32})$`)

// ownImage is what containers.own_check says of one own container: whether
// its tag names the image it runs, another one, or that this cannot be told.
type ownImage struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

var ownImageStates = []string{"current", "newer", "pinned", "unknown"}

func validOwnImages(l *[]ownImage) bool {
	return l != nil && *l != nil && len(*l) <= maxContainers && !slices.ContainsFunc(*l, func(o ownImage) bool {
		return !reOwnName.MatchString(o.Name) || !slices.Contains(ownImageStates, o.State)
	})
}

func validSizes(l *[]containerSize) bool {
	if l == nil || *l == nil || len(*l) > maxContainers {
		return false
	}
	bad := func(n int64) bool { return n < 0 || n > 1<<42 }
	return !slices.ContainsFunc(*l, func(s containerSize) bool {
		return !reContainerID.MatchString(s.ID) || bad(s.AppKiB) || s.DataKiB != nil && bad(*s.DataKiB) || s.PreviousKiB != nil && bad(*s.PreviousKiB) || bad(s.ImageKiB) || len(s.Version) > 4*40 ||
			s.Folder != "" && !reAppFolder.MatchString(s.Folder)
	})
}

type containerList struct {
	Rows  []containerRow `json:"rows"`
	More  bool           `json:"more"`
	Marks []appMark      `json:"marks,omitempty"`
}

// appMark is one "Verified" mark of the app list (ADR 0023 C).
type appMark struct {
	Template string `json:"template"`
	Board    string `json:"board"`
	System   string `json:"system"`
	Oarfish  string `json:"oarfish"`
	Date     string `json:"date"`
}

const maxAppMarks = 64

func (m appMark) valid() bool {
	short := func(s string) bool { return s != "" && len(s) <= 256 }
	return slices.Contains(deployTemplates, m.Template) && short(m.Board) && short(m.System) && short(m.Oarfish) && len(m.Date) == len("2006-01-02")
}

var containerStates = []string{"created", "running", "paused", "restarting", "removing", "exited", "dead", "stopped", "other"}

func (l *containerList) valid() bool {
	if l == nil || l.Rows == nil || len(l.Rows) > maxContainers || len(l.Marks) > maxAppMarks ||
		slices.ContainsFunc(l.Marks, func(m appMark) bool { return !m.valid() }) {
		return false
	}
	for _, r := range l.Rows {
		if !reContainerID.MatchString(r.ID) || !slices.Contains(containerStates, r.State) || len(r.Name) > 4*64 || len(r.Image) > 4*200 ||
			r.Template != "" && !slices.Contains(deployTemplates, r.Template) || !r.validPort() || r.HTTPS && (r.Template == "" || r.Port == 0) || r.Own != "" && (r.Template != "" || !reOwnName.MatchString(r.Own)) ||
			r.MemoryKiB < 0 || r.MemoryKiB > 1<<40 || r.CPUPercent < 0 || r.CPUPercent > 100*1024 ||
			r.Update && r.Template == "" || r.Current && (r.Template == "" || r.Update) || r.Health != "" && !slices.Contains(containerview.HealthWords, r.Health) || r.Restarts < 0 || r.Restarts > maxRestarts || r.Expected && r.Template == "" && r.Own == "" || r.PartDown && !r.Expected || (r.Auto || r.Held) && r.Template == "" ||
			r.Previous && r.Template == "" && r.Own == "" || r.Settable && r.Template == "" || r.PartID != "" && !reContainerID.MatchString(r.PartID) ||
			len(r.PartIDs) > 3 || slices.ContainsFunc(r.PartIDs, func(id string) bool { return !reContainerID.MatchString(id) }) {
			return false
		}
	}
	return true
}

// validPort: an app of the list has a port of its range, an own container any
// port a person may choose, any other container none.
func (r containerRow) validPort() bool {
	switch {
	case r.Port == 0:
		return true
	case r.Own != "":
		return r.Port >= 1024 && r.Port <= 65535
	}
	return r.Template != "" && r.Port >= firstDeployPort && r.Port <= lastDeployPort
}

// containersOp runs a list or a step. The engine has to be one Oarfish set up.
func (b *broker) containersOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + containersOpClass(req.Op, req.Engine)
	if req.Op == opContainersUse && req.Engine != dockerRef {
		return answer{Code: codeBadRequest}
	}
	// A template goes into Podman only, and only from there is one removed;
	// sizes are read of Podman only.
	if (req.Op == opContainersDeploy || req.Op == opContainersRemove || req.Op == opContainersAutoSet || isUpdateOp(req.Op) || req.Op == opContainersRecover || req.Op == opContainersSizes || req.Op == opContainersOwnCheck || req.Op == opContainersImages || req.Op == opContainersImageRemove || req.Op == opContainersSettings || isOwnOp(req.Op)) && req.Engine != podmanRef {
		return answer{Code: codeBadRequest}
	}
	// changes: the operations that write the record and need a grant.
	changes := isReadOp(req.Op) || req.Op == opContainersSettings || req.Op == opContainersRecover || isLifecycleOp(req.Op) || req.Op == opContainersImageRemove || req.Op == opContainersUse || req.Op == opContainersDeploy || req.Op == opContainersRemove || req.Op == opContainersAutoSet || isUpdateOp(req.Op) || isOwnOp(req.Op) && req.Op != opRegistryList
	done := func(a answer) answer {
		if changes {
			b.recordWorker(req, target, a.Code)
		} else {
			b.recordFailed(req, b.rec.reject(req.Op, target, "-", a.Code))
		}
		return a
	}
	capability := capContainerRead
	var proof func() code
	if changes {
		capability = capContainerControl
		if req.Op == opContainersDeploy || req.Op == opContainersRemove || req.Op == opContainersImageRemove || req.Op == opContainersAutoSet || req.Op == opContainersSettings || isUpdateOp(req.Op) {
			capability = capContainerDeploy
		}
		if isReadOp(req.Op) {
			capability = capContainerRead
		}
		if req.Op == opContainersRecover {
			capability = capContainerDeploy
		}
		if own, ok := ownCapability[req.Op]; ok {
			capability = own
		}
		// The update nobody clicks has no grant: the consent stored by root
		// stands for it, and the worker looks at it.
		if req.Op != opContainersRecover && req.Op != opContainersAutoUpdate {
			proof = func() code { return b.requireGrant(req) }
		}
	}
	held := func() code {
		b.ledgerMu.Lock()
		defer b.ledgerMu.Unlock()
		entries, err := b.readLedger()
		if err != nil {
			return codeHostUnknown
		}
		i := packageEntry(entries, req.Engine)
		switch {
		case req.Op == opContainersUse:
			if i >= 0 {
				return codeAlreadyInState
			}
		case req.Engine == dockerRef:
			if i < 0 {
				return codeHostUseNotConfirmed
			}
		case i < 0 || entries[i].State != string(hostManaged):
			return codeHostNotManaged
		}
		return ""
	}
	if req.Op == opContainersOwnCheck {
		if req.Plugin != "containers" {
			return done(answer{Code: codeCapabilityNotGranted})
		}
		if code := b.checkMonitor(req); code != "" {
			return done(answer{Code: code})
		}
	}
	// Plugin off means off here too, looked at before anything starts. A
	// consent can be taken back without it.
	if req.Op == opContainersAutoUpdate || req.Op == opContainersAutoSet && req.Auto {
		if req.Plugin != "containers" {
			return done(answer{Code: codeCapabilityNotGranted})
		}
		if code := b.checkMonitor(req); code != "" {
			return done(answer{Code: code})
		}
	}
	if code := b.checkForPlugin(req, capability, held, proof); code != "" {
		return done(answer{Code: code})
	}
	slot, most := req.Op+":"+req.Engine, containersPerMinute
	if isLifecycleOp(req.Op) || req.Op == opContainersRemove || req.Op == opContainersAutoSet || isUpdateOp(req.Op) {
		slot, most = req.Op+":"+req.Container, stepsPerContainer
	}
	if req.Op == opContainersOwnCheck {
		most = ownChecksPerMinute
	}
	if req.Op == opContainersImageRemove {
		slot, most = req.Op+":"+req.Image, stepsPerContainer
	}
	if isReadOp(req.Op) || req.Op == opContainersSettings {
		slot, most = req.Op+":"+req.Container, readsPerContainer
	}
	// Nothing was left open: no worker, and nothing for the record.
	if req.Op == opContainersRecover && !b.updateLeftOpen() {
		return answer{Code: codeSuccess}
	}
	if ok, wait := b.takeNamedSlot(slot, most); !ok {
		return done(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	switch req.Op {
	case opRegistryList:
		return done(b.registryList())
	case opRegistryRemove:
		return done(b.registryRemove(req.ID))
	}
	if b.packageRunning() {
		return done(answer{Code: codeOSBusy})
	}
	// An image that a running setup has just downloaded has no container yet.
	if req.Op == opContainersImageRemove {
		for _, name := range []string{classContainersDeploy, classContainersOwn} {
			if running, ok := b.unitRunning(workerUnit(name)); !ok {
				return done(answer{Code: codeInternal})
			} else if running {
				return done(answer{Code: codeOSBusy})
			}
		}
	}
	if isOwnStream(req.Op) {
		a := b.startOwn(req)
		if a.Code == codeAccepted {
			b.recordWorkerStart(req, target)
			return a
		}
		return done(a)
	}
	if isDeployOp(req.Op) {
		a := b.startDeploy(req)
		if a.Code == codeAccepted {
			b.recordWorkerStart(req, "worker/"+classContainersDeploy)
			return a
		}
		return done(a)
	}
	res, refusal := b.runContainers(req)
	if refusal != "" {
		return done(answer{Code: refusal})
	}
	if req.Op == opContainersUse {
		return done(b.applyEngineUse(req))
	}
	return done(answer{Code: codeSuccess, Containers: res.Containers, Sizes: res.Sizes, OwnImages: res.OwnImages, Images: res.Images, Details: res.Details, Log: res.Log, Settings: res.Settings})
}

// runContainers runs the worker of the class and waits for its end.
func (b *broker) runContainers(req request) (workerResult, code) {
	class, ok := lookupClass(containersOpClass(req.Op, req.Engine))
	if !ok {
		return workerResult{}, codeInternal
	}
	if !b.takeClass(class.name) {
		return workerResult{}, codeBusy
	}
	defer b.releaseClass(class.name)
	if b.ensureWorkerDirs() != nil {
		return workerResult{}, codeInternal
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return workerResult{}, codeInternal
	} else if running {
		return workerResult{}, codeBusy
	}
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Engine: req.Engine, Container: req.Container, Image: req.Image, Preflight: req.Preflight, Lines: req.Lines, Auto: req.Auto}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		return workerResult{}, codeBadRequest
	case err != nil:
		return workerResult{}, codeInternal
	}
	defer b.dropRun(req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		return workerResult{}, codeInternal
	}
	res, refusal := b.awaitWorker(req, class, unit)
	if refusal == "" && res.Refusal != refusalNone {
		refusal = code(res.Refusal)
	}
	if refusal == "" && req.Op == opContainersList && !res.Containers.valid() {
		refusal = codeResultInvalid
	}
	if refusal == "" && req.Op == opContainersOwnCheck && !validOwnImages(res.OwnImages) {
		refusal = codeResultInvalid
	}
	if refusal == "" && req.Op == opContainersImages && !validImages(res.Images) {
		refusal = codeResultInvalid
	}
	if refusal == "" && req.Op == opContainersSizes && !validSizes(res.Sizes) {
		refusal = codeResultInvalid
	}
	if refusal == "" && req.Op == opContainersInspect && !res.Details.Valid() {
		refusal = codeResultInvalid
	}
	if refusal == "" && req.Op == opContainersSettings && !res.Settings.Valid() {
		refusal = codeResultInvalid
	}
	if refusal == "" && req.Op == opContainersLogs && !res.Log.Valid() {
		refusal = codeResultInvalid
	}
	return res, refusal
}

// updateLeftOpen says whether a record of an update is not done. A record that
// cannot be read counts as none: the worker would not act on it either.
func (b *broker) updateLeftOpen() bool {
	for _, kind := range []string{"installed", "own", "changes"} {
		files, _ := filepath.Glob(filepath.Join(b.o.stateDir, appsFolderName, kind, "*.json"))
		for _, f := range files {
			data, err := readSmallFile(f, maxRecordFile)
			var r struct {
				Step string `json:"step"`
			}
			if err == nil && json.Unmarshal(data, &r) == nil && (r.Step == "copying" || r.Step == "running") {
				return true
			}
		}
	}
	return false
}

// startDeploy starts the worker of a deploy and answers accepted: the
// download takes minutes. An update goes the same way. It is the operation op.status follows, and nothing
// else that installs runs beside it.
func (b *broker) startDeploy(req request) answer {
	class, ok := lookupClass(classContainersDeploy)
	if !ok || (req.Op == opContainersDeploy) != (req.Deploy != nil) {
		return answer{Code: codeInternal}
	}
	if !b.takeClass(class.name) {
		return answer{Code: codeOSBusy}
	}
	defer b.releaseClass(class.name)
	if b.ensureWorkerDirs() != nil {
		return answer{Code: codeInternal}
	}
	b.pruneFiles()
	if b.packageRunning() || b.storageRunning() {
		return answer{Code: codeOSBusy}
	}
	// The class containers-own uses the same short-lived files.
	for _, name := range []string{class.name, classContainersOwn} {
		if running, ok := b.unitRunning(workerUnit(name)); !ok {
			return answer{Code: codeInternal}
		} else if running {
			return answer{Code: codeOSBusy}
		}
	}
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Engine: req.Engine, Container: req.Container, Deploy: req.Deploy, Plan: req.Plan, Settings: req.Settings}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		return answer{Code: codeBadRequest}
	case err != nil:
		return answer{Code: codeInternal}
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	o := packageOperation{Op: req.Op, CID: req.CorrelationID, Plugin: req.Plugin}
	if err := b.writeOperation(o); err != nil {
		b.removeRequest(req.CorrelationID)
		return answer{Code: codeInternal}
	}
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.removeRequest(req.CorrelationID)
		o.Code = string(codeInternal)
		_ = b.writeOperation(o)
		return answer{Code: codeInternal}
	}
	return answer{Code: codeAccepted}
}

// applyEngineUse writes the ledger entry of the confirmed use of Docker.
func (b *broker) applyEngineUse(req request) answer {
	b.ledgerMu.Lock()
	defer b.ledgerMu.Unlock()
	entries, err := b.readLedger()
	if err != nil {
		return answer{Code: codeHostUnknown}
	}
	if packageEntry(entries, dockerRef) >= 0 {
		return answer{Code: codeHostChanged}
	}
	if !hostTransitionAllowed(hostForeign, hostInUse, byConfirmedUse) {
		return answer{Code: codeInternal}
	}
	entries = append(entries, ledgerEntry{Kind: packageKind, Ref: dockerRef, State: string(hostInUse),
		CID: req.CorrelationID, Plugin: req.Plugin, Time: b.now().UTC().Format(time.RFC3339)})
	if err := b.writeLedger(entries); err != nil {
		return answer{Code: codeInternal}
	}
	return answer{Code: codeSuccess}
}
