package main

// The backup at the root side (ADR 0022): the broker checks the administration
// mode and starts the worker of the class backup, which gets its input from the
// service on a socket. Nothing of a backup passes through the broker.

const (
	classBackup    = "backup"
	opBackupCreate = "backup.create"

	capBackupCreate = "backup.create"

	backupSocket = "/run/oarfish/backup/stream.sock"
	// backupRate bounds the operation per minute; each one costs a key
	// derivation.
	backupRate = 6
)

// backupOp starts the worker and answers accepted; the service has the rest.
func (b *broker) backupOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + classBackup
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	if code := b.requireGrant(req); code != "" {
		return refuse(code)
	}
	class, ok := lookupClass(classBackup)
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
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeBusy)
	}
	if ok, wait := b.takeNamedSlot(req.Op, backupRate); !ok {
		a := answer{Code: codeRateLimited, RetryAfterS: wait}
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", a.Code))
		return a
	}
	b.pruneFiles()
	b.dropFiles(class.name)
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID}); {
	case err != nil:
		return refuse(codeInternal)
	}
	b.keepFiles(class.name, req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.dropFiles(class.name)
		return refuse(codeInternal)
	}
	b.recordWorkerStart(req, target)
	return answer{Code: codeAccepted}
}
