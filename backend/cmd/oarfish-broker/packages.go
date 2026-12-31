package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// The package operations of Tailscale at the root side (G9.2, ADR 0016 T2,
// T5, T9).
//
//	tailscale.plan     what an installation would add; changes nothing
//	tailscale.install  installs the package the plan named
//	tailscale.remove   removes a package that Oarfish installed
//	op.status          the step or the end of the operation above
//
// A package operation runs longer than a request: the broker starts its worker
// and answers accepted; the caller asks op.status with the correlation id. The
// broker may have left and come back meanwhile, so the operation is a file,
// operation.json, and whoever asks next closes it (settle). One package
// operation runs at a time on the device.
const (
	opTailscalePlan    = "tailscale.plan"
	opTailscaleInstall = "tailscale.install"
	opTailscaleRemove  = "tailscale.remove"
	// tailscale.purge removes a Tailscale completely, whoever set it up.
	opTailscalePurge  = "tailscale.purge"
	opOperationStatus = "op.status"

	// The engine operations of the containers plugin (ADR 0019 C4, A1): the
	// package machinery above, keyed by an engine id of a closed list.
	opEnginePlan    = "containers.engine_plan"
	opEngineInstall = "containers.engine_install"
	opEngineRemove  = "containers.engine_remove"
	// opMemorySwitch turns the memory controller on for the next start (A4).
	opMemorySwitch = "containers.memory_switch_on"

	capPackageInstall = "package.install:tailscale"
	capPackageRemove  = "package.remove:tailscale"
	// The capabilities of the engine Podman (ADR 0019 A1).
	capPackageInstallPodman = "package.install:podman"
	capPackageRemovePodman  = "package.remove:podman"

	operationFile    = "operation.json"
	maxOperationFile = 1 << 10
	maxPhaseFile     = 32

	// packageSpacing: the same package operation again within this time is
	// refused.
	packageSpacing = 60 * time.Second

	maxPlanPackages = 16

	// The vendor's programs and Oarfish's source file, the facts the broker
	// reads itself when it closes an operation.
	tailscaleDaemon = "/usr/sbin/tailscaled"
	podmanProgram   = "/usr/bin/podman"
	ownSourcePath   = "/etc/apt/sources.list.d/oarfish-tailscale.list"
)

func isPackageOp(op string) bool {
	return op == opTailscalePlan || op == opTailscaleInstall || op == opTailscaleRemove || op == opTailscalePurge || isEngineOp(op)
}

func isEngineOp(op string) bool {
	return op == opEnginePlan || op == opEngineInstall || op == opEngineRemove || op == opMemorySwitch
}

// isPlanOp: the operations that answer a plan.
func isPlanOp(op string) bool { return op == opTailscalePlan || op == opEnginePlan }

// engines is the closed list of engine ids of a request (ADR 0019 A1). The
// MVP holds Podman; Docker is a later entry of the same table.
var engines = []string{podmanRef}

// podmanRef is the ref of Podman in the software table and the ledger.
const podmanRef = "podman"

// refOfOp is the ref of the software a package operation is about.
func refOfOp(op string) string {
	if isEngineOp(op) {
		return podmanRef
	}
	return tailscaleRef
}

// packageEntry finds the ledger's entry of a software.
func packageEntry(entries []ledgerEntry, ref string) int {
	return slices.IndexFunc(entries, func(e ledgerEntry) bool { return e.Kind == packageKind && e.Ref == ref })
}

// The refusals a worker may give per package operation.
var packageRefusals = map[string][]code{
	opTailscalePlan: {codePackageSourceUnknown, codeSourceUnreachable, codePackageKeyMismatch, codeNotEnoughSpace, codeOSBusy,
		codePackageInstallFailed, codeHostForeignPresent, codeHostProviderConflict, codeHostPortInUse, codeHostUnknown},
	opTailscaleInstall: {codePackageSourceUnknown, codeSourceUnreachable, codePackageKeyMismatch, codeNotEnoughSpace, codeOSBusy,
		codePackageInstallFailed, codePartial, codePlanChanged, codeHostForeignPresent, codeHostProviderConflict, codeHostPortInUse,
		codeHostUnknown, codeHostChanged},
	opTailscaleRemove: {codeOSBusy, codePartial, codeHostUnknown, codeHostChanged},
	opTailscalePurge:  {codeOSBusy, codePartial, codeHostUnknown, codeHostChanged},
	opEnginePlan: {codePackageSourceUnknown, codeSourceUnreachable, codeNotEnoughSpace, codeOSBusy,
		codePackageInstallFailed, codeHostForeignPresent, codeHostUnknown},
	opEngineInstall: {codePackageSourceUnknown, codeSourceUnreachable, codeNotEnoughSpace, codeOSBusy,
		codePackageInstallFailed, codePartial, codePlanChanged, codeHostForeignPresent, codeHostUnknown, codeHostChanged},
	opEngineRemove: {codeOSBusy, codePartial, codeHostUnknown, codeHostChanged},
	opMemorySwitch: {codeOSBusy, codePartial, codeHostUnknown, codeHostChanged, codeAlreadyInState},
}

// packagePhases are the steps of each operation in their order.
var packagePhases = map[string][]string{
	opTailscalePlan:          {"checking", "refreshing", "planning"},
	opTailscaleInstall:       {"checking", "refreshing", "planning", "installing", "verifying"},
	opTailscaleRemove:        {"checking", "removing", "verifying"},
	opTailscalePurge:         {"checking", "removing", "verifying"},
	opEnginePlan:             {"checking", "refreshing", "planning"},
	opEngineInstall:          {"checking", "refreshing", "planning", "installing", "verifying"},
	opEngineRemove:           {"checking", "removing", "verifying"},
	opMemorySwitch:           {"checking", "writing", "verifying"},
	opContainersDeploy:       {"checking", "downloading", "starting"},
	opOwnCreate:              {"checking", "downloading", "starting"},
	opContainersUpdate:       {"checking", "downloading", "copying", "starting"},
	opContainersUpdateBack:   {"checking", "starting"},
	opContainersUpdateForget: {"checking", "removing"},
	opContainersRemoveData:   {"checking", "removing"},
	opOSRefresh:              {"refreshing", "planning"},
	opOSApply:                {"checking", "planning", "installing", "verifying"},
	opOSRepair:               {"checking", "installing", "verifying"},
}

// planPackage and packagePlan are what tailscale.plan answers.
type planPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Upgrade bool   `json:"upgrade"`
}

type packagePlan struct {
	ID            string        `json:"id"`
	Distribution  string        `json:"distribution"`
	Packages      []planPackage `json:"packages"`
	DownloadBytes uint64        `json:"download_bytes"`
	InstalledKiB  uint64        `json:"installed_kib"`
	FreeBytes     uint64        `json:"free_bytes"`
}

var (
	planNameForm    = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,63}$`)
	planVersionForm = regexp.MustCompile(`^[A-Za-z0-9.+:~-]{1,64}$`)
	distributionSet = []string{"debian bookworm", "debian trixie", "ubuntu noble", "ubuntu resolute"}
)

// decodePlan is the strict form of the member plan: the worker's result is
// input.
func decodePlan(raw []byte, ref string) (*packagePlan, error) {
	m, err := strictMembers(raw, []string{"id", "distribution", "packages", "download_bytes", "installed_kib", "free_bytes"})
	if err != nil || len(m) != 6 {
		return nil, errResult
	}
	var items []json.RawMessage
	if json.Unmarshal(m["packages"], &items) != nil || len(items) == 0 || len(items) > maxPlanPackages {
		return nil, errResult
	}
	for _, item := range items {
		if im, err := strictMembers(item, []string{"name", "version", "upgrade"}); err != nil || len(im) != 3 {
			return nil, errResult
		}
	}
	p := &packagePlan{}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(p) != nil || !validPreflight(p.ID) || !slices.Contains(distributionSet, p.Distribution) {
		return nil, errResult
	}
	for _, pk := range p.Packages {
		if !planNameForm.MatchString(pk.Name) || !planVersionForm.MatchString(pk.Version) {
			return nil, errResult
		}
	}
	if !slices.ContainsFunc(p.Packages, func(pk planPackage) bool { return pk.Name == ref }) {
		return nil, errResult
	}
	return p, nil
}

// ---- the operation file ----------------------------------------------------

// packageOperation is operation.json: the last package operation. Code is
// empty while it is not closed.
type packageOperation struct {
	Op     string `json:"op"`
	CID    string `json:"cid"`
	Plugin string `json:"plugin"`
	Code   string `json:"code"`
}

var errOperation = errors.New("operation file not usable")

// readOperation reads operation.json; no file is nil.
func (b *broker) readOperation() (*packageOperation, error) {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, operationFile), maxOperationFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errOperation
	}
	m, err := strictMembers(data, []string{"op", "cid", "plugin", "code"})
	var o packageOperation
	if err != nil || len(m) != 4 || json.Unmarshal(data, &o) != nil || !isPackageOp(o.Op) && !isDeployOp(o.Op) && !isOSOp(o.Op) && !isPublishOp(o.Op) || !validCorrelationID(o.CID) || !validPluginForm(o.Plugin) {
		return nil, errOperation
	}
	return &o, nil
}

func (b *broker) writeOperation(o packageOperation) error {
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return writeAtomic(b.o.stateDir, operationFile, append(data, '\n'), true)
}

// classOfOperation is the class that carries a followed operation.
func classOfOperation(op string) string {
	if isDeployOp(op) || isPublishOp(op) {
		return classContainersDeploy
	}
	if isOSOp(op) {
		return classOS
	}
	return classPackages
}

// packageRunning: a package operation is not closed and its worker still runs.
// It closes one whose worker has ended. A state that cannot be read counts as
// running. So does the installation of the SSH server.
func (b *broker) packageRunning() bool {
	if b.installRun() != "" {
		if running, ok := b.unitRunning(workerUnit(classSSHInstall)); !ok || running {
			return true
		}
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	o, err := b.readOperation()
	if err != nil {
		return true
	}
	return o != nil && o.Code == "" && !b.close(o)
}

// close ends the operation when its worker has ended: the ledger follows what
// the host has, then the code is kept and recorded. It reports whether the
// operation is closed now. The caller holds opMu.
func (b *broker) close(o *packageOperation) bool {
	data, found, err := b.readResult(o.CID)
	if !found {
		if running, ok := b.unitRunning(workerUnit(classOfOperation(o.Op))); !ok || running {
			return false
		}
		data, found, err = b.readResult(o.CID)
	}
	end := codeEndedWithoutResult
	if found {
		end = codeResultInvalid
		if err == nil {
			if res, err := decodeResult(data, o.CID, o.Op, classOfOperation(o.Op)); err == nil {
				switch {
				case res.Code != resultSuccess:
					end = codeJobFailed
				case res.Refusal != refusalNone:
					end = code(res.Refusal)
				default:
					end = codeSuccess
				}
			}
		}
	}
	b.applyPackage(o, end)
	if isDeployOp(o.Op) || isPublishOp(o.Op) {
		b.emptyRequest(o.CID)
	}
	// The credentials file of a publish operation is removed by the worker
	// after reading; this is the backstop for a worker that never read it.
	if isPublishOp(o.Op) {
		b.admin.removePublishPW(o.CID)
	}
	o.Code = string(end)
	if err := b.writeOperation(*o); err != nil {
		b.j.line("op=" + o.Op + " cid=" + o.CID + " operation=not_closed")
		return false
	}
	req := request{Op: o.Op, CorrelationID: o.CID, Plugin: o.Plugin}
	b.recordWorker(req, "worker/"+classOfOperation(o.Op), end)
	return true
}

// present reports whether one of the paths is there; a path that cannot be
// looked at counts as there.
func present(paths ...string) bool {
	for _, p := range paths {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	return false
}

// applyPackage writes the ledger after an operation. An installation is
// Oarfish's when its source file is there: the worker takes it back whenever
// it installed nothing, so this holds after a crash or a power cut too. An
// entry whose program is missing is dropped at the next read (dropGone). A
// removal drops the entry when the program is gone.
func (b *broker) applyPackage(o *packageOperation, end code) {
	if isPlanOp(o.Op) || isDeployOp(o.Op) || isOSOp(o.Op) || isPublishOp(o.Op) {
		return
	}
	b.ledgerMu.Lock()
	defer b.ledgerMu.Unlock()
	entries, err := b.readLedger()
	if err != nil {
		b.j.line("op=" + o.Op + " cid=" + o.CID + " ledger=failed")
		return
	}
	ref := refOfOp(o.Op)
	i := packageEntry(entries, ref)
	// Oarfish's own source file marks a Tailscale it installed. An engine has
	// none (the distribution's archive): the preflight demanded that it was
	// absent, so its program there after an installation is Oarfish's.
	programs := b.o.vendorPrograms
	if ref == podmanRef {
		programs = b.o.enginePrograms
	}
	switch {
	case o.Op == opTailscaleInstall || o.Op == opEngineInstall:
		changed := []code{codeSuccess, codePartial, codeEndedWithoutResult, codeResultInvalid, codeJobFailed}
		marker := present(b.o.ownSourcePath)
		if ref == podmanRef {
			marker = present(programs...)
		}
		if !slices.Contains(changed, end) || !marker {
			return
		}
		e := ledgerEntry{Kind: packageKind, Ref: ref, State: string(hostManaged), CID: o.CID, Plugin: o.Plugin,
			Time: b.now().UTC().Format(time.RFC3339)}
		if i < 0 {
			entries = append(entries, e)
		} else {
			entries[i] = e
		}
	case i < 0 || present(programs...):
		return
	default:
		entries = slices.Delete(entries, i, i+1)
	}
	if err := b.writeLedger(entries); err != nil {
		b.j.line("op=" + o.Op + " cid=" + o.CID + " ledger=failed")
		return
	}
	if ref == podmanRef {
		return
	}
	// A new installation starts with the shield up, and a removed one keeps
	// nothing.
	if b.keepShield(false) != nil {
		b.j.line("op=" + o.Op + " cid=" + o.CID + " shields=failed")
	}
}

// dropGone drops the entry of an object that was removed outside Oarfish (ADR
// 0015 P10 H3: a missing object drops its entry with a note).
func (b *broker) dropGone() {
	if b.packageRunning() {
		return
	}
	b.ledgerMu.Lock()
	defer b.ledgerMu.Unlock()
	entries, err := b.readLedger()
	if err != nil {
		return
	}
	if i := packageEntry(entries, podmanRef); i >= 0 && !present(b.o.enginePrograms...) {
		if err := b.writeLedger(slices.Delete(entries, i, i+1)); err == nil {
			b.j.line("ledger=object_gone ref=" + podmanRef)
		}
		if entries, err = b.readLedger(); err != nil {
			return
		}
	}
	if i := packageEntry(entries, dockerRef); i >= 0 && !present(b.o.dockerPrograms...) {
		if err := b.writeLedger(slices.Delete(entries, i, i+1)); err == nil {
			b.j.line("ledger=object_gone ref=" + dockerRef)
		}
		if entries, err = b.readLedger(); err != nil {
			return
		}
	}
	i := tailscaleEntry(entries)
	if i < 0 || present(b.o.vendorPrograms...) {
		return
	}
	if err := b.writeLedger(slices.Delete(entries, i, i+1)); err == nil {
		b.j.line("ledger=object_gone ref=" + tailscaleRef)
		_ = b.keepShield(false)
	}
}

// ---- the operations ----------------------------------------------------------

// takePackageSlot refuses the same package operation again within
// packageSpacing.
func (b *broker) takePackageSlot(op string) (ok bool, waitS int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if at, has := b.packageAt[op]; has && now.Sub(at) < packageSpacing {
		return false, int((packageSpacing - now.Sub(at) + time.Second - 1) / time.Second)
	}
	if b.packageAt == nil {
		b.packageAt = map[string]time.Time{}
	}
	b.packageAt[op] = now
	return true, 0
}

// packageOp starts one of the three package operations: policy, the check of
// P4 for the plugin (with the ledger as the preflight and the grant as the
// proof), the rate, one operation at a time, no Oarfish update, then the
// worker.
func (b *broker) packageOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	class, ok := lookupClass(classPackages)
	if !ok {
		return answer{Code: codeInternal}
	}
	target := "worker/" + class.name
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}

	b.dropGone()
	held := func() code {
		b.ledgerMu.Lock()
		defer b.ledgerMu.Unlock()
		entries, err := b.readLedger()
		if err != nil {
			return codeHostUnknown // unknown is not absent (H4 rule 4)
		}
		i := packageEntry(entries, refOfOp(req.Op))
		switch {
		case (req.Op == opTailscaleRemove || req.Op == opEngineRemove) && (i < 0 || entries[i].State != string(hostManaged)):
			return codeHostNotManaged
		case req.Op == opTailscalePurge:
			return "" // foreign, in use or managed; the worker checks the facts
		case req.Op == opMemorySwitch && (i < 0 || entries[i].State != string(hostManaged)):
			return codeHostNotManaged
		case req.Op == opMemorySwitch:
			return ""
		case req.Op != opTailscaleRemove && req.Op != opEngineRemove && i >= 0:
			return codeAlreadyInState
		}
		return ""
	}
	proof := func() code { return b.requireGrant(req) }
	if code := b.checkForPlugin(req, capabilityOf(req), held, proof); code != "" {
		return refuse(code)
	}
	// Removing the engine switches publishing off first (ADR 0030 V11,
	// review PUB1 blocker 6): the two hidden containers must not outlive
	// their engine, and the removal is blocked when that fails.
	if req.Op == opEngineRemove {
		if a := b.publishOffIfSetUp(); a.Code != codeSuccess {
			return refuse(a.Code)
		}
	}
	if !b.takeClass(class.name) {
		return refuse(codeOSBusy)
	}
	defer b.releaseClass(class.name)
	if err := b.ensureWorkerDirs(); err != nil {
		return refuse(codeInternal)
	}
	b.pruneFiles()
	if b.packageRunning() || b.storageRunning() {
		return refuse(codeOSBusy)
	}
	if running, ok := b.unitRunning(workerUnit(class.name)); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeOSBusy)
	}
	lock, ok := checkUpdate(b.o.updateDir)
	if !ok {
		return refuse(codeOSBusy)
	}
	lock.release() // the worker takes its own for the whole operation
	if ok, wait := b.takePackageSlot(req.Op); !ok {
		b.recordWorker(req, target, codeRateLimited)
		return answer{Code: codeRateLimited, RetryAfterS: wait}
	}

	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Preflight: req.Preflight, Plan: req.Plan, Engine: req.Engine}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		return refuse(codeBadRequest)
	case err != nil:
		return refuse(codeInternal)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	o := packageOperation{Op: req.Op, CID: req.CorrelationID, Plugin: req.Plugin}
	if err := b.writeOperation(o); err != nil {
		b.removeRequest(req.CorrelationID)
		return refuse(codeInternal)
	}
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.removeRequest(req.CorrelationID)
		o.Code = string(codeInternal)
		_ = b.writeOperation(o)
		return refuse(codeInternal)
	}
	b.recordWorkerStart(req, target)
	return answer{Code: codeAccepted}
}

// operationState is what op.status answers: a word for the step and counters,
// the code once it ended, and for a plan the plan. Never output. For a
// followed publish operation it carries the publish state once it ended
// (PUB2): the setup and the switch on answer their provisioning URI in it,
// shown once and in no record or journal line.
type operationState struct {
	Name    string        `json:"name"`
	Done    bool          `json:"done"`
	Phase   string        `json:"phase"`
	Step    int           `json:"step"`
	Steps   int           `json:"steps"`
	Result  code          `json:"result,omitempty"`
	Plan    *packagePlan  `json:"plan,omitempty"`
	Publish *publishState `json:"publish,omitempty"`
}

// operationStatus answers op.status for the last package operation. It
// writes no line of the record: a page that is open asks again and again.
func (b *broker) operationStatus(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	if a, ok := b.storageStatus(req.Operation); ok {
		return a
	}
	b.packageRunning() // closes an ended one
	b.opMu.Lock()
	defer b.opMu.Unlock()
	o, err := b.readOperation()
	switch {
	case err != nil:
		return answer{Code: codeInternal}
	case o == nil || o.CID != req.Operation:
		return answer{Code: codeOperationNotFound}
	}
	phases := packagePhases[o.Op]
	st := &operationState{Name: o.Op, Done: o.Code != "", Steps: len(phases)}
	if !st.Done {
		if word, err := readSmallFile(filepath.Join(b.resultsDir(), o.CID+".phase"), maxPhaseFile); err == nil {
			if i := slices.Index(phases, string(word)); i >= 0 {
				st.Phase, st.Step = phases[i], i+1
			}
		}
		return answer{Code: codeSuccess, Operation: st}
	}
	st.Result, st.Step = code(o.Code), len(phases)
	if isPlanOp(o.Op) && st.Result == codeSuccess {
		data, found, err := b.readResult(o.CID)
		if !found || err != nil {
			return answer{Code: codeResultInvalid}
		}
		res, err := decodeResult(data, o.CID, o.Op, classOfOperation(o.Op))
		if err != nil || res.Plan == nil {
			return answer{Code: codeResultInvalid}
		}
		st.Plan = res.Plan
	}
	if isPublishOp(o.Op) && st.Result == codeSuccess {
		// The publish state of a followed operation (PUB2): the class of
		// every app comes from the table of V5, as in publishOp.
		data, found, err := b.readResult(o.CID)
		if !found || err != nil {
			return answer{Code: codeResultInvalid}
		}
		res, err := decodeResult(data, o.CID, o.Op, classOfOperation(o.Op))
		if err != nil {
			return answer{Code: codeResultInvalid}
		}
		if res.Publish != nil {
			for i := range res.Publish.Apps {
				res.Publish.Apps[i].Class = publishClassOf(res.Publish.Apps[i].App)
			}
			res.Publish.Classes = maps.Clone(publishClasses)
			st.Publish = res.Publish
		}
	}
	return answer{Code: codeSuccess, Operation: st}
}
