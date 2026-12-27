package brokerclient

import (
	"context"
	"slices"
)

// The writing side of Files (ADR 0017 A3; F3). Ten operations of the class
// files-write. The administration mode is their proof, a grant, except for the
// count. The broker answers accepted once the worker is started; progress and
// result come on the stream of internal/files.

// The operations.
const (
	FilesMkdir  FilesOp = "files.mkdir"
	FilesRename FilesOp = "files.rename"
	FilesMove   FilesOp = "files.move"
	FilesCopy   FilesOp = "files.copy"
	FilesDelete FilesOp = "files.delete"
	FilesCount  FilesOp = "files.count"

	FilesTrashList  FilesOp = "files.trash_list"
	FilesRestore    FilesOp = "files.restore"
	FilesTrashEmpty FilesOp = "files.trash_empty"
	FilesUpload     FilesOp = "files.upload"
	FilesSave       FilesOp = "files.save"
	FilesSymlink    FilesOp = "files.symlink"
	FilesChmod      FilesOp = "files.chmod"
	FilesPack       FilesOp = "files.pack"
	FilesUnpack     FilesOp = "files.unpack"
)

// The codes that come on the stream or in the result of a write.
const (
	CodeFilesWriteNotAllowed Code = "files_write_not_allowed"
	CodeFilesExists          Code = "files_exists"
	CodeFilesIsDirectory     Code = "files_is_directory"
	CodeFilesOwnerDiffers    Code = "files_owner_differs"
	CodeFilesIsMount         Code = "files_is_mount"
	CodeFilesInvalidTarget   Code = "files_invalid_target"
	CodeFilesTooMany         Code = "files_too_many"
	CodeFilesChanged         Code = "files_changed"
	CodeFilesNoSpace         Code = "files_no_space"
	CodeFilesNeedsPermanent  Code = "files_needs_permanent"
	CodeFilesWouldLose       Code = "files_would_lose"
	CodeFilesCancelled       Code = "files_cancelled"
	CodeFilesWriteFailed     Code = "files_write_failed"
	CodeFilesArchiveBomb     Code = "files_archive_bomb"
	CodeFilesArchiveInvalid  Code = "files_archive_invalid"
	// A container uses the folder; the broker answers it before a worker starts.
	CodeFilesInUse Code = "files_in_use"
)

// MaxChangeNames is the number of names of one selection; the whole request is
// at most 4 KiB.
const MaxChangeNames = 64

// FilesChange is what a write names. Which members count depends on the operation.
type FilesChange struct {
	Root, Path   string
	Names        []string
	Name         string // mkdir
	NewName      string // rename
	DestRoot     string // move, copy
	DestPath     string
	Replace      bool
	Expect       int // move, copy, delete: the entries the dialog showed
	TrashPercent int // delete
	Permanent    bool
	Size         int64  // upload, save
	Target       string // symlink
	Mode         int    // chmod
	Recursive    bool
	BaseSize     int64 // save: the file as it was opened
	BaseMTime    int64
}

// MaxUploadBytes is the largest upload (ADR 0017 A1).
const MaxUploadBytes = 1 << 30

// MaxEditBytes is the largest text the page saves.
const MaxEditBytes = 1 << 20

// writeCodes is the closed set of the broker's answers to a write.
var writeCodes = setOf([]Code{CodeAccepted, CodeBadRequest, CodeBusy, CodeRateLimited, CodeInternal, CodeAdminRequired,
	CodeOperationUnknown, CodeTimeout, CodeFilesRootUnknown, CodeFilesPathInvalid, CodeFilesInUse,
	CodePluginInactive, CodePluginsDisabled, CodePluginUnknown, CodeCapabilityNotGranted, CodePlatformNotAllowed})

// FilesWriteAPI is what internal/files needs of the broker for a write.
type FilesWriteAPI interface {
	FilesWrite(ctx context.Context, op FilesOp, q FilesChange, grant, cid string) FilesAnswer
}

var _ FilesWriteAPI = (*Client)(nil)

// FilesWrite sends one write. A request that does not have the shape of its
// operation is not sent: the answer is bad_request.
func (c *Client) FilesWrite(ctx context.Context, op FilesOp, q FilesChange, grant, cid string) FilesAnswer {
	b, ok := filesWriteRequest(op, q, grant, cid)
	if !ok {
		return FilesAnswer{Code: CodeBadRequest}
	}
	raw, code := c.exchange(ctx, FilesDeadline, b)
	if code != "" {
		return FilesAnswer{Code: code}
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return FilesAnswer{Code: CodeInternal}
	}
	var a FilesAnswer
	if a.Code, ok = codeIn(m, writeCodes); !ok || (m["retry_after_s"] != nil) != (a.Code == CodeRateLimited) {
		return FilesAnswer{Code: CodeInternal}
	}
	if a.Code == CodeRateLimited {
		if a.RetryAfterS, ok = wholeNumber(m["retry_after_s"]); !ok || a.RetryAfterS < 1 {
			return FilesAnswer{Code: CodeInternal}
		}
	}
	return a
}

func validFilesPath(p string) bool {
	if p == "" {
		return true
	}
	if len(p) > 1024 {
		return false
	}
	el := splitPath(p)
	return len(el) <= 32 && !slices.ContainsFunc(el, func(s string) bool { return !validFilesName(s) })
}

func splitPath(p string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(p); i++ {
		if i == len(p) || p[i] == '/' {
			out = append(out, p[start:i])
			start = i + 1
		}
	}
	return out
}

func validFilesName(s string) bool {
	if s == "" || len(s) > 255 || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		if r == '/' || r < 0x20 || r >= 0x7f && r <= 0x9f || r == 0xfffd {
			return false
		}
	}
	return true
}

func filesWriteRequest(op FilesOp, q FilesChange, grant, cid string) ([]byte, bool) {
	needsGrant := op != FilesCount
	if !validCorrelationID(cid) || needsGrant && !ValidGrant(grant) || !needsGrant && grant != "" || q.Root == "" || !validFilesPath(q.Path) {
		return nil, false
	}
	names := func(least, most int) bool {
		return len(q.Names) >= least && len(q.Names) <= most && !slices.ContainsFunc(q.Names, func(s string) bool { return !validFilesName(s) })
	}
	if q.Expect < 0 || q.Expect > 10_000 || q.TrashPercent < 0 || q.TrashPercent > 20 {
		return nil, false
	}
	m := map[string]any{"v": protocolVersion, "op": string(op), "correlation_id": cid, "root": q.Root, "path": q.Path}
	if needsGrant {
		m["grant"] = grant
	}
	ok := false
	switch op {
	case FilesMkdir:
		m["name"], ok = q.Name, validFilesName(q.Name)
	case FilesRename:
		m["names"], m["new_name"], m["replace"] = q.Names, q.NewName, q.Replace
		ok = names(1, 1) && validFilesName(q.NewName)
	case FilesMove, FilesCopy:
		m["names"], m["dest_root"], m["dest_path"], m["replace"], m["expect"] = q.Names, q.DestRoot, q.DestPath, q.Replace, q.Expect
		ok = names(1, MaxChangeNames) && q.DestRoot != "" && validFilesPath(q.DestPath)
	case FilesDelete:
		m["names"], m["expect"], m["trash_percent"], m["permanent"] = q.Names, q.Expect, q.TrashPercent, q.Permanent
		ok = names(1, MaxChangeNames)
	case FilesUpload:
		m["name"], m["size"], m["replace"] = q.Name, q.Size, q.Replace
		ok = validFilesName(q.Name) && q.Size >= 0 && q.Size <= MaxUploadBytes
	case FilesSave:
		m["name"], m["size"], m["base_size"], m["base_mtime"], m["trash_percent"] = q.Name, q.Size, q.BaseSize, q.BaseMTime, q.TrashPercent
		ok = validFilesName(q.Name) && q.Size >= 0 && q.Size <= MaxEditBytes && q.BaseSize >= 0 && q.BaseSize <= MaxEditBytes && q.BaseMTime > 0
	case FilesSymlink:
		m["name"], m["target"] = q.Name, q.Target
		ok = validFilesName(q.Name) && q.Target != "" && len(q.Target) <= 1024
	case FilesChmod:
		m["names"], m["mode"], m["recursive"], m["expect"] = q.Names, q.Mode, q.Recursive, q.Expect
		ok = names(1, MaxChangeNames) && q.Mode >= 0 && q.Mode <= 0o777
	case FilesPack:
		m["names"], m["name"], m["expect"] = q.Names, q.Name, q.Expect
		ok = names(1, MaxChangeNames) && validFilesName(q.Name)
	case FilesUnpack:
		m["names"], ok = q.Names, names(1, 1)
	case FilesTrashList, FilesTrashEmpty:
		ok = len(q.Names) == 0
	case FilesRestore:
		m["names"], ok = q.Names, names(1, MaxChangeNames)
	case FilesCount:
		m["names"], ok = q.Names, names(1, MaxChangeNames)
	}
	if !ok {
		return nil, false
	}
	return line(m)
}
