package main

// The updates of the operating system at the root side (OSU1, ADR 0014,
// amendment on the class os).
//
//	os.state    the plan as last seen, and the operation that runs
//	os.refresh  reads the package lists and makes the plan
//	os.apply    installs one group of the plan the person saw
//	os.repair   finishes an interrupted installation
//
// The last three run longer than a request and are followed like a package
// operation (operation.json, op.status).

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

const (
	classOS = "os"

	opOSState   = "os.state"
	opOSRefresh = "os.refresh"
	// opOSCheck reads the lists anew and looks, and installs nothing: the
	// scheduled look of the plugin monitor (ADR 0031 M6).
	opOSCheck = "os.check"
	// osCheckEvery is the root side's limit on that look.
	osCheckEvery = 12 * time.Hour
	opOSApply    = "os.apply"
	opOSRepair   = "os.repair"

	osPlanFile    = "os-plan.json"
	maxOSPlanFile = 64 << 10
	maxOSPackages = 300

	// osOwner stands in the operation file where a plugin's id stands.
	osOwner = "os"

	codeOSNeedsSystem code = "os_needs_system"
	codeOSBroken      code = "os_broken"
	codeOSNoFallback  code = "os_no_fallback"
	codeOSBootBack    code = "os_boot_restored"
)

// The answers to "is a new kernel taken back by itself": no, yes, one waits
// for the restart, the last one did not start; "direct": installed without one.
var osBootStates = []string{"", "ready", "waiting", "failed", "direct"}

// The groups of os.apply.
var osGroups = []string{"security", "all", "tailscale", "kernel"}

func isOSOp(op string) bool {
	return op == opOSCheck || op == opOSRefresh || op == opOSApply || op == opOSRepair
}

var osRefusals = map[string][]code{
	opOSRefresh: {codeOSBusy, codePackageInstallFailed, codeHostUnknown},
	opOSApply: {codeOSBusy, codePackageInstallFailed, codeHostUnknown, codePlanChanged, codeNotEnoughSpace, codePartial,
		codeAlreadyInState, codeOSNeedsSystem, codeOSBroken, codeOSNoFallback, codeOSBootBack},
	opOSCheck:  {codeOSBusy, codePackageInstallFailed, codeHostUnknown},
	opOSRepair: {codeOSBusy, codePackageInstallFailed, codeHostUnknown, codePartial},
}

type osPackage struct {
	Name  string `json:"name"`
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Bytes uint64 `json:"bytes"`
}

type osPlan struct {
	V           int         `json:"v"`
	ID          string      `json:"id"`
	CheckedAt   string      `json:"checked_at"`
	RefreshedAt string      `json:"refreshed_at"`
	Incomplete  bool        `json:"incomplete"`
	Broken      bool        `json:"broken"`
	Reboot      bool        `json:"reboot"`
	Boot        string      `json:"boot"`
	Total       int         `json:"total"`
	KeptBack    int         `json:"kept_back"`
	FreeBytes   uint64      `json:"free_bytes"`
	Packages    []osPackage `json:"packages"`
}

type osRunning struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

// osState is what os.state answers. Plan is absent until the first look.
type osState struct {
	Plan    *osPlan    `json:"plan,omitempty"`
	Running *osRunning `json:"running,omitempty"`
}

var (
	osNameForm    = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,99}(:[a-z0-9-]{1,16})?$`)
	osVersionForm = regexp.MustCompile(`^[A-Za-z0-9.+:~-]{1,100}$`)
	osTimeForm    = regexp.MustCompile(`^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ)?$`)
)

// decodeOSPlan reads the plan file: the worker's file is input.
func decodeOSPlan(data []byte) (*osPlan, error) {
	p := &osPlan{}
	if json.Unmarshal(data, p) != nil || p.V != 1 || !validPreflight(p.ID) || !osTimeForm.MatchString(p.CheckedAt) ||
		!osTimeForm.MatchString(p.RefreshedAt) || len(p.Packages) > maxOSPackages || p.Total < 0 || p.KeptBack < 0 ||
		!slices.Contains(osBootStates, p.Boot) {
		return nil, errResult
	}
	for _, k := range p.Packages {
		if !osNameForm.MatchString(k.Name) || k.From != "" && !osVersionForm.MatchString(k.From) || !osVersionForm.MatchString(k.To) {
			return nil, errResult
		}
		switch k.Kind {
		case "security", "regular", "system", "tailscale", "kernel":
		default:
			return nil, errResult
		}
	}
	if p.Packages == nil {
		p.Packages = []osPackage{}
	}
	return p, nil
}

// osStateOp answers os.state. Like op.status it writes no line of the record.
func (b *broker) osStateOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	st := &osState{}
	b.packageRunning() // closes an ended one
	b.opMu.Lock()
	o, err := b.readOperation()
	b.opMu.Unlock()
	if err != nil {
		return answer{Code: codeInternal}
	}
	if o != nil && o.Code == "" && isOSOp(o.Op) {
		st.Running = &osRunning{Name: o.Op, ID: o.CID}
	}
	data, err := readSmallFile(filepath.Join(b.o.stateDir, osPlanFile), maxOSPlanFile)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return answer{Code: codeInternal}
	default:
		if st.Plan, err = decodeOSPlan(data); err != nil {
			return answer{Code: codeResultInvalid}
		}
	}
	return answer{Code: codeSuccess, OS: st}
}

// osOp starts one of the three operations: policy, the grant, one package
// operation at a time, no Oarfish update, then the worker.
func (b *broker) osOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	class, ok := lookupClass(classOS)
	if !ok {
		return answer{Code: codeInternal}
	}
	target := "worker/" + class.name
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	if req.Op == opOSCheck {
		// Off at the root side too: before anything is started.
		req.Plugin = pluginMonitor // for the record too
		if code := b.checkMonitor(req); code != "" {
			return refuse(code)
		}
		if wait := b.osCheckWait(); wait > 0 {
			b.recordWorker(req, target, codeRateLimited)
			return answer{Code: codeRateLimited, RetryAfterS: wait}
		}
	} else if code := b.requireGrant(req); code != "" {
		return refuse(code)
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
	// The package class writes the same database.
	for _, unit := range []string{workerUnit(classOS), workerUnit(classPackages), workerUnit(classStorageTools)} {
		if running, ok := b.unitRunning(unit); !ok {
			return refuse(codeInternal)
		} else if running {
			return refuse(codeOSBusy)
		}
	}
	lock, ok := checkUpdate(b.o.updateDir)
	if !ok {
		return refuse(codeOSBusy)
	}
	lock.release() // the worker takes its own for the whole operation

	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Plan: req.Plan, Group: req.Group}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		return refuse(codeBadRequest)
	case err != nil:
		return refuse(codeInternal)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	o := packageOperation{Op: req.Op, CID: req.CorrelationID, Plugin: osOwner}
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

// osCheckWait is how many seconds os.check has to wait: 0 when the last look,
// by a person or by the scheduler, is older than osCheckEvery. A plan that
// cannot be read or is dated in the future does not hold it back.
func (b *broker) osCheckWait() int {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, osPlanFile), maxOSPlanFile)
	if err != nil {
		return 0
	}
	p, err := decodeOSPlan(data)
	if err != nil {
		return 0
	}
	at, err := time.Parse(time.RFC3339, p.CheckedAt)
	if err != nil {
		return 0
	}
	since := b.o.now().Sub(at)
	if since < 0 || since >= osCheckEvery {
		return 0
	}
	return int((osCheckEvery - since + time.Second - 1) / time.Second)
}
