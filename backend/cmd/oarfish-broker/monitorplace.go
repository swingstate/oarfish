package main

// The place of the history of the plugin monitor (ADR 0031 M13). The service
// can write its own folder only. For another drive the broker keeps the place
// a person chose, and the worker of the class monitor copies the one file of
// the service there. A request names a drive and a folder, never a path, and
// brings no data.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

const (
	classMonitor = "monitor"

	opMonitorPlaceSet     = "monitor.place_set"
	opMonitorHistoryStore = "monitor.history_store"

	monitorPlaceFile = "monitor-place.json"
	maxMonitorPlace  = 1 << 10
	monitorRate      = 6
)

var (
	monitorDriveForm  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	monitorFolderForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

func isMonitorOp(op string) bool { return op == opMonitorPlaceSet || op == opMonitorHistoryStore }

type monitorPlace struct {
	Drive  string `json:"drive"`
	Folder string `json:"folder"`
}

// monitorWork is what the worker gets: the place, and for a change the place
// before it, whose file is removed.
type monitorWork struct {
	Drive     string `json:"drive"`
	Folder    string `json:"folder"`
	OldDrive  string `json:"old_drive,omitempty"`
	OldFolder string `json:"old_folder,omitempty"`
}

func validMonitorPlace(p monitorPlace) bool {
	return monitorDriveForm.MatchString(p.Drive) && monitorFolderForm.MatchString(p.Folder)
}

// readMonitorPlace is the kept place; none is the system drive.
func (b *broker) readMonitorPlace() (monitorPlace, error) {
	var p monitorPlace
	data, err := readSmallFile(filepath.Join(b.o.stateDir, monitorPlaceFile), maxMonitorPlace)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return p, nil
	case err != nil:
		return p, err
	}
	// Both empty is the system drive, chosen again.
	if json.Unmarshal(data, &p) != nil || p != (monitorPlace{}) && !validMonitorPlace(p) {
		return monitorPlace{}, errResult
	}
	return p, nil
}

func (b *broker) writeMonitorPlace(p monitorPlace) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writeAtomic(b.o.stateDir, monitorPlaceFile, data, true)
}

func (b *broker) monitorPlaceOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + classMonitor
	req.Plugin = pluginMonitor // for the record too
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	// Off at the root side too: before anything is started.
	if code := b.checkMonitor(req); code != "" {
		return refuse(code)
	}
	set := req.Op == opMonitorPlaceSet
	if set {
		if code := b.requireGrant(req); code != "" {
			return refuse(code)
		}
		// The system drive has no folder to choose; any other drive has one.
		if (req.Drive == "") != (req.Folder == "") || req.Drive != "" && !validMonitorPlace(monitorPlace{req.Drive, req.Folder}) {
			return refuse(codeBadRequest)
		}
	}
	class, ok := lookupClass(classMonitor)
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
	kept, err := b.readMonitorPlace()
	if err != nil && !set {
		return refuse(codeInternal)
	}
	work := monitorWork{Drive: kept.Drive, Folder: kept.Folder}
	if set {
		work = monitorWork{Drive: req.Drive, Folder: req.Folder}
		if kept.Drive != "" && kept != (monitorPlace{req.Drive, req.Folder}) {
			work.OldDrive, work.OldFolder = kept.Drive, kept.Folder
		}
	}
	// On the system drive the service writes the file itself.
	if work.Drive != "" || work.OldDrive != "" {
		unit := workerUnit(class.name)
		if running, ok := b.unitRunning(unit); !ok {
			return refuse(codeInternal)
		} else if running {
			return refuse(codeBusy)
		}
		if ok, wait := b.takeNamedSlot(req.Op, monitorRate); !ok {
			b.recordWorker(req, target, codeRateLimited)
			return answer{Code: codeRateLimited, RetryAfterS: wait}
		}
		b.pruneFiles()
		if code := b.runMonitor(req, class, unit, work); code != "" {
			return refuse(code)
		}
	}
	if set && b.writeMonitorPlace(monitorPlace{req.Drive, req.Folder}) != nil {
		return refuse(codeInternal)
	}
	b.recordWorker(req, target, codeSuccess)
	return answer{Code: codeSuccess}
}

// runMonitor starts the worker and waits for it.
func (b *broker) runMonitor(req request, class workerClass, unit string, work monitorWork) code {
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Monitor: &work}); {
	case errors.Is(err, errExists):
		return codeBadRequest
	case err != nil:
		return codeInternal
	}
	defer b.dropRun(req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		return codeInternal
	}
	res, refusal := b.awaitWorker(req, class, unit)
	if refusal == "" && res.Refusal != refusalNone {
		refusal = code(res.Refusal) // decodeResult took one of the two words
	}
	return refusal
}
