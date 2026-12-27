package main

import (
	"errors"
	"path/filepath"
	"slices"
)

// The writing side of Files (ADR 0017 A3; F3): ten operations of the class
// files-write. The administration mode is their proof (a grant), except
// files.count, which changes nothing. The broker checks the form, the root, the
// grant and the rate, starts the worker and answers accepted without waiting:
// what the worker does goes to the service on the stream, with its progress,
// its counts and its end. There is no result file: the worker is no longer root
// when it ends. The record of the broker is the line that the operation was
// started, with the root and never a path or a name; how it ended is recorded
// by the service, which reads the end of the stream.
const (
	classFilesWrite = "files-write"

	opFilesMkdir  = "files.mkdir"
	opFilesRename = "files.rename"
	opFilesMove   = "files.move"
	opFilesCopy   = "files.copy"
	opFilesDelete = "files.delete"
	opFilesCount  = "files.count"
	// The trash of a place: all need the administration mode.
	opFilesTrashList  = "files.trash_list"
	opFilesRestore    = "files.restore"
	opFilesTrashEmpty = "files.trash_empty"
	opFilesUpload     = "files.upload"
	opFilesSave       = "files.save"
	opFilesSymlink    = "files.symlink"
	opFilesChmod      = "files.chmod"
	opFilesPack       = "files.pack"
	opFilesUnpack     = "files.unpack"
	// maxLinkTarget: the text of a link; maxEditBytes: a text the page saves.
	maxLinkTarget = 1024
	maxEditBytes  = 1 << 20

	// maxChangeNames: the names of one selection. The whole request still has
	// to fit its 4 KiB.
	maxChangeNames = 64
)

// filesWriteRate is how many of an operation are accepted per rateWindow.
var filesWriteRate = map[string]int{opFilesMkdir: 30, opFilesRename: 30, opFilesMove: 12, opFilesCopy: 12, opFilesDelete: 12, opFilesCount: 60,
	opFilesTrashList: 60, opFilesRestore: 12, opFilesTrashEmpty: 6, opFilesUpload: 120,
	opFilesSave: 60, opFilesSymlink: 30, opFilesChmod: 12, opFilesPack: 6, opFilesUnpack: 6}

func isFilesWriteOp(op string) bool { _, ok := filesWriteRate[op]; return ok }

// changeWork is the member change of the request to the worker.
type changeWork struct {
	Names        []string `json:"names,omitempty"`
	Name         string   `json:"name,omitempty"`
	NewName      string   `json:"new_name,omitempty"`
	DestRoot     string   `json:"dest_root,omitempty"`
	DestPath     string   `json:"dest_path,omitempty"`
	Replace      bool     `json:"replace,omitempty"`
	Expect       int      `json:"expect,omitempty"`
	TrashPercent int      `json:"trash_percent,omitempty"`
	Permanent    bool     `json:"permanent,omitempty"`
	Size         int      `json:"size,omitempty"`
	Target       string   `json:"target,omitempty"`
	Mode         int      `json:"mode,omitempty"`
	Recursive    bool     `json:"recursive,omitempty"`
	BaseSize     int      `json:"base_size,omitempty"`
	BaseMTime    int      `json:"base_mtime,omitempty"`
}

// withNames: the operations that carry a selection, and how many names they take.
func namesFit(op string, n int) bool {
	switch op {
	case opFilesMkdir, opFilesTrashList, opFilesTrashEmpty, opFilesUpload, opFilesSave, opFilesSymlink:
		return n == 0
	case opFilesRename, opFilesUnpack:
		return n == 1
	}
	return n >= 1 && n <= maxChangeNames
}

func (b *broker) filesWriteOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	op, _ := lookupOp(req.Op)
	class, ok := lookupClass(op.Class)
	if !ok {
		return answer{Code: codeInternal}
	}
	offered := offeredRoots(filesRoots, b.pluginActive)
	target, known := "files", false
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
	dest := req.Op == opFilesMove || req.Op == opFilesCopy
	switch {
	case !known:
		return refuse(codeFilesRootUnknown)
	case dest && !slices.Contains(offered, req.DestRoot):
		return refuse(codeFilesRootUnknown)
	case !validRelPath(req.Path), dest && !validRelPath(req.DestPath):
		return refuse(codeFilesPathInvalid)
	case !namesFit(req.Op, len(req.Names)), slices.ContainsFunc(req.Names, func(n string) bool { return !validElement(n) }):
		return refuse(codeFilesPathInvalid)
	case slices.Contains([]string{opFilesMkdir, opFilesUpload, opFilesSave, opFilesSymlink, opFilesPack}, req.Op) && !validElement(req.Name), req.Op == opFilesRename && !validElement(req.NewName):
		return refuse(codeFilesPathInvalid)
	case !dest && (req.DestRoot != "" || req.DestPath != ""), req.Op != opFilesDelete && req.Permanent, req.Op != opFilesDelete && req.Op != opFilesSave && req.TrashPercent != 0,
		req.Op == opFilesSymlink && (req.Target == "" || len(req.Target) > maxLinkTarget),
		req.Op == opFilesSave && (req.Size > maxEditBytes || req.BaseMTime == 0),
		req.Op == opFilesCount && req.Expect != 0:
		return refuse(codeBadRequest)
	}
	if op.Proof == proofAdmin {
		if code := b.requireGrant(req); code != "" {
			return counted(answer{Code: code})
		}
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
	if ok, wait := b.takeNamedSlot(req.Op, filesWriteRate[req.Op]); !ok {
		return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	if takesAway(req.Op) {
		used, dir := b.usedFoldersNow(req), hostPath(req.Root, req.Path)
		if slices.ContainsFunc(req.Names, func(n string) bool { held, _ := used.holds(dir + "/" + n); return held }) {
			return refuse(codeFilesInUse)
		}
	}
	b.pruneFiles()
	b.dropFiles(class.name)
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Root: req.Root, Path: req.Path, Shares: b.mountedShares(),
		Change: &changeWork{Names: req.Names, Name: req.Name, NewName: req.NewName, DestRoot: req.DestRoot, DestPath: req.DestPath,
			Replace: req.Replace, Expect: req.Expect, TrashPercent: req.TrashPercent, Permanent: req.Permanent, Size: req.Size,
			Target: req.Target, Mode: req.Mode, Recursive: req.Recursive, BaseSize: req.BaseSize, BaseMTime: req.BaseMTime}}
	switch err := b.writeRequest(wr); {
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
	if op.Proof == proofAdmin {
		b.recordFailed(req, b.rec.add(req.Op, target, "-", "started", req.CorrelationID, "-"))
	}
	return answer{Code: codeAccepted}
}
