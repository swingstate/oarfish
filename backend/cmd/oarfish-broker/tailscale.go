package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"
)

// Tailscale at the root side (ADR 0016 T2, T3; G9.1 and G9.2). The operations
// here are carried by the worker class tailscale and exist only for a plugin.
//
//	tailscale.status  reads the daemon's state, for an object that the ledger
//	                  holds (in_use or managed). It changes nothing but drops
//	                  an in_use entry when the program is gone (H3: in_use to
//	                  absent, by observation).
//	tailscale.use     records the confirmed use of a foreign Tailscale: the
//	                  Change-level request that names the object, the only way
//	                  to in_use (ADR 0015 P10 H4 rule 2). The worker reads the
//	                  host fact itself and compares the preflight id.
//	tailscale.login_start, .logout
//	                  sign a daemon Oarfish set up in (the daemon then holds a
//	                  login address, which the status answers) and out.
//	tailscale.up, .down
//	                  connect and disconnect; a daemon Oarfish only uses gets
//	                  the bare commands, which change none of its settings.
//	tailscale.shields_down, .shields_up
//	                  keep the shield of a daemon Oarfish set up (ADR 0012 A6
//	                  T-7) and set it on the running daemon; login_start and up
//	                  carry the kept value from then on.
//
// They need a grant of the administration mode, except shields_up: bringing
// the shield up is always safe, and the core does it on its own, after a
// change that was not confirmed, at its start and after a plugin change. It
// is refused only when the ledger does not hold a daemon Oarfish set up; the
// plugin need not be active and the switch against plugins does not stop it.
// None has an argument.
const (
	opTailscaleStatus = "tailscale.status"
	opTailscaleUse    = "tailscale.use"
	opTailscaleLogin  = "tailscale.login_start"
	opTailscaleUp     = "tailscale.up"
	opTailscaleDown   = "tailscale.down"
	opTailscaleLogout = "tailscale.logout"
	// tailscale.adopt: a foreign Tailscale, used or not, becomes one Oarfish
	// manages, after the person confirmed it in a dialog that names it.
	opTailscaleAdopt = "tailscale.adopt"
	// The kept shield of a managed daemon.
	opTailscaleShieldsDown = "tailscale.shields_down"
	opTailscaleShieldsUp   = "tailscale.shields_up"

	// The two values of the kept shield. up is the default of ADR 0016 T8.
	shieldsUp   = "up"
	shieldsDown = "down"
	// shieldsMarker, in the state folder, says that the kept shield is down.
	// A file of its own and not a member of the ledger, so that the broker of
	// an earlier component set still reads the ledger; that broker ignores the
	// file and brings the shield up again with its next up.
	shieldsMarker = "tailscale-shields-down"

	capTailscaleRead    = "tailscale.read"
	capTailscaleControl = "tailscale.control"

	// The ledger object of Tailscale.
	packageKind  = "package"
	tailscaleRef = "tailscale"

	// statusSpacing: a second read of the status within this time is refused.
	statusSpacing = 2 * time.Second
	// loginSpacing and controlSpacing: the same for one operation of the
	// control operations.
	loginSpacing   = 30 * time.Second
	controlSpacing = 10 * time.Second

	refusalNone = "none"
)

func isTailscaleOp(op string) bool {
	return op == opTailscaleStatus || op == opTailscaleUse || op == opTailscaleAdopt || isControlOp(op)
}

func isControlOp(op string) bool {
	return op == opTailscaleLogin || op == opTailscaleUp || op == opTailscaleDown || op == opTailscaleLogout ||
		op == opTailscaleShieldsDown || op == opTailscaleShieldsUp
}

// ownOnly are the control operations for a daemon Oarfish set up, never for
// one it only uses.
func ownOnly(op string) bool {
	return op == opTailscaleLogin || op == opTailscaleLogout || op == opTailscaleShieldsDown || op == opTailscaleShieldsUp
}

// carriesShield are the operations whose worker request names the kept shield.
func carriesShield(op string) bool { return op == opTailscaleLogin || op == opTailscaleUp }

// The refusals a worker may give, per operation. Anything else makes its
// result invalid.
var (
	statusRefusals = []code{codeTailscaleNotInstalled, codeTailscaleDaemonUnreachable, codeTailscaleOutputInvalid, codeTailscaleCLIFailed}
	useRefusals    = []code{codeTailscaleNotInstalled, codeHostChanged, codeHostUnknown}
	adoptRefusals  = []code{codeTailscaleNotInstalled, codeHostChanged, codeHostUnknown, codeHostForeignPresent}

	controlRefusals = []code{codeTailscaleNotInstalled, codeTailscaleDaemonUnreachable, codeTailscaleOutputInvalid,
		codeTailscaleCLIFailed, codeTailscaleState, codeHostNotManaged, codeTailscaleLoginURLInvalid}
)

// loginURLForm is the only login address the broker passes on; the worker
// checks the same form before (ADR 0016 T3).
var loginURLForm = regexp.MustCompile(`^https://login\.tailscale\.com/a/[A-Za-z0-9]{12,32}$`)

// The bounds of the status that the broker passes on. The worker applies the
// same ones; the broker checks them again because the result file is input.
const (
	maxStatusResultBytes = 8 << 10
	maxTailnetRunes      = 128
	maxNodeRunes         = 63
	maxVersionRunes      = 32
	maxAddresses         = 4
	maxHealth            = 4
	maxHealthRunes       = 200
)

// backendStates are the state words of the vendor's daemon that Oarfish knows.
var backendStates = []string{"NoState", "InUseOtherUser", "NeedsLogin", "NeedsMachineAuth", "Stopped", "Starting", "Running"}

// tailscaleStatus is what tailscale.status answers: the fields of ADR 0016 T4
// and nothing else of the daemon's answer.
type tailscaleStatus struct {
	State     string   `json:"state"`
	Tailnet   string   `json:"tailnet"`
	Node      string   `json:"node"`
	Addresses []string `json:"addresses"`
	Version   string   `json:"version"`
	Health    []string `json:"health"`
	// LoginURL is the address of an open login, empty without one.
	LoginURL string `json:"login_url"`
	// Offline: the daemon runs, but the tailnet does not see the node. Left
	// out when false, so that an older service still reads the answer.
	Offline bool `json:"offline,omitempty"`
}

var statusKeys = []string{"state", "tailnet", "node", "addresses", "version", "health", "login_url"}

// decodeTailscaleStatus is the strict form of the member tailscale of a
// successful status result.
func decodeTailscaleStatus(raw []byte) (tailscaleStatus, error) {
	var s tailscaleStatus
	m, err := strictMembers(raw, append(slices.Clone(statusKeys), "offline"))
	want := len(statusKeys)
	if _, has := m["offline"]; has {
		want++
	}
	if err != nil || len(m) != want {
		return s, errResult
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&s) != nil {
		return tailscaleStatus{}, errResult
	}
	text := func(v string, most int) bool { return utf8.RuneCountInString(v) <= most && plainText(v) }
	switch {
	case !slices.Contains(backendStates, s.State),
		!text(s.Tailnet, maxTailnetRunes), !text(s.Node, maxNodeRunes), !text(s.Version, maxVersionRunes),
		s.Addresses == nil || len(s.Addresses) > maxAddresses,
		s.Health == nil || len(s.Health) > maxHealth,
		s.LoginURL != "" && (s.State != "NeedsLogin" || !loginURLForm.MatchString(s.LoginURL)):
		return tailscaleStatus{}, errResult
	}
	for _, a := range s.Addresses {
		if ip, err := netip.ParseAddr(a); err != nil || ip.Zone() != "" || ip.String() != a {
			return tailscaleStatus{}, errResult
		}
	}
	for _, h := range s.Health {
		if h == "" || !text(h, maxHealthRunes) {
			return tailscaleStatus{}, errResult
		}
	}
	return s, nil
}

// plainText: no control character.
func plainText(s string) bool {
	for _, r := range s {
		if r < 0x20 || r >= 0x7f && r <= 0x9f {
			return false
		}
	}
	return true
}

// tailscaleEntry finds the ledger's entry of Tailscale.
func tailscaleEntry(entries []ledgerEntry) int {
	return slices.IndexFunc(entries, func(e ledgerEntry) bool { return e.Kind == packageKind && e.Ref == tailscaleRef })
}

// takeStatusSlot refuses a second status read within statusSpacing.
func (b *broker) takeStatusSlot() (ok bool, waitS int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if !b.lastStatus.IsZero() && now.Sub(b.lastStatus) < statusSpacing {
		return false, int(statusSpacing / time.Second)
	}
	b.lastStatus = now
	return true, 0
}

// takeControlSlot refuses a second start of one control operation within its
// spacing.
func (b *broker) takeControlSlot(op string) (ok bool, waitS int) {
	spacing := controlSpacing
	if op == opTailscaleLogin {
		spacing = loginSpacing
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if last, has := b.controlAt[op]; has && now.Sub(last) < spacing {
		return false, int((spacing - now.Sub(last) + time.Second - 1) / time.Second)
	}
	if b.controlAt == nil {
		b.controlAt = map[string]time.Time{}
	}
	b.controlAt[op] = now
	return true, 0
}

// tailscaleOp runs one operation of the class tailscale: policy, the check of
// P4 for the plugin (with the ledger as the preflight and, for a change, the
// grant as the proof), the rate, then the worker.
//
// A read of the status writes no line of the record: it changes nothing, and a
// page that is open asks again and again. Its refusals are counted in the
// summary. Every other operation is a change and has its lines.
func (b *broker) tailscaleOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	op, ok := lookupOp(req.Op)
	if !ok {
		return answer{Code: codeOperationUnknown}
	}
	class, ok := lookupClass(op.Class)
	if !ok {
		return answer{Code: codeInternal}
	}
	target := "worker/" + class.name
	read, control := req.Op == opTailscaleStatus, isControlOp(req.Op)
	capability := capTailscaleRead
	if control || req.Op == opTailscaleAdopt {
		capability = capTailscaleControl
	}
	managed := false
	refuse := func(code code) answer {
		if read {
			b.recordFailed(req, b.rec.reject(req.Op, target, req.Plugin, code))
		} else {
			b.recordWorker(req, target, code)
		}
		return answer{Code: code}
	}

	held := func() code {
		b.ledgerMu.Lock()
		defer b.ledgerMu.Unlock()
		entries, err := b.readLedger()
		wantEntry := read || control
		if i := tailscaleEntry(entries); err == nil && i >= 0 {
			managed = entries[i].State == string(hostManaged)
		}
		switch {
		case err != nil:
			return codeHostUnknown // unknown is not absent (H4 rule 4)
		case req.Op == opTailscaleAdopt:
			if managed {
				return codeAlreadyInState
			}
			return ""
		case ownOnly(req.Op) && !managed:
			return codeHostNotManaged
		case wantEntry && tailscaleEntry(entries) < 0:
			return codeHostUseNotConfirmed
		case !wantEntry && tailscaleEntry(entries) >= 0:
			return codeAlreadyInState
		}
		return ""
	}
	var proof func() code
	// closing skips the grant chain on purpose (ADR 0012 A6 T-7): the core
	// brings the shield up on its own, at its start, after a change that was
	// not confirmed, after a plugin change and in its keeper, where no person
	// and no grant exist; requiring one would leave the shield down exactly
	// then. A security review flagged the missing authorization (CWE-862);
	// the exception stays deliberate because the direction is restrictive
	// (shield up is more protection), the peer is the core's uid alone
	// (SO_PEERCRED, policy.go), the ledger must hold a daemon Oarfish set up,
	// and takeControlSlot rate-limits the operation.
	// TestShieldsUpIsTheCoresOwn pins the behavior.
	closing := req.Op == opTailscaleShieldsUp
	if !read && !closing {
		proof = func() code { return b.requireGrant(req) }
		// Not while the package is installed or removed: the object is not
		// foreign then.
		if b.packageRunning() {
			return refuse(codeOSBusy)
		}
	}
	check := func() code { return b.checkForPlugin(req, capability, held, proof) }
	if closing {
		check = func() code {
			if _, ok := pluginByID(req.Plugin); !ok {
				return codePluginUnknown
			}
			return held()
		}
	}
	if code := check(); code != "" {
		return refuse(code)
	}
	if read {
		if ok, wait := b.takeStatusSlot(); !ok {
			b.recordFailed(req, b.rec.reject(req.Op, target, req.Plugin, codeRateLimited))
			return answer{Code: codeRateLimited, RetryAfterS: wait}
		}
	}
	if !b.takeClass(class.name) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(class.name)
	// The slot of a control operation is taken only when the worker is free,
	// so that a refusal as busy does not use it up.
	if control {
		if ok, wait := b.takeControlSlot(req.Op); !ok {
			b.recordFailed(req, b.rec.reject(req.Op, target, req.Plugin, codeRateLimited))
			return answer{Code: codeRateLimited, RetryAfterS: wait}
		}
	}
	if err := b.ensureWorkerDirs(); err != nil {
		return refuse(codeInternal)
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeBusy)
	}
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Preflight: req.Preflight}
	if control {
		wr.Managed = &managed
	}
	if req.Op == opTailscaleShieldsDown || closing {
		// The kept value is written before the worker runs: a daemon that is
		// stopped gets it with its next up, and a worker that fails leaves the
		// value the core asked for, which it sends again.
		if err := b.keepShield(!closing); err != nil {
			return refuse(codeInternal)
		}
	}
	if carriesShield(req.Op) {
		wr.Shields = shieldsUp
		if b.keptShieldDown() {
			wr.Shields = shieldsDown
		}
	}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		return refuse(codeBadRequest)
	case err != nil:
		return refuse(codeInternal)
	}
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.removeRequest(req.CorrelationID)
		return refuse(codeInternal)
	}
	if !read {
		b.recordWorkerStart(req, target)
	}
	a := b.awaitResult(req, class, unit)
	switch {
	case read:
		if a.Code == codeTailscaleNotInstalled {
			b.dropUse(req)
		}
		if a.Code != codeSuccess {
			return refuse(a.Code)
		}
		if a.Tailscale != nil && a.Tailscale.LoginURL != "" {
			// The address is not left on the card (ADR 0016 T3 step 8).
			b.removeResult(req.CorrelationID)
		}
		return a
	case a.Code == codeSuccess && req.Op == opTailscaleAdopt:
		a = b.applyAdopt(req)
	case a.Code == codeSuccess && !control:
		a = b.applyUse(req)
	}
	b.recordWorker(req, target, a.Code)
	return a
}

// applyUse writes the ledger entry of a confirmed use.
func (b *broker) applyUse(req request) answer {
	b.ledgerMu.Lock()
	defer b.ledgerMu.Unlock()
	entries, err := b.readLedger()
	if err != nil {
		return answer{Code: codeHostUnknown}
	}
	if tailscaleEntry(entries) >= 0 {
		return answer{Code: codeHostChanged}
	}
	if !hostTransitionAllowed(hostForeign, hostInUse, byConfirmedUse) {
		return answer{Code: codeInternal}
	}
	entries = append(entries, ledgerEntry{Kind: packageKind, Ref: tailscaleRef, State: string(hostInUse),
		CID: req.CorrelationID, Plugin: req.Plugin, Time: b.now().UTC().Format(time.RFC3339)})
	if err := b.writeLedger(entries); err != nil {
		return answer{Code: codeInternal}
	}
	return answer{Code: codeSuccess, HostState: string(hostInUse)}
}

// applyAdopt writes the ledger entry of a confirmed takeover: from foreign or
// in use to managed.
func (b *broker) applyAdopt(req request) answer {
	b.ledgerMu.Lock()
	defer b.ledgerMu.Unlock()
	entries, err := b.readLedger()
	if err != nil {
		return answer{Code: codeHostUnknown}
	}
	i, from := tailscaleEntry(entries), hostForeign
	if i >= 0 {
		from = hostState(entries[i].State)
	}
	if !hostTransitionAllowed(from, hostManaged, byConfirmedUse) {
		return answer{Code: codeHostChanged}
	}
	e := ledgerEntry{Kind: packageKind, Ref: tailscaleRef, State: string(hostManaged), CID: req.CorrelationID, Plugin: req.Plugin,
		Time: b.now().UTC().Format(time.RFC3339)}
	if i < 0 {
		entries = append(entries, e)
	} else {
		entries[i] = e
	}
	if err := b.writeLedger(entries); err != nil {
		return answer{Code: codeInternal}
	}
	// A daemon taken over starts with the shield up.
	if b.keepShield(false) != nil {
		b.j.line("op=" + req.Op + " cid=" + req.CorrelationID + " shields=failed")
	}
	return answer{Code: codeSuccess, HostState: string(hostManaged)}
}

// dropUse ends the use of an object that is gone. A managed entry stays: it
// says what Oarfish set up, and only an operation removes it.
func (b *broker) dropUse(req request) {
	b.ledgerMu.Lock()
	defer b.ledgerMu.Unlock()
	entries, err := b.readLedger()
	if err != nil {
		return
	}
	i := tailscaleEntry(entries)
	if i < 0 || entries[i].State != string(hostInUse) {
		return
	}
	if err := b.writeLedger(slices.Delete(entries, i, i+1)); err != nil {
		b.j.line("op=" + req.Op + " cid=" + req.CorrelationID + " ledger=failed")
	}
}

// endUses drops the in_use entries of a plugin that is removed: the person
// confirmed the use for that installation.
func (b *broker) endUses(plugin string) error {
	b.ledgerMu.Lock()
	defer b.ledgerMu.Unlock()
	entries, err := b.readLedger()
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(entries), func(e ledgerEntry) bool {
		return e.Plugin == plugin && e.State == string(hostInUse)
	})
	if len(kept) == len(entries) {
		return nil
	}
	return b.writeLedger(kept)
}
