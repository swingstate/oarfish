package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Files at the root side (ADR 0017, F2): four operations that read and never
// write, carried by the worker classes files and files-transfer. The session is
// enough for them (D-C136); what bounds them is the table of roots, the form of
// a path, the worker's own rules, the rates and one worker per class.
//
//	files.roots  which roots exist; the answer carries them
//	files.list   one page of a directory
//	files.view   a text file
//	files.read   a download (class files-transfer)
//
// The content of the last three goes from the worker to the service on a
// socket (F-6). The broker answers accepted once the worker is started and
// does not wait; it never sees a name it did not get, and no content at all.
//
// The record (S10) names the root and never a path: roots, listings and views
// are counted in the summaries, a download has a start line and an end line.
const (
	classFiles    = "files"
	classTransfer = "files-transfer"

	opFilesRoots = "files.roots"
	opFilesList  = "files.list"
	opFilesView  = "files.view"
	opFilesRead  = "files.read"

	// filesSocket is where the service listens. systemd connects it for the
	// worker (OpenFile=) under the name filesSocketName.
	filesSocket     = "/run/oarfish/files/stream.sock"
	filesSocketName = "stream"

	// pluginFiles is the plugin that switches Files on (ADR 0017 A4), and the
	// three capabilities of its operations.
	pluginFiles    = "files"
	capFilesRead   = "files.read"
	capFilesWrite  = "files.write"
	capFilesShares = "files.shares"
	// filesEmptyRoot is the empty folder that is / for the worker: nothing of
	// the system is visible but what the unit binds into it.
	filesEmptyRoot = stateDir + "/empty"

	// transferFile, in the state folder, names the download whose end is not
	// in the record yet. The broker does not live as long as a download, so
	// the next request for files writes the end.
	transferFile    = "transfer.json"
	maxTransferFile = 256

	// The limits of F-3. The worker applies them again.
	maxPathBytes = 1024
	maxElements  = 32
	maxNameBytes = 255
)

// filesRate is how many of an operation are accepted per rateWindow (F-5).
var filesRate = map[string]int{opFilesRoots: 12, opFilesList: 60, opFilesView: 30, opFilesRead: 6}

func isFilesOp(op string) bool { _, ok := filesRate[op]; return ok }

// filesRoot is one fixed root (F-1). Plugin is the plugin it belongs to, empty
// for the core (F-11).
type filesRoot struct{ ID, Path, Plugin string }

var filesRoots = []filesRoot{
	{ID: "home", Path: "/home"},
	{ID: "media", Path: "/media"},
	{ID: "mnt", Path: "/mnt"},
	{ID: "srv", Path: "/srv"},
}

// offeredRoots is the filter of F-11: a root of a plugin counts only while that
// plugin is installed and active. An entry that cannot be read is not active.
func offeredRoots(table []filesRoot, active func(plugin string) bool) []string {
	out := []string{}
	for _, r := range table {
		if r.Plugin == "" || active(r.Plugin) {
			out = append(out, r.ID)
		}
	}
	return out
}

func (b *broker) pluginActive(id string) bool {
	e, found, err := b.readRegistry(id)
	return err == nil && found && e.Active && !b.pluginsDisabled()
}

// The refusals of the worker. files.roots has none of its own.
var filesRefusals = map[string][]code{
	opFilesRoots: {},
	opFilesList: {codeFilesRootUnknown, codeFilesRootMissing, codeFilesPathInvalid, codeFilesBlocked, codeFilesNotFound,
		codeFilesNotADirectory, codeFilesDirectoryTooLarge, codeFilesReadFailed, codeFilesClientGone},
	opFilesView: {codeFilesRootUnknown, codeFilesRootMissing, codeFilesPathInvalid, codeFilesBlocked, codeFilesNotFound,
		codeFilesNotADirectory, codeFilesNotAFile, codeFilesNotText, codeFilesTooLarge, codeFilesReadFailed, codeFilesClientGone},
	opFilesRead: {codeFilesRootUnknown, codeFilesRootMissing, codeFilesPathInvalid, codeFilesBlocked, codeFilesNotFound,
		codeFilesNotADirectory, codeFilesNotAFile, codeFilesTooLarge, codeFilesReadFailed, codeFilesClientGone},
}

// validElement is one name of a path (F-3).
func validElement(s string) bool {
	if s == "" || len(s) > maxNameBytes || s == "." || s == ".." || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		switch {
		case r == '/', r < 0x20, r >= 0x7f && r <= 0x9f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return false
		}
	}
	return true
}

// validRelPath is a path below a root; empty is the root itself.
func validRelPath(p string) bool {
	if p == "" {
		return true
	}
	if len(p) > maxPathBytes {
		return false
	}
	el := strings.Split(p, "/")
	return len(el) <= maxElements && !slices.ContainsFunc(el, func(s string) bool { return !validElement(s) })
}

// decodeRoots is the member roots of a result: ids of the table, each once and
// in the table's order.
func decodeRoots(raw []byte) ([]string, error) {
	var ids []string
	if json.Unmarshal(raw, &ids) != nil || ids == nil {
		return nil, errResult
	}
	at := 0
	for _, id := range ids {
		i := slices.IndexFunc(filesRoots[at:], func(r filesRoot) bool { return r.ID == id })
		if i < 0 {
			return nil, errResult
		}
		at += i + 1
	}
	return ids, nil
}

// filesOp runs one operation: policy, the root and the form of the path, one
// worker per class, the rate, then the worker.
func (b *broker) filesOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	op, _ := lookupOp(req.Op)
	class, ok := lookupClass(op.Class)
	if !ok {
		return answer{Code: codeInternal}
	}
	offered := offeredRoots(filesRoots, b.pluginActive)
	target, known := "files", req.Op == opFilesRoots
	if slices.Contains(offered, req.Root) {
		target, known = "files/"+req.Root, true
	}
	counted := func(a answer) answer {
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", a.Code))
		return a
	}
	refuse := func(code code) answer { return counted(answer{Code: code}) }
	if code := b.checkFiles(req); code != "" {
		return refuse(code)
	}
	switch {
	case !known:
		return refuse(codeFilesRootUnknown)
	case !validRelPath(req.Path), req.After != "" && !validElement(req.After):
		return refuse(codeFilesPathInvalid)
	}
	if !b.takeClass(class.name) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(class.name)
	if b.ensureWorkerDirs() != nil || ensurePrivateDir(filepath.Join(b.o.stateDir, filepath.Base(filesEmptyRoot))) != nil {
		return refuse(codeInternal)
	}
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeBusy)
	}
	// Only when the worker is free, so that a refusal as busy uses no slot.
	if ok, wait := b.takeNamedSlot(req.Op, filesRate[req.Op]); !ok {
		return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	b.closeTransfer(req)
	b.pruneFiles()
	// The files of the request before are of no use any more. Without this, an
	// hour of browsing would push the results of other operations out of the
	// newest retainCount, and paths would stay on the card.
	b.dropFiles(class.name)
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID,
		Root: req.Root, Path: req.Path, After: req.After, Hidden: req.Hidden, Shares: b.mountedShares()}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		return refuse(codeBadRequest)
	case err != nil:
		return refuse(codeInternal)
	}
	b.keepFiles(class.name, req.CorrelationID)
	download := req.Op == opFilesRead
	if download {
		// Before the start, so that no download is without its lines.
		if b.writeTransfer(transfer{CID: req.CorrelationID, Root: req.Root}) != nil {
			b.dropFiles(class.name)
			return refuse(codeInternal)
		}
	}
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.dropFiles(class.name)
		if download {
			b.recordFailed(req, removeFile(b.o.stateDir, transferFile))
		}
		return refuse(codeInternal)
	}
	switch req.Op {
	case opFilesRoots:
		a := b.awaitResult(req, class, unit)
		b.dropFiles(class.name)
		if a.Roots != nil {
			roots := slices.DeleteFunc(*a.Roots, func(id string) bool { return !slices.Contains(offered, id) })
			a.Roots = &roots
		}
		return counted(a)
	case opFilesRead:
		b.recordFailed(req, b.rec.add(req.Op, target, "-", "started", req.CorrelationID, "-"))
		return answer{Code: codeAccepted}
	}
	a := answer{Code: codeAccepted}
	if req.Op == opFilesList && b.podmanManaged() {
		u, _ := b.readUsedFolders()
		a.Used = u.here(hostPath(req.Root, req.Path))
	}
	return counted(a)
}

// takeNamedSlot is the rate of one reading operation, of files or storage.
func (b *broker) takeNamedSlot(op string, most int) (ok bool, waitS int) {
	b.mu.Lock()
	w := b.files[op]
	if w == nil {
		w = &[]time.Time{}
		if b.files == nil {
			b.files = map[string]*[]time.Time{}
		}
		b.files[op] = w
	}
	b.mu.Unlock()
	return b.takeSlot(w, most)
}

// keepFiles notes the request whose files the next request of the class removes;
// dropFiles removes them. A broker that exits forgets it, and pruneFiles
// removes that one.
func (b *broker) keepFiles(class, cid string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.filesOf == nil {
		b.filesOf = map[string]string{}
	}
	b.filesOf[class] = cid
}

func (b *broker) dropFiles(class string) {
	b.mu.Lock()
	cid := b.filesOf[class]
	delete(b.filesOf, class)
	b.mu.Unlock()
	if cid != "" {
		b.removeRequest(cid)
		b.removeResult(cid)
	}
}

// transfer is transfer.json.
type transfer struct {
	CID  string `json:"cid"`
	Root string `json:"root"`
}

func (b *broker) writeTransfer(t transfer) error {
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return writeAtomic(b.o.stateDir, transferFile, append(data, '\n'), true)
}

// closeTransfer writes the end line of the last download when its worker has
// ended: the worker's code, or ended_without_result.
func (b *broker) closeTransfer(req request) {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	data, err := readSmallFile(filepath.Join(b.o.stateDir, transferFile), maxTransferFile)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var t transfer
	m, merr := strictMembers(data, []string{"cid", "root"})
	if err != nil || merr != nil || len(m) != 2 || json.Unmarshal(data, &t) != nil || !validCorrelationID(t.CID) ||
		!slices.ContainsFunc(filesRoots, func(r filesRoot) bool { return r.ID == t.Root }) {
		b.recordFailed(req, removeFile(b.o.stateDir, transferFile))
		return
	}
	if running, ok := b.unitRunning(workerUnit(classTransfer)); !ok || running {
		return
	}
	end := codeEndedWithoutResult
	if raw, found, err := b.readResult(t.CID); found {
		end = codeResultInvalid
		if err == nil {
			if res, err := decodeResult(raw, t.CID, opFilesRead, classTransfer); err == nil {
				end = codeSuccess
				if res.Refusal != refusalNone {
					end = code(res.Refusal)
				}
			}
		}
	}
	b.recordFailed(req, b.rec.add(opFilesRead, "files/"+t.Root, "-", end, t.CID, "-"))
	b.recordFailed(req, removeFile(b.o.stateDir, transferFile))
}
