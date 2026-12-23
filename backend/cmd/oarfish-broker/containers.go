// The operations on the containers of an engine (ADR 0019 C4). The broker takes
// an engine of a closed list and, for a step, the id of a container, and never
// a name, an image or a command. The class containers runs the engine's program
// as the engine's user; the worker lists again before it acts.

package main

import (
	"errors"
	"regexp"
	"slices"
	"time"
)

const (
	opContainersList    = "containers.list"
	opContainersStart   = "containers.start"
	opContainersStop    = "containers.stop"
	opContainersRestart = "containers.restart"

	opContainersUse = "containers.engine_use"

	classContainers     = "containers"
	classContainersRoot = "containers-root"

	// dockerRef is the ref of Docker in the software table and the ledger,
	// dockerProgram the program the root class runs.
	dockerRef     = "docker"
	dockerProgram = "/usr/bin/docker"

	capContainerRead    = "container.read"
	capContainerControl = "container.control"

	containersPerMinute = 20
	// stepsPerContainer: at most this many steps a minute on one container.
	stepsPerContainer = 6

	maxContainers    = 64
	maxContainerList = 32 << 10
)

const (
	codeEngineMissing code = "engine_not_installed"
	codeEngineOutput  code = "engine_output_invalid"
	codeEngineFailed  code = "engine_cli_failed"
	codeContainerGone code = "container_gone"
)

// containersRefusals are the refusals a worker may give for these operations.
var containersRefusals = []code{codeEngineMissing, codeEngineOutput, codeEngineFailed, codeContainerGone, codeHostChanged}

var reContainerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func isContainersOp(op string) bool {
	return op == opContainersList || op == opContainersUse || isLifecycleOp(op)
}

// containerEngines is the closed list of engines of the containers operations.
var containerEngines = []string{podmanRef, dockerRef}

// engineClass is the class that reaches an engine.
func engineClass(engine string) string {
	if engine == dockerRef {
		return classContainersRoot
	}
	return classContainers
}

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
}

type containerList struct {
	Rows []containerRow `json:"rows"`
	More bool           `json:"more"`
}

var containerStates = []string{"created", "running", "paused", "restarting", "removing", "exited", "dead", "stopped", "other"}

func (l *containerList) valid() bool {
	if l == nil || l.Rows == nil || len(l.Rows) > maxContainers {
		return false
	}
	for _, r := range l.Rows {
		if !reContainerID.MatchString(r.ID) || !slices.Contains(containerStates, r.State) || len(r.Name) > 4*64 || len(r.Image) > 4*200 {
			return false
		}
	}
	return true
}

// containersOp runs a list or a step. The engine has to be one Oarfish set up.
func (b *broker) containersOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + engineClass(req.Engine)
	if req.Op == opContainersUse && req.Engine != dockerRef {
		return answer{Code: codeBadRequest}
	}
	// changes: the operations that write the record and need a grant.
	changes := isLifecycleOp(req.Op) || req.Op == opContainersUse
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
		proof = func() code { return b.requireGrant(req) }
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
	if code := b.checkForPlugin(req, capability, held, proof); code != "" {
		return done(answer{Code: code})
	}
	slot, most := req.Op+":"+req.Engine, containersPerMinute
	if isLifecycleOp(req.Op) {
		slot, most = req.Op+":"+req.Container, stepsPerContainer
	}
	if ok, wait := b.takeNamedSlot(slot, most); !ok {
		return done(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	if b.packageRunning() {
		return done(answer{Code: codeOSBusy})
	}
	res, refusal := b.runContainers(req)
	if refusal != "" {
		return done(answer{Code: refusal})
	}
	if req.Op == opContainersUse {
		return done(b.applyEngineUse(req))
	}
	return done(answer{Code: codeSuccess, Containers: res.Containers})
}

// runContainers runs the worker of the class and waits for its end.
func (b *broker) runContainers(req request) (workerResult, code) {
	class, ok := lookupClass(engineClass(req.Engine))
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
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Engine: req.Engine, Container: req.Container, Preflight: req.Preflight}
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
	return res, refusal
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
