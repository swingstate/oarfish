// apps.list_accept (ADR 0023 A2): a worker without network reads the app list
// that the service downloaded, verifies it against the key list the update
// helper stored, and keeps it root-owned. The request has no argument: the
// files come from one fixed place, and the signature decides.

package main

import (
	"errors"
)

const (
	opAppsListAccept = "apps.list_accept"
	classAppsList    = "apps-list"

	// appsDir is the folder of the accepted list below the state directory.
	appsDir = "apps"
	// appsPerMinute bounds the requests: there is no grant.
	appsPerMinute = 3
)

const (
	codeAppListMissing   code = "app_list_missing"
	codeAppListInvalid   code = "app_list_invalid"
	codeAppListSignature code = "app_list_signature"
	codeAppListOld       code = "app_list_old"
	codeAppListConflict  code = "app_list_conflict"
)

// appListRefusals are the refusals a worker may give for the operation.
var appListRefusals = []code{codeAppListMissing, codeAppListInvalid, codeAppListSignature, codeAppListOld, codeAppListConflict, codeHostUnknown}

func (b *broker) appListOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + classAppsList
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	class, ok := lookupClass(classAppsList)
	if !ok {
		return refuse(codeInternal)
	}
	if ok, wait := b.takeNamedSlot(req.Op, appsPerMinute); !ok {
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", codeRateLimited))
		return answer{Code: codeRateLimited, RetryAfterS: wait}
	}
	if !b.takeClass(class.name) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(class.name)
	if b.ensureWorkerDirs() != nil {
		return refuse(codeInternal)
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeBusy)
	}
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID}); {
	case errors.Is(err, errExists):
		return refuse(codeBadRequest)
	case err != nil:
		return refuse(codeInternal)
	}
	defer b.dropRun(req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		return refuse(codeInternal)
	}
	res, refusal := b.awaitWorker(req, class, unit)
	if refusal == "" && res.Refusal != refusalNone {
		refusal = code(res.Refusal)
	}
	if refusal != "" {
		return refuse(refusal)
	}
	b.recordWorker(req, target, codeSuccess)
	return answer{Code: codeSuccess}
}
