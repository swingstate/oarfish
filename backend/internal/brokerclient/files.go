package brokerclient

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"time"
)

// Files (ADR 0017 F-5; F2). The broker checks the root, the path, the rate and
// that one worker of a class runs; the answer accepted says that the worker was
// started. What it reads comes on the stream of internal/files, never here.

// FilesOp is one of the four operations.
type FilesOp string

const (
	FilesRoots FilesOp = "files.roots"
	FilesList  FilesOp = "files.list"
	FilesView  FilesOp = "files.view"
	FilesRead  FilesOp = "files.read"
)

// FilesDeadline bounds one request: the broker starts a worker, and for the
// roots waits up to 10 s for its result.
const FilesDeadline = 25 * time.Second

// The codes of Files.
const (
	CodeFilesRootUnknown       Code = "files_root_unknown"
	CodeFilesRootMissing       Code = "files_root_missing"
	CodeFilesPathInvalid       Code = "files_path_invalid"
	CodeFilesBlocked           Code = "files_blocked"
	CodeFilesNotFound          Code = "files_not_found"
	CodeFilesNotADirectory     Code = "files_not_a_directory"
	CodeFilesNotAFile          Code = "files_not_a_file"
	CodeFilesNotText           Code = "files_not_text"
	CodeFilesTooLarge          Code = "files_too_large"
	CodeFilesDirectoryTooLarge Code = "files_directory_too_large"
	CodeFilesReadFailed        Code = "files_read_failed"
	CodeFilesClientGone        Code = "files_client_gone"
)

// filesCodes is the closed set of the broker's answers to the four operations.
// The other codes of Files come on the stream.
var filesCodes = setOf([]Code{CodeSuccess, CodeAccepted, CodeBadRequest, CodeBusy, CodeRateLimited, CodeInternal,
	CodeOperationUnknown, CodeTimeout, CodeJobFailed, CodeEndedWithoutResult, CodeResultInvalid,
	CodeFilesRootUnknown, CodeFilesPathInvalid,
	CodePluginInactive, CodePluginsDisabled, CodePluginUnknown, CodeCapabilityNotGranted, CodePlatformNotAllowed})

// SwitchedOff reports whether the broker refused because the plugin of the
// request is not on, or may not do this (ADR 0017 A4). Files is a plugin: a
// request of Files or of the network shares that names no plugin is made for it.
func SwitchedOff(c Code) bool {
	switch c {
	case CodePluginInactive, CodePluginsDisabled, CodePluginUnknown, CodeCapabilityNotGranted, CodePlatformNotAllowed:
		return true
	}
	return false
}

// FilesRequest names what is read. After and Hidden are for a listing.
type FilesRequest struct {
	Root   string
	Path   string
	After  string
	Hidden bool
}

// FilesUsed is an entry of a listed folder that containers use, so that it
// cannot be deleted, renamed or moved; an empty name stands for every entry. By
// names the apps, none when that is not known.
type FilesUsed struct {
	Name string   `json:"name"`
	By   []string `json:"by"`
}

// FilesAnswer is the broker's answer. Roots is set by a successful files.roots,
// Used by an accepted files.list, RetryAfterS by rate_limited.
type FilesAnswer struct {
	Code        Code
	Roots       []string
	Used        []FilesUsed
	RetryAfterS int
}

// FilesAPI is what internal/files needs of the broker.
type FilesAPI interface {
	Available() bool
	Status(ctx context.Context, cid string) (Status, Code)
	Files(ctx context.Context, op FilesOp, q FilesRequest, cid string) FilesAnswer
}

var _ FilesAPI = (*Client)(nil)

// Files sends one operation. A request that does not have the shape of its
// operation is not sent.
func (c *Client) Files(ctx context.Context, op FilesOp, q FilesRequest, cid string) FilesAnswer {
	b, ok := filesRequest(op, q, cid)
	if !ok {
		return FilesAnswer{Code: CodeInternal}
	}
	raw, code := c.exchange(ctx, FilesDeadline, b)
	if code != "" {
		return FilesAnswer{Code: code}
	}
	a, ok := decodeFilesAnswer(raw, op)
	if !ok {
		return FilesAnswer{Code: CodeInternal}
	}
	return a
}

func filesRequest(op FilesOp, q FilesRequest, cid string) ([]byte, bool) {
	if !validCorrelationID(cid) {
		return nil, false
	}
	h := head{protocolVersion, string(op), cid}
	type place struct {
		head
		Root string `json:"root"`
		Path string `json:"path"`
	}
	switch op {
	case FilesRoots:
		return line(h)
	case FilesList:
		return line(struct {
			place
			After  string `json:"after"`
			Hidden bool   `json:"hidden"`
		}{place{h, q.Root, q.Path}, q.After, q.Hidden})
	case FilesView, FilesRead:
		return line(place{h, q.Root, q.Path})
	}
	return nil, false
}

// decodeFilesAnswer is strict: roots with a successful files.roots and only
// then, used with an accepted files.list only, accepted for the other three and
// never success.
func decodeFilesAnswer(raw []byte, op FilesOp) (FilesAnswer, bool) {
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", "roots", "used"})
	if !ok || string(m["v"]) != "1" {
		return FilesAnswer{}, false
	}
	var a FilesAnswer
	if a.Code, ok = codeIn(m, filesCodes); !ok {
		return FilesAnswer{}, false
	}
	if a.Code == CodeSuccess && op != FilesRoots || a.Code == CodeAccepted && op == FilesRoots {
		return FilesAnswer{}, false
	}
	rawRoots, has := m["roots"]
	if has != (a.Code == CodeSuccess) {
		return FilesAnswer{}, false
	}
	if has && (json.Unmarshal(rawRoots, &a.Roots) != nil || a.Roots == nil || len(a.Roots) > 16) {
		return FilesAnswer{}, false
	}
	if rawUsed, has := m["used"]; has {
		dec := json.NewDecoder(bytes.NewReader(rawUsed))
		dec.DisallowUnknownFields()
		if op != FilesList || a.Code != CodeAccepted || dec.Decode(&a.Used) != nil ||
			slices.ContainsFunc(a.Used, func(u FilesUsed) bool { return u.By == nil }) {
			return FilesAnswer{}, false
		}
	}
	rawRetry, has := m["retry_after_s"]
	if has != (a.Code == CodeRateLimited) {
		return FilesAnswer{}, false
	}
	if has {
		n, ok := wholeNumber(rawRetry)
		if !ok || n < 1 {
			return FilesAnswer{}, false
		}
		a.RetryAfterS = n
	}
	return a, true
}
