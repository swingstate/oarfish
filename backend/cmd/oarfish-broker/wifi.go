package main

// The name of the wireless network (ORB-NET-002, ADR 0012 N10): the service
// has no netlink, so a worker of the class netread asks nl80211. The operation
// reads only and needs a session, no grant.

import "errors"

const (
	opNetworkWifi = "network.wifi"
	// wifiRate is how many reads are accepted per rateWindow.
	wifiRate = 20
	maxWifi  = 8
)

// wifiNetwork is one associated wireless interface and the name of its
// network.
type wifiNetwork struct {
	Interface string `json:"interface"`
	SSID      string `json:"ssid"`
}

func (w wifiNetwork) valid() bool {
	return w.Interface != "" && len(w.Interface) <= 15 && shownText(w.Interface, 15) && w.SSID != "" && len(w.SSID) <= 32 && shownText(w.SSID, 32)
}

// wifiOp starts the worker, waits for its answer and removes its files. The
// name is in no line of the record.
func (b *broker) wifiOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + classNetRead
	counted := func(a answer) answer {
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", a.Code))
		return a
	}
	refuse := func(code code) answer { return counted(answer{Code: code}) }
	if ok, wait := b.takeNamedSlot(req.Op, wifiRate); !ok {
		return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	class, ok := lookupClass(classNetRead)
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
	res, refusal := b.awaitWorker(request{Op: req.Op, CorrelationID: req.CorrelationID}, class, unit)
	if refusal != "" {
		return refuse(refusal)
	}
	return counted(answer{Code: codeSuccess, Wifi: res.Wifi})
}
