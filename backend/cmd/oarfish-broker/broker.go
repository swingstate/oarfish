package main

import (
	"errors"
	"os"
	"sync"
	"time"
)

// broker handles one decoded request at a time per connection and keeps the
// state that lives as long as the process (B4, D-C89 items 6 and 7): the busy
// flag, the rate window and the power flag. None of it is written anywhere.
type broker struct {
	o      options
	uid    uint32
	policy Policy
	j      *journal
	now    func() time.Time
	admin  *admin
	rec    *recorder

	mu      sync.Mutex
	running bool        // an operation runs (B4: one at a time)
	window  []time.Time // when each slot of the rate window was used, oldest first
	power   bool        // a power operation was answered accepted (D-C89 item 6)
	probes  []time.Time // the rate window of worker.probe, which needs no grant
	runs    []time.Time // the rate window of plugin.run (G8.2)
	// lastStatus is the last accepted tailscale.status (G9.1).
	lastStatus time.Time
	// controlAt is the last accepted start of each control operation (G9.2).
	controlAt map[string]time.Time
	// packageAt is the last accepted start of each package operation (G9.2);
	// opMu guards operation.json.
	packageAt map[string]time.Time
	opMu      sync.Mutex
	// files are the rate windows of the operations of files, filesOf the last
	// request of each of its classes (F2). opMu guards transfer.json too.
	files   map[string]*[]time.Time
	filesOf map[string]string
	classes map[string]bool // worker classes with a start of this broker in progress (TR1b-2)
	// hostnames are the accepted starts of system.hostname_set in the last hour (ONB2).
	hostnames []time.Time

	// pluginMu serializes the plugin operations: the registry and the units
	// of plugins change one operation at a time. ledgerMu does the same for
	// the ledger (G8.2).
	pluginMu sync.Mutex
	ledgerMu sync.Mutex
	// storageMu guards storage-operation.json and storage-volumes.json (ST2).
	storageMu sync.Mutex
}

func newBroker(o options, uid uint32, j *journal) *broker {
	return &broker{o: o, uid: uid, policy: o.policy(uid), j: j, now: o.now, admin: newAdmin(o),
		rec: &recorder{dir: o.stateDir, max: o.recordMax, now: o.now, sync: (*os.File).Sync}}
}

// respond answers one request line from caller and writes its journal line.
func (b *broker) respond(c Caller, line []byte) []byte {
	b.recordFailed(request{}, b.rec.flushDue())
	req, err := decodeRequest(line)
	if errors.Is(err, errUnknownOp) {
		b.recordFailed(req, b.rec.reject("-", "-", "-", codeOperationUnknown))
		b.logLine(req, codeOperationUnknown)
		return encode(answer{V: protocolMax, Code: codeOperationUnknown})
	}
	if err != nil {
		b.logLine(request{}, codeBadRequest)
		return encode(answer{V: protocolMax, Code: codeBadRequest})
	}
	if req.Op == opStatus {
		b.logLine(req, codeSuccess)
		return encode(b.status())
	}
	var a answer
	tag := grantTag(req.Grant)
	// The member plugin is the only source of Caller.Plugin (ADR 0015 P4; ADR
	// 0011 B7 as amended by G8.2). The peer is still checked by the policy.
	c.Plugin = req.Plugin
	switch {
	case isPluginOnly(capabilityOf(req)) && req.Plugin == "":
		a = answer{Code: codeCapabilityNotGranted} // an operation of a plugin capability without plugin
	case isAdminOp(req.Op):
		a, tag = b.adminOperation(c, req)
	case isServiceOp(req.Op):
		a = b.service(c, req)
	case isPowerOp(req.Op):
		a = b.powerOp(c, req)
	case isPluginOp(req.Op):
		a = b.pluginOp(c, req)
	case req.Op == opHostLedger:
		a = b.hostLedger(c, req)
	case isTailscaleOp(req.Op):
		a = b.tailscaleOp(c, req) // writes its own lines of the record
	case isPackageOp(req.Op):
		a = b.packageOp(c, req) // writes its own lines of the record
	case req.Op == opOperationStatus:
		a = b.operationStatus(c, req)
	case isMonitorOp(req.Op):
		a = b.monitorPlaceOp(c, req) // writes its own lines of the record
	case req.Op == opOSState:
		a = b.osStateOp(c, req)
	case isOSOp(req.Op):
		a = b.osOp(c, req) // writes its own lines of the record
	case isFilesOp(req.Op):
		a = b.filesOp(c, req) // writes its own lines of the record
	case isFilesWriteOp(req.Op):
		a = b.filesWriteOp(c, req) // writes its own lines of the record
	case isHostnameOp(req.Op):
		a = b.hostnameOp(c, req) // writes its own lines of the record
	case isContainersOp(req.Op):
		a = b.containersOp(c, req) // writes its own lines of the record
	case req.Op == opNetworkWifi:
		a = b.wifiOp(c, req) // writes its own lines of the record
	case req.Op == opJournalRead:
		a = b.journalOp(c, req) // writes its own lines of the record
	case req.Op == opBackupCreate:
		a = b.backupOp(c, req) // writes its own lines of the record
	case req.Op == opAppsListAccept:
		a = b.appListOp(c, req) // writes its own lines of the record
	case isShareOp(req.Op):
		a = b.sharesOp(c, req) // writes its own lines of the record
	case isAccountOp(req.Op):
		a = b.accountOp(c, req) // writes its own lines of the record
	case isNetworkSettingsOp(req.Op):
		a = b.networkOp(c, req) // writes its own lines of the record
	case isSSHOp(req.Op):
		a = b.sshOp(c, req) // writes its own lines of the record
	case isStorageOp(req.Op):
		a = b.storageOp(c, req) // writes its own lines of the record
	case isWorkerOp(req.Op):
		a = b.workerOp(c, req) // writes its own lines of the record
	}
	a.V = protocolMax
	b.logLine(req, a.Code)
	b.record(req, a, tag)
	if a.Code == codeAccepted && isPowerOp(req.Op) {
		b.recordFailed(req, b.rec.flush()) // the shutdown ends the broker without a chance to
	}
	return encode(a)
}

// record writes the line of S10 for a changing operation, also when it was
// refused (an attempt is part of the record), or counts it for a summary
// (summarised). A failure to write is journaled once per request, with no path
// and no error text.
func (b *broker) record(req request, a answer, tag string) {
	var class, target string
	switch {
	case isServiceOp(req.Op):
		class, target = "service", "-"
		if validUnitName(req.Unit) {
			target = "service/" + req.Unit
		}
	case isPowerOp(req.Op):
		class, target = "system", "system"
	case isAdminOp(req.Op):
		class, target = "admin", "admin"
	case isPluginOp(req.Op):
		class, target = "plugin", "plugin"
		if _, ok := pluginByID(req.Plugin); ok {
			class, target = "plugin/"+req.Plugin, "plugin/"+req.Plugin
		}
	default:
		return
	}
	plugin := "-"
	if _, ok := pluginByID(req.Plugin); ok {
		plugin = req.Plugin
	}
	if summarised(req.Op, a.Code, a.ran) {
		b.recordFailed(req, b.rec.reject(req.Op, class, plugin, a.Code))
		return
	}
	b.recordFailed(req, b.rec.add(req.Op, target, plugin, a.Code, req.CorrelationID, tag))
}

// recordFailed journals a write of the record that failed.
func (b *broker) recordFailed(req request, err error) {
	if err == nil {
		return
	}
	op, cid := req.Op, req.CorrelationID
	if op == "" {
		op = "-"
	}
	if cid == "" {
		cid = "-"
	}
	b.j.line("op=" + op + " cid=" + cid + " record=failed")
}

// adminOperation is the policy check and the dispatch of the five admin
// operations. They use neither the busy flag nor a rate slot; the admin mutex
// serializes them and, with it, the hashing.
func (b *broker) adminOperation(c Caller, req request) (answer, string) {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}, "-"
	}
	return b.adminOp(req)
}

// requireGrant is the grant check of every changing operation (S3 item 3). It
// comes right after the policy and before the rate slot, the busy flag and any
// systemctl call.
func (b *broker) requireGrant(req request) code {
	live, err := b.admin.check(req.Grant)
	switch {
	case err != nil:
		return codeInternal
	case !live:
		return codeAdminRequired
	}
	return ""
}

// logLine is the one journal line per request of B5:
// op=<op> unit=<name|-> cid=<id> result=<code>. op and cid come from the
// decoded request, whose values are closed or validated; the unit is printed
// only when it passes rule 1 of B3, so no request byte outside those forms
// reaches the journal. Nothing of systemctl is logged.
func (b *broker) logLine(r request, c code) {
	op, unit, cid := "-", "-", "-"
	if r.Op != "" {
		op = r.Op
	}
	if validUnitName(r.Unit) {
		unit = r.Unit
	}
	if r.CorrelationID != "" {
		cid = r.CorrelationID
	}
	b.j.line("op=" + op + " unit=" + unit + " cid=" + cid + " result=" + string(c))
}

func (b *broker) status() statusAnswer {
	b.mu.Lock()
	defer b.mu.Unlock()
	return statusAnswer{
		V: protocolMax, Code: codeSuccess, ProtocolMin: protocolMin, ProtocolMax: protocolMax,
		BuildID: buildID, PowerRequested: b.power, Busy: b.running,
		CatalogueVersion: catalogueVersion, Operations: catalogueNames(),
		PluginsDisabled: b.pluginsDisabled(),
	}
}

// ---- busy, rate window and idle (B4, B8, D-C89 items 6 and 7) ---------------

// windows are all rate windows. Called with b.mu held.
func (b *broker) windows() []*[]time.Time {
	out := []*[]time.Time{&b.window, &b.probes, &b.runs}
	for _, w := range b.files {
		out = append(out, w)
	}
	return out
}

// prune drops the slots that left the windows. Called with b.mu held.
func (b *broker) prune(now time.Time) {
	for _, w := range b.windows() {
		i := 0
		for i < len(*w) && !now.Before((*w)[i].Add(b.o.rateWindow)) {
			i++
		}
		*w = (*w)[i:]
	}
}

// takeRateSlot is the rate check of a mutating service operation. A slot is
// used as soon as the request passes it, whatever the later result (D-C89
// item 7). When the window is full it returns the seconds to wait (at least 1).
func (b *broker) takeRateSlot() (ok bool, waitS int) { return b.takeSlot(&b.window, b.o.rateMax) }

// takeProbeSlot is the same for worker.probe, with a window of its own so that
// probes never use up the slots of service operations.
func (b *broker) takeProbeSlot() (ok bool, waitS int) { return b.takeSlot(&b.probes, b.o.probeMax) }

func (b *broker) takeSlot(w *[]time.Time, most int) (ok bool, waitS int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	b.prune(now)
	if len(*w) >= most {
		wait := (*w)[0].Add(b.o.rateWindow).Sub(now)
		s := int((wait + time.Second - 1) / time.Second)
		return false, max(s, 1)
	}
	*w = append(*w, now)
	return true, 0
}

// begin takes the one operation slot; false means busy.
func (b *broker) begin() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.running {
		return false
	}
	b.running = true
	return true
}

func (b *broker) end() {
	b.mu.Lock()
	b.running = false
	b.mu.Unlock()
}

// mayExit reports whether the broker may exit when it has been idle long
// enough: no operation runs, every rate window and the open window are empty, and no power operation was accepted (D-C89 item 6: after `accepted` the broker runs until the
// shutdown ends it or RuntimeMaxSec= does).
func (b *broker) mayExit() bool {
	if b.admin.openLeft() > 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune(b.now())
	for _, w := range b.windows() {
		if len(*w) > 0 {
			return false
		}
	}
	return !b.running && !b.power
}

// quiet reports that nothing runs that the end of the broker would cut off. The
// rate windows do not count: they guard one broker, and this one is replaced.
func (b *broker) quiet() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.running && !b.power
}

// windowEmptyAt is when the last slot leaves the windows (zero when empty).
func (b *broker) windowEmptyAt() time.Time {
	var at time.Time
	if left := b.admin.openLeft(); left > 0 {
		at = b.now().Add(left)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, w := range b.windows() {
		if len(*w) > 0 {
			if t := (*w)[len(*w)-1].Add(b.o.rateWindow); t.After(at) {
				at = t
			}
		}
	}
	return at
}

// ---- service operations (B2, B3 as amended by A3, D-C89) -------------------

var serviceVerb = map[string]string{
	opServiceStart: verbStart, opServiceStop: verbStop, opServiceRestart: verbRestart,
}

// service runs the checks in the order of B2: policy, rate, busy, the unit
// rules of B3 in their order, the state precondition, then the call and its
// verification.
func (b *broker) service(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), req.Unit); !ok {
		return answer{Code: refusal}
	}
	grant := func() code { return b.requireGrant(req) }
	if req.Plugin != "" {
		// Made for a plugin: the check of ADR 0015 P4 in its order, before
		// any unit lookup. A service operation has no host preflight in G8.2.
		if c := b.checkForPlugin(req, capabilityOf(req), nil, grant); c != "" {
			return answer{Code: c}
		}
	} else if c := grant(); c != "" {
		return answer{Code: c}
	}
	if ok, wait := b.takeRateSlot(); !ok {
		return answer{Code: codeRateLimited, RetryAfterS: wait}
	}
	if !b.begin() {
		return answer{Code: codeBusy}
	}
	defer b.end()
	u, a, ok := b.checkUnit(req.Op, req.Unit)
	if !ok {
		return a
	}
	a = b.runServiceJob(req.Op, u)
	a.ran = true
	return a
}

// checkUnit applies rules 1 to 11 of B3 (A3.4, D-C89 items 2 to 4) and the
// state precondition of B2. ok is true when the operation may run; otherwise
// a is the refusal.
func (b *broker) checkUnit(op, name string) (unitInfo, answer, bool) {
	refuse := func(c code) (unitInfo, answer, bool) { return unitInfo{}, answer{Code: c}, false }

	// Rule 1: syntax. systemctl is not started for an invalid name.
	if !validUnitName(name) {
		return refuse(codeUnitInvalid)
	}
	// Rule 2: type and template. `.service` is enforced by rule 1; a template
	// without an instance is refused.
	isTemplate, instance := splitTemplate(name)
	if isTemplate && instance == "" {
		return refuse(codeUnitTemplate)
	}
	// Rule 3: known to systemd, by the broker's own read.
	raw, c := b.showRaw(name)
	if c != "" {
		return refuse(c)
	}
	if ls := raw["LoadState"]; ls != "loaded" && ls != "masked" {
		return refuse(codeUnitUnknown) // not-found (exit 0, A2 S7) and every other LoadState
	}
	u, err := unitFacts(raw)
	if err != nil {
		return refuse(codeInternal)
	}
	// Rule 4: the canonical name.
	if u.ID != name {
		return refuse(codeUnitNotCanonical)
	}
	// Rule 5: template instances (A3.4, D-C89). The broker never brings an
	// instance into existence. An active instance passes for start and an
	// inactive one for stop: both end in already_in_state below, after the
	// deny list (D-C89 items 2 and 4).
	if isTemplate {
		switch op {
		case opServiceStart:
			if u.ActiveState != stateActive && u.ActiveState != stateFailed {
				return refuse(codeUnitTemplate)
			}
		case opServiceRestart:
			if u.ActiveState == stateInactive {
				return refuse(codeUnitTemplate) // a restart would start it (D-C89 item 3)
			}
		}
	}
	// Rule 6: masked. Stop stays allowed.
	if u.LoadState == "masked" && op != opServiceStop {
		return refuse(codeUnitMasked)
	}
	// Rule 7: transient, every operation.
	if u.Transient {
		return refuse(codeUnitTransient)
	}
	// Rule 8: one-shot tasks, every operation (A3.4).
	if u.Type == "oneshot" {
		return refuse(codeUnitOneshot)
	}
	// Rule 9: the unit's own refusal (A3.4).
	if u.RefuseManualStop && (op == opServiceStop || op == opServiceRestart) {
		return refuse(codeRefusedByUnit)
	}
	if u.RefuseManualStart && (op == opServiceStart || op == opServiceRestart) {
		return refuse(codeRefusedByUnit)
	}
	// Rule 10: the deny list, against Id and every entry of Names.
	if denyList.anyMatches(u) {
		return refuse(codeUnitDenied)
	}
	// Rule 11: restart only.
	if op == opServiceStop && restartOnly.anyMatches(u) {
		return refuse(codeOperationNotOffered)
	}
	// The state precondition of B2: start not active, stop not inactive.
	// restart has none: it starts an ordinary inactive unit (D-C89).
	if op == opServiceStart && u.ActiveState == stateActive || op == opServiceStop && u.ActiveState == stateInactive {
		return refuse(codeAlreadyInState)
	}
	return u, answer{}, true
}

// showRaw runs the show shape and checks its shape. A failed call, a non-zero
// exit, a timeout, output beyond the bound and a wrong shape are internal.
func (b *broker) showRaw(name string) (rawShow, code) {
	r, err := b.systemctl(b.o.showDeadline, shapeShow(name))
	if err != nil || r.TimedOut || r.Exit != 0 || r.Overflow {
		return nil, codeInternal
	}
	raw, err := parseShow(r.Out)
	if err != nil {
		return nil, codeInternal
	}
	return raw, ""
}

// readState reads the unit again after the call. ok is false when the read
// fails in any way; the state word is then not reported.
func (b *broker) readState(name string) (unitInfo, bool) {
	raw, c := b.showRaw(name)
	if c != "" {
		return unitInfo{}, false
	}
	u, err := unitFacts(raw)
	if err != nil {
		return unitInfo{}, false
	}
	return u, true
}

// stateAnswer is c with the state word read now, or without one when the
// read fails.
func (b *broker) stateAnswer(c code, name string) answer {
	if u, ok := b.readState(name); ok {
		return answer{Code: c, State: u.ActiveState}
	}
	return answer{Code: c}
}

// runServiceJob runs the job and verifies the result (B2, A3.3, D-C89 item 5).
func (b *broker) runServiceJob(op string, before unitInfo) answer {
	name := before.ID
	r, err := b.systemctl(b.o.opDeadline, shapeUnitJob(serviceVerb[op], name))
	if err != nil {
		return answer{Code: codeInternal}
	}
	if r.TimedOut {
		return b.stateAnswer(codeTimeout, name) // the job may continue inside systemd
	}
	if r.Exit != 0 {
		return b.stateAnswer(codeJobFailed, name)
	}
	if op != opServiceStop {
		time.Sleep(b.o.verifyDelay) // A3.3: the read about 1 s after systemctl returned
	}
	after, ok := b.readState(name)
	if !ok {
		return answer{Code: codeInternal}
	}
	good := false
	switch op {
	case opServiceStart:
		good = after.ActiveState == stateActive
	case opServiceRestart:
		good = after.ActiveState == stateActive &&
			(after.StartMonotonic != before.StartMonotonic || after.MainPID != before.MainPID)
	case opServiceStop:
		good = after.ActiveState == stateInactive || after.ActiveState == stateFailed
	}
	if !good {
		return answer{Code: codeStateUnexpected, State: after.ActiveState}
	}
	return answer{Code: codeSuccess, State: after.ActiveState}
}

// ---- power operations (B2, B6, D-C89 item 6) --------------------------------

var powerVerb = map[string]string{opSystemReboot: verbReboot, opSystemPoweroff: verbPoweroff}

// powerOp runs the checks in the order of B2: policy, busy, the update check
// of B6, once per lifetime (D-C89 item 6). Power operations use no slot of the
// rate window (D-C89 item 7). The shared lock is held until systemctl has
// returned, that is, until systemd has queued the job.
func (b *broker) powerOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	if c := b.requireGrant(req); c != "" {
		return answer{Code: c}
	}
	// S8: no reboot or shutdown in the first 180 s after boot, so that the
	// person always has a window to sign in.
	if up, err := b.admin.boot(); err != nil {
		return answer{Code: codeInternal}
	} else if up < bootWindow {
		return answer{Code: codeTooEarly}
	}
	if !b.begin() {
		return answer{Code: codeBusy}
	}
	defer b.end()
	// No restart while a package operation runs: dpkg would be cut off. The
	// same for a change of storage.
	if b.packageRunning() || b.storageRunning() {
		return answer{Code: codeBusy}
	}
	lock, ok := checkUpdate(b.o.updateDir)
	if !ok {
		return answer{Code: codeUpdateRunning}
	}
	defer lock.release()
	b.mu.Lock()
	done := b.power
	b.mu.Unlock()
	if done {
		return answer{Code: codeAlreadyRequested}
	}
	r, err := b.systemctl(b.o.opDeadline, shapePower(powerVerb[req.Op]))
	switch {
	case err != nil:
		return answer{Code: codeInternal}
	case r.TimedOut:
		return answer{Code: codeTimeout}
	case r.Exit != 0:
		return answer{Code: codeJobFailed}
	}
	b.mu.Lock()
	b.power = true
	b.mu.Unlock()
	return answer{Code: codeAccepted}
}
