package main

// The journal view (ADR 0027): the broker checks the closed arguments and
// starts the worker of the class journal, which gets the search text from the
// service on a socket and answers there. No journal line passes through the
// broker.

import (
	"errors"
	"regexp"
)

const (
	classJournal  = "journal"
	opJournalRead = "journal.read"

	journalSocket  = "/run/oarfish/journal/stream.sock"
	journalProgram = "/usr/bin/journalctl"
	// journalRate is how many reads are accepted per rateWindow.
	journalRate = 30
)

// journalCursor is the form of a cursor of journalctl.
var journalCursor = regexp.MustCompile(`^s=[0-9a-f]{32};i=[0-9a-f]{1,16};b=[0-9a-f]{32};m=[0-9a-f]{1,16};t=[0-9a-f]{1,16};x=[0-9a-f]{1,16}$`)

// journalWork is the member journal of a request file.
type journalWork struct {
	Since    string `json:"since"`
	Priority string `json:"priority"`
	Unit     string `json:"unit,omitempty"`
	Before   string `json:"before,omitempty"`
}

// validJournal holds the arguments to their closed sets.
func validJournal(w journalWork) bool {
	switch w.Since {
	case "15m", "1h", "boot":
	default:
		return false
	}
	switch w.Priority {
	case "all", "notice", "warning", "error":
	default:
		return false
	}
	if w.Unit != "" && w.Unit != "kernel" && !validUnitName(w.Unit) {
		return false
	}
	return w.Before == "" || journalCursor.MatchString(w.Before)
}

// journalOp starts the worker and answers accepted; the service has the rest.
func (b *broker) journalOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + classJournal
	counted := func(a answer) answer {
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", a.Code))
		return a
	}
	refuse := func(code code) answer { return counted(answer{Code: code}) }
	work := journalWork{Since: req.Since, Priority: req.Priority, Unit: req.Unit, Before: req.Before}
	if !validJournal(work) {
		return refuse(codeBadRequest)
	}
	class, ok := lookupClass(classJournal)
	if !ok {
		return refuse(codeInternal)
	}
	if !b.takeClass(class.name) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(class.name)
	if b.ensureWorkerDirs() != nil {
		return refuse(codeInternal)
	}
	if running, ok := b.unitRunning(workerUnit(class.name)); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeBusy)
	}
	if ok, wait := b.takeNamedSlot(req.Op, journalRate); !ok {
		return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	b.pruneFiles()
	b.dropFiles(class.name)
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Journal: &work}); {
	case errors.Is(err, errExists):
		return refuse(codeBadRequest)
	case err != nil:
		return refuse(codeInternal)
	}
	b.keepFiles(class.name, req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.dropFiles(class.name)
		return refuse(codeInternal)
	}
	return counted(answer{Code: codeAccepted})
}
