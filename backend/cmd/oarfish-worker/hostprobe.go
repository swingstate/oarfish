package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
)

// host.probe (ADR 0015 P10 H3, H4; G8.2). The worker reads the host part of
// the diagnostic object itself and decides; the core's facts are for the page
// only. The broker gives it the ledger fact (whether the ledger holds the
// object), because the ledger is the broker's own record. The worker changes
// nothing: the broker writes the ledger when the result allows the change.
//
// The states of the diagnostic object, from the marker file and the ledger:
//
//	marker absent,  not in the ledger: absent
//	marker present, not in the ledger: foreign  (set up outside Oarfish)
//	marker absent,  in the ledger:     managed  (the object lives in the ledger)
//	marker present, in the ledger:     drifted  (changed outside Oarfish)
//
// A marker that cannot be read (any error but "does not exist", or not a
// regular file) is unknown, never absent (H4 rule 4).

// preflightID is the SHA-256 of the facts the page shows (H4 rule 3). The core
// computes the same text from the facts it shows; TestPreflightVector holds a
// vector that the core's test holds too.
func preflightID(kind, ref, state string) string {
	sum := sha256.Sum256([]byte("oarfish-preflight-1\n" + kind + "\n" + ref + "\n" + state + "\n"))
	return hex.EncodeToString(sum[:])
}

// markerFact is present, absent or unknown.
func markerFact(path string) string {
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "absent"
	case err != nil || !fi.Mode().IsRegular():
		return "unknown"
	}
	return "present"
}

// diagnosticState is the state of the diagnostic object, or "unknown".
func diagnosticState(marker string, managed bool) string {
	switch m := markerFact(marker); {
	case m == "unknown":
		return "unknown"
	case m == "absent" && !managed:
		return "absent"
	case m == "present" && !managed:
		return "foreign"
	case m == "absent" && managed:
		return "managed"
	default:
		return "drifted"
	}
}

// hostProbe answers the refusal ("none" when the change may be made) and the
// state: after the change when it is allowed, else as found. The checks come
// in the order of H4: unknown first, then the preflight id, then the rule of
// the action.
func hostProbe(req request, marker string) (refusal, state string) {
	state = diagnosticState(marker, *req.Managed)
	if state == "unknown" {
		return "host_unknown", state
	}
	if preflightID("diagnostic", "probe", state) != req.Preflight {
		return "host_changed", state
	}
	switch req.Action {
	case "claim":
		switch state {
		case "absent":
			return "none", "managed"
		case "foreign", "in_use":
			return "host_foreign_present", state
		}
		return "already_in_state", state // managed or drifted: Oarfish holds it already
	case "release":
		switch state {
		case "managed":
			return "none", "absent"
		case "drifted":
			return "none", "foreign" // the entry is dropped; the object outside stays
		}
		return "host_not_managed", state // absent, foreign, in_use: Oarfish did not set it up
	}
	return "host_unknown", state
}
