package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"time"
	"unicode/utf8"
)

// Tailscale at the root side (G9.1, ADR 0016 T2). Both operations are carried
// by the worker class tailscale and exist only for a plugin.
//
//	tailscale.status  reads the daemon's state, for an object that the ledger
//	                  holds (in_use or managed). It changes nothing but drops
//	                  an in_use entry when the program is gone (H3: in_use to
//	                  absent, by observation).
//	tailscale.use     records the confirmed use of a foreign Tailscale: the
//	                  Change-level request that names the object, the only way
//	                  to in_use (ADR 0015 P10 H4 rule 2). The worker reads the
//	                  host fact itself and compares the preflight id.
const (
	opTailscaleStatus = "tailscale.status"
	opTailscaleUse    = "tailscale.use"

	capTailscaleRead = "tailscale.read"

	// The ledger object of Tailscale.
	packageKind  = "package"
	tailscaleRef = "tailscale"

	// statusSpacing: a second read of the status within this time is refused.
	statusSpacing = 2 * time.Second

	refusalNone = "none"
)

func isTailscaleOp(op string) bool { return op == opTailscaleStatus || op == opTailscaleUse }

// The refusals a worker may give, per operation. Anything else makes its
// result invalid.
var (
	statusRefusals = []code{codeTailscaleNotInstalled, codeTailscaleDaemonUnreachable, codeTailscaleOutputInvalid, codeTailscaleCLIFailed}
	useRefusals    = []code{codeTailscaleNotInstalled, codeHostChanged, codeHostUnknown}
)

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
}

var statusKeys = []string{"state", "tailnet", "node", "addresses", "version", "health"}

// decodeTailscaleStatus is the strict form of the member tailscale of a
// successful status result.
func decodeTailscaleStatus(raw []byte) (tailscaleStatus, error) {
	var s tailscaleStatus
	m, err := strictMembers(raw, statusKeys)
	if err != nil || len(m) != len(statusKeys) {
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
		s.Health == nil || len(s.Health) > maxHealth:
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

// tailscaleOp runs one of the two operations: policy, the check of P4 for the
// plugin (with the ledger as the preflight and, for the use, the grant as the
// proof), the rate, then the worker.
//
// A read of the status writes no line of the record: it changes nothing, and a
// page that is open asks again and again. Its refusals are counted in the
// summary. The use of a foreign object is a change and has its lines.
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
	read := req.Op == opTailscaleStatus
	refuse := func(code code) answer {
		if read {
			b.recordFailed(req, b.rec.reject(req.Op, target, req.Plugin, code))
		} else {
			b.recordWorker(req, target, code)
		}
		return answer{Code: code}
	}

	held := func(wantEntry bool) code {
		b.ledgerMu.Lock()
		defer b.ledgerMu.Unlock()
		entries, err := b.readLedger()
		switch {
		case err != nil:
			return codeHostUnknown // unknown is not absent (H4 rule 4)
		case wantEntry && tailscaleEntry(entries) < 0:
			return codeHostUseNotConfirmed
		case !wantEntry && tailscaleEntry(entries) >= 0:
			return codeAlreadyInState
		}
		return ""
	}
	var proof func() code
	if !read {
		proof = func() code { return b.requireGrant(req) }
		// Not while the package is installed or removed: the object is not
		// foreign then.
		if b.packageRunning() {
			return refuse(codeOSBusy)
		}
	}
	if code := b.checkForPlugin(req, capTailscaleRead, func() code { return held(read) }, proof); code != "" {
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
		return a
	case a.Code == codeSuccess:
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
