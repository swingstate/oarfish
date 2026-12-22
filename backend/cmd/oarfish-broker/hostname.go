package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// The device name at the root side (ADR 0014 A9; ONB2). Three operations of
// the core, never of a plugin:
//
//	system.hostname_set      keeps the name the system has, then lets a worker
//	                         of the class hostname set the new one through the
//	                         system's own interface. It needs the grant of the
//	                         administration mode.
//	system.hostname_revert   sets the kept name again. It takes nothing from the
//	                         request and needs no grant: the core sends it when
//	                         a change was not confirmed, also at its start.
//	system.hostname_confirm  drops the kept name. The broker does it itself.
//
// No answer, record or journal line carries a name. The kept name is one
// root-only file in the state folder; the request file of the worker holds
// the new name and is removed when the worker has ended.
const (
	opHostnameSet     = "system.hostname_set"
	opHostnameRevert  = "system.hostname_revert"
	opHostnameConfirm = "system.hostname_confirm"

	classHostname = "hostname"
	// hostnameProgram is the one other program the class may execute.
	hostnameProgram = "/usr/bin/hostnamectl"
	// hostsFile is the one file besides the results that the class may write.
	hostsFile = "/etc/hosts"
	// staticHostnameFile is where the system keeps the static name.
	staticHostnameFile = "/etc/hostname"

	// hostnameMarker, in the state folder, holds the name the device had
	// before a change that waits for its confirmation.
	hostnameMarker = "hostname-previous"

	hostnameTarget = "system/hostname"

	// The limits of system.hostname_set.
	hostnameSpacing = 30 * time.Second
	hostnamePerHour = 6

	maxHostname = 63

	// responderUnit is the system's mDNS responder where one is installed. It
	// reads the name at its start, so it is restarted after a change when it
	// runs (A9.3 item 5).
	responderUnit = "avahi-daemon.service"
)

func isHostnameOp(op string) bool {
	return op == opHostnameSet || op == opHostnameRevert || op == opHostnameConfirm
}

// hostnameRefusals are the refusals a worker of the class may give.
var hostnameRefusals = []code{codeHostnameInvalid, codeHostnameUnsupported, codeHostnameFailed}

// validHostname is the rule of ADR 0014 A9.2, the broker's copy; the vector
// internal/hostname/testdata/names.json tests it.
func validHostname(name string) bool {
	if len(name) < 1 || len(name) > maxHostname || name == "localhost" {
		return false
	}
	if name[0] == '-' || name[len(name)-1] == '-' {
		return false
	}
	digits := true
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'z', c == '-':
			digits = false
		default:
			return false
		}
	}
	return !digits
}

var errHostnameFile = errors.New("not a usable name file")

// readNameFile reads one name from a small regular file without following a
// link. ok is false when the file is not there.
func readNameFile(path string) (name string, found bool, err error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", true, errHostnameFile
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return "", true, errHostnameFile
	}
	data, err := io.ReadAll(io.LimitReader(f, 257))
	if err != nil || len(data) > 256 {
		return "", true, errHostnameFile
	}
	return strings.TrimRight(string(data), "\n"), true, nil
}

// keptHostname reads the kept previous name. found is false without the file;
// a file of another form is an error.
func (b *broker) keptHostname() (name string, found bool, err error) {
	name, found, err = readNameFile(filepath.Join(b.o.stateDir, hostnameMarker))
	if found && err == nil && !validHostname(name) {
		err = errHostnameFile
	}
	return name, found, err
}

// takeHostnameSlot bounds system.hostname_set: not within hostnameSpacing of
// the last one, and at most hostnamePerHour in an hour.
func (b *broker) takeHostnameSlot() (ok bool, waitS int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	kept := b.hostnames[:0]
	for _, t := range b.hostnames {
		if now.Sub(t) < time.Hour {
			kept = append(kept, t)
		}
	}
	b.hostnames = kept
	wait := time.Duration(0)
	if n := len(kept); n > 0 && now.Sub(kept[n-1]) < hostnameSpacing {
		wait = hostnameSpacing - now.Sub(kept[n-1])
	}
	if len(kept) >= hostnamePerHour {
		wait = max(wait, time.Hour-now.Sub(kept[0]))
	}
	if wait > 0 {
		return false, int((wait + time.Second - 1) / time.Second)
	}
	b.hostnames = append(b.hostnames, now)
	return true, 0
}

// hostnameOp runs one of the three operations.
func (b *broker) hostnameOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	done := func(code code) answer {
		b.recordWorker(req, hostnameTarget, code)
		return answer{Code: code}
	}
	if req.Op == opHostnameConfirm {
		_, found, _ := b.keptHostname()
		if !found {
			return done(codeAlreadyInState)
		}
		if err := removeFile(b.o.stateDir, hostnameMarker); err != nil {
			return done(codeInternal)
		}
		return done(codeSuccess)
	}
	op, ok := lookupOp(req.Op)
	if !ok {
		return answer{Code: codeOperationUnknown}
	}
	class, ok := lookupClass(op.Class)
	if !ok {
		return answer{Code: codeInternal}
	}
	set := req.Op == opHostnameSet
	name := req.Name
	if set {
		if !validHostname(name) {
			return done(codeHostnameInvalid)
		}
		if code := b.requireGrant(req); code != "" {
			return done(code)
		}
	}
	kept, pending, kerr := b.keptHostname()
	// The static name, from the file: the broker's own running name is a copy
	// from its start.
	current, found, err := readNameFile(b.o.hostnameFile)
	if err != nil || !found {
		return done(codeHostnameUnsupported)
	}
	if set {
		switch {
		case pending:
			return done(codeHostnamePending)
		case !validHostname(current):
			// Oarfish could not set this name again, so it does not start.
			return done(codeHostnameUnsupported)
		case current == name:
			return done(codeAlreadyInState)
		}
	} else {
		switch {
		case !pending:
			return done(codeAlreadyInState)
		case kerr != nil:
			return done(codeHostnameUnsupported)
		}
		name = kept
	}
	if !b.takeClass(class.name) {
		return done(codeBusy)
	}
	defer b.releaseClass(class.name)
	if set {
		// The slot is taken only when the worker is free, so that a refusal
		// as busy does not use it up.
		if ok, wait := b.takeHostnameSlot(); !ok {
			b.recordFailed(req, b.rec.reject(req.Op, hostnameTarget, "-", codeRateLimited))
			return answer{Code: codeRateLimited, RetryAfterS: wait}
		}
	}
	if err := b.ensureWorkerDirs(); err != nil {
		return done(codeInternal)
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return done(codeInternal)
	} else if running {
		return done(codeBusy)
	}
	if set {
		// Written before anything changes: a change that is cut short can
		// still be taken back.
		if err := writeAtomic(b.o.stateDir, hostnameMarker, []byte(current+"\n"), true); err != nil {
			return done(codeInternal)
		}
	}
	unkeep := func() {
		// Only when the system still has the name from before: otherwise the
		// kept name is what a revert needs.
		if now, found, err := readNameFile(b.o.hostnameFile); set && err == nil && found && now == current {
			_ = removeFile(b.o.stateDir, hostnameMarker)
		}
	}
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Name: name}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		unkeep()
		return done(codeBadRequest)
	case err != nil:
		unkeep()
		return done(codeInternal)
	}
	// The request names the device: it does not stay on the card.
	defer b.removeRequest(req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		unkeep()
		return done(codeInternal)
	}
	b.recordWorkerStart(req, hostnameTarget)
	a := b.awaitResult(req, class, unit)
	if a.Code != codeSuccess {
		unkeep()
		return done(a.Code)
	}
	if !set {
		if err := removeFile(b.o.stateDir, hostnameMarker); err != nil {
			b.j.line("op=" + req.Op + " cid=" + req.CorrelationID + " marker=failed")
		}
	}
	b.restartResponder(req)
	return done(codeSuccess)
}

// restartResponder restarts the system's mDNS responder when it runs, so that
// it publishes the name the system has now. A device without it, or with it
// stopped, is left alone, and a failure does not fail the operation.
func (b *broker) restartResponder(req request) {
	word := "not_active"
	if raw, c := b.showRaw(responderUnit); c == "" && raw["ActiveState"] == "active" {
		word = "restarted"
		if r, err := b.systemctl(b.o.opDeadline, shapeUnitJob(verbRestart, responderUnit)); err != nil || r.TimedOut || r.Exit != 0 {
			word = "failed"
		}
	}
	b.j.line("op=" + req.Op + " cid=" + req.CorrelationID + " mdns=" + word)
}
