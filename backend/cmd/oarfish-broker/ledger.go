package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// The ledger and the host preflight at the root side (ADR 0015 P10 H3, H4;
// G8.2). The ledger /var/lib/oarfish-broker/managed.json says which host
// objects Oarfish set up or was allowed to use. Only an operation that made
// the change writes it; the core reads it through host.ledger.
const (
	opHostLedger = "host.ledger"
	opHostProbe  = "host.probe"

	ledgerFile    = "managed.json"
	ledgerSchema  = 1
	maxLedgerSize = 32 << 10
	maxLedgerRows = 64

	// The diagnostic object of host.probe: kind diagnostic, ref probe. Its
	// presence on the host is a marker file that nothing of Oarfish makes;
	// the device check makes it by hand to play a foreign object.
	diagnosticKind   = "diagnostic"
	diagnosticRef    = "probe"
	diagnosticMarker = "/run/oarfish-host-probe"

	hostActionClaim   = "claim"
	hostActionRelease = "release"

	preflightHexLen = 64
)

// hostState is the state of a host object (ADR 0015 P10 H3), a closed type.
type hostState string

const (
	hostAbsent  hostState = "absent"
	hostForeign hostState = "foreign"
	hostInUse   hostState = "in_use"
	hostManaged hostState = "managed"
	hostDrifted hostState = "drifted"
)

var hostStates = []hostState{hostAbsent, hostForeign, hostInUse, hostManaged, hostDrifted}

// How a state changes: an operation of Oarfish that made the change, a
// confirmed Change-level request that names the object (the only way to
// in_use, H4 rule 2), or what the facts show without an action of Oarfish.
type hostHow int

const (
	byOperation hostHow = iota
	byConfirmedUse
	byObservation
)

// hostTransitions is H3 as a table. Adoption (foreign or in use to managed) is
// a confirmed request that names the object (D-C130; H5 had deferred it).
var hostTransitions = map[[2]hostState]hostHow{
	{hostAbsent, hostManaged}:  byOperation,    // Oarfish installed it
	{hostManaged, hostAbsent}:  byOperation,    // Oarfish removed it
	{hostDrifted, hostAbsent}:  byOperation,    // removed, or a missing object drops its entry
	{hostForeign, hostInUse}:   byConfirmedUse, // the person confirmed the use in a dialog that names it
	{hostForeign, hostManaged}: byConfirmedUse, // the person confirmed the takeover in a dialog that names it
	{hostInUse, hostManaged}:   byConfirmedUse, // the same, of one already used
	{hostInUse, hostForeign}:   byOperation,    // the use ended; the object stays
	{hostManaged, hostDrifted}: byObservation,  // changed outside Oarfish
	{hostDrifted, hostManaged}: byObservation,  // as expected again
	{hostInUse, hostAbsent}:    byObservation,  // gone outside Oarfish
	{hostAbsent, hostForeign}:  byObservation,  // set up outside Oarfish
	{hostForeign, hostAbsent}:  byObservation,  // removed outside Oarfish
}

// hostTransitionAllowed reports whether from can become to in the way how.
func hostTransitionAllowed(from, to hostState, how hostHow) bool {
	h, ok := hostTransitions[[2]hostState{from, to}]
	return ok && h == how
}

// ledgerEntry is one row of the ledger. It holds no secret, host name, user
// name or address: a kind and a ref of compiled-in sets, a state, the
// correlation id of the operation, the plugin ("-" for the core) and a time.
type ledgerEntry struct {
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
	State  string `json:"state"`
	CID    string `json:"cid"`
	Plugin string `json:"plugin"`
	Time   string `json:"time"`
}

type ledgerFileForm struct {
	Schema  int           `json:"schema"`
	Entries []ledgerEntry `json:"entries"`
}

var errLedger = errors.New("ledger not usable")

// The kinds and refs the ledger may hold: the diagnostic object of host.probe
// and, since G9.1, the package Tailscale.
var ledgerObjects = map[string][]string{diagnosticKind: {diagnosticRef}, packageKind: {tailscaleRef, podmanRef, dockerRef}}

// decodeLedger is the strict decoder: at most maxLedgerSize, the members
// schema and entries only, schema 1 (another one, also a newer one, is
// refused and never reset), at most maxLedgerRows rows of the strict form,
// each object of ledgerObjects at most once.
func decodeLedger(data []byte) ([]ledgerEntry, error) {
	if len(data) > maxLedgerSize {
		return nil, errLedger
	}
	m, err := strictMembers(data, []string{"schema", "entries"})
	if err != nil || len(m) != 2 || string(bytes.TrimSpace(m["schema"])) != "1" {
		return nil, errLedger
	}
	var raws []json.RawMessage
	if json.Unmarshal(m["entries"], &raws) != nil || raws == nil || len(raws) > maxLedgerRows {
		return nil, errLedger
	}
	out := make([]ledgerEntry, 0, len(raws))
	for _, raw := range raws {
		rm, err := strictMembers(raw, []string{"kind", "ref", "state", "cid", "plugin", "time"})
		if err != nil || len(rm) != 6 {
			return nil, errLedger
		}
		var e ledgerEntry
		for _, f := range []struct {
			key string
			dst *string
		}{{"kind", &e.Kind}, {"ref", &e.Ref}, {"state", &e.State}, {"cid", &e.CID}, {"plugin", &e.Plugin}, {"time", &e.Time}} {
			var s *string
			if json.Unmarshal(rm[f.key], &s) != nil || s == nil {
				return nil, errLedger
			}
			*f.dst = *s
		}
		if !slices.Contains(ledgerObjects[e.Kind], e.Ref) ||
			(e.State != string(hostManaged) && e.State != string(hostInUse)) ||
			!validCorrelationID(e.CID) || (e.Plugin != "-" && !validPluginForm(e.Plugin)) {
			return nil, errLedger
		}
		if _, err := time.Parse(time.RFC3339, e.Time); err != nil {
			return nil, errLedger
		}
		for _, o := range out {
			if o.Kind == e.Kind && o.Ref == e.Ref {
				return nil, errLedger
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// readLedger reads the ledger; a missing file is an empty ledger.
func (b *broker) readLedger() ([]ledgerEntry, error) {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, ledgerFile), maxLedgerSize)
	if errors.Is(err, os.ErrNotExist) {
		return []ledgerEntry{}, nil
	}
	if err != nil {
		return nil, errLedger
	}
	return decodeLedger(data)
}

// writeLedger writes the whole ledger atomically.
func (b *broker) writeLedger(entries []ledgerEntry) error {
	if entries == nil {
		entries = []ledgerEntry{}
	}
	data, err := json.Marshal(ledgerFileForm{Schema: ledgerSchema, Entries: entries})
	if err != nil {
		return err
	}
	return writeAtomic(b.o.stateDir, ledgerFile, append(data, '\n'), true)
}

// hostLedger answers host.ledger (level State): the entries as they are.
func (b *broker) hostLedger(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	b.dropGone() // closes an ended package operation and notes a removal by hand
	b.ledgerMu.Lock()
	defer b.ledgerMu.Unlock()
	entries, err := b.readLedger()
	if err != nil {
		return answer{Code: codeInternal}
	}
	return answer{Code: codeSuccess, Ledger: &entries}
}

// validPreflight is the form of a preflight id: 64 lowercase hexadecimal
// digits, the SHA-256 of the facts the page showed (H4 rule 3).
func validPreflight(s string) bool { return len(s) == preflightHexLen && isLowerHex(s) }

// hostCodes are the refusals of H4 rule 5. A worker's refusal outside this set
// makes its result invalid.
var hostCodes = []code{
	codeHostForeignPresent, codeHostUseNotConfirmed, codeHostNotManaged, codeHostPortInUse,
	codeHostProviderConflict, codeHostNetworkManagerConflict, codeHostFirewallConflict,
	codeHostChanged, codeHostUnknown,
}

// applyHostProbe makes the change of a host.probe that the worker allowed: a
// claim adds the diagnostic object to the ledger as managed, a release drops
// it. It runs with the ledger lock and the class slot held, so the ledger is
// the one the broker gave the worker. A row that is no longer as the worker
// saw it is host_changed.
func (b *broker) applyHostProbe(req request, managedBefore bool, after string) answer {
	entries, err := b.readLedger()
	if err != nil {
		return answer{Code: codeHostUnknown}
	}
	i := slices.IndexFunc(entries, func(e ledgerEntry) bool { return e.Kind == diagnosticKind && e.Ref == diagnosticRef })
	if (i >= 0) != managedBefore {
		return answer{Code: codeHostChanged}
	}
	switch req.Action {
	case hostActionClaim:
		if !hostTransitionAllowed(hostAbsent, hostManaged, byOperation) || i >= 0 {
			return answer{Code: codeInternal}
		}
		entries = append(entries, ledgerEntry{Kind: diagnosticKind, Ref: diagnosticRef, State: string(hostManaged),
			CID: req.CorrelationID, Plugin: "-", Time: b.now().UTC().Format(time.RFC3339)})
		if err := b.writeLedger(entries); err != nil {
			return answer{Code: codeInternal}
		}
		return answer{Code: codeSuccess, HostState: after}
	case hostActionRelease:
		if i < 0 {
			return answer{Code: codeInternal}
		}
		entries = slices.Delete(entries, i, i+1)
		if err := b.writeLedger(entries); err != nil {
			return answer{Code: codeInternal}
		}
		return answer{Code: codeSuccess, HostState: after}
	}
	return answer{Code: codeInternal}
}
