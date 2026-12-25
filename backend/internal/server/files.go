package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/files"
)

// FilesSource is what the routes of /api/v1/files need. *files.Service
// implements it.
type FilesSource interface {
	Available(ctx context.Context, cid string) bool
	ListRoots(ctx context.Context, cid string) ([]string, *files.Refusal)
	List(ctx context.Context, q files.Request, cid string) (files.Listing, *files.Refusal)
	View(ctx context.Context, q files.Request, cid string) (*files.Stream, *files.Refusal)
	Prepare(ctx context.Context, owner any, q files.Request, cid string) (string, *files.Refusal)
	Claim(owner any, ticket string) (*files.Stream, bool)
	PrepareUpload(ctx context.Context, owner any, q files.ChangeRequest, grant, cid string) (string, *files.Refusal)
	ClaimUpload(owner any, ticket string) (*files.Upload, bool)
	// The writing side (F3).
	BeginChange(ctx context.Context, owner any, op brokerclient.FilesOp, q files.ChangeRequest, grant, cid string) (*files.Change, *files.Refusal)
	CurrentChange(owner any, id string) (*files.Change, bool)
	CancelChange(owner any, id string) bool
	// StopAll ends what runs, when the plugin is switched off.
	StopAll(ctx context.Context)
}

// WithFiles enables the routes of /api/v1/files (ADR 0017, F2).
func WithFiles(f FilesSource) Option { return func(c *config) { c.files = f } }

// WithFilesActive says whether the plugin Files is switched on (ADR 0017 A4).
// Without it the plugin counts as off.
func WithFilesActive(active func(ctx context.Context) bool) Option {
	return func(c *config) { c.filesActive = active }
}

// pluginFiles is the plugin that switches Files and the network shares on.
const pluginFiles = "files"

var errFilesOff = apiError{Code: "plugin_inactive", Message: "Files is switched off.", Recovery: "Switch on the plugin Files."}

func (a *authAPI) filesOn(ctx context.Context) bool {
	return a.cfg.filesActive != nil && a.cfg.filesActive(ctx)
}

// whileFilesOn is the lock of the service in front of every route of Files and
// of the network shares. The broker has the authoritative one: this one answers
// before a body is read or a program starts.
func (a *authAPI) whileFilesOn(h func(http.ResponseWriter, *http.Request, *auth.Session)) func(http.ResponseWriter, *http.Request, *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, s *auth.Session) {
		if !a.filesOn(r.Context()) {
			writeError(w, r, http.StatusConflict, errFilesOff)
			return
		}
		h(w, r, s)
	}
}

const (
	// FilesSchemaVersion is the schema of the JSON answers of files.
	FilesSchemaVersion = 1

	// filesDownloadPath is followed by a ticket.
	filesDownloadPath = "/api/v1/files/download/"

	maxFilesBody = 4 << 10 // a path of 1,024 bytes, each written as two
	// filesDeadline is below the write timeout of the server (30 s).
	filesDeadline = 25 * time.Second
	// filesWriteTimeout ends a transfer whose browser stopped reading (F-6).
	filesWriteTimeout = 10 * time.Second
)

type filesAPI struct {
	authAPI
	f FilesSource
}

// record writes the audit entry of an access: the root, never the path (F-9).
func (a *filesAPI) record(s *auth.Session, action audit.Action, root, code, cid string) {
	if a.cfg.audit != nil {
		a.cfg.audit.Record(audit.Event{User: s.Username, Action: action, Target: audit.FilesTarget(root), Result: audit.FilesResult(code), CorrelationID: cid})
	}
}

// available answers GET /api/v1/files: whether the page can work, which is
// whether the plugin is on and the running broker knows the operations.
func (a *filesAPI) available(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	ctx, cancel := context.WithTimeout(r.Context(), filesDeadline)
	defer cancel()
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": FilesSchemaVersion, "available": a.f != nil && a.filesOn(ctx) && a.f.Available(ctx, correlationID(r))})
}

func (a *filesAPI) missing(w http.ResponseWriter, r *http.Request) bool {
	if a.f != nil {
		return false
	}
	a.refused(w, r, &files.Refusal{Code: brokerclient.CodeUnavailable})
	return true
}

// roots answers GET /api/v1/files/roots. Only a refusal is audited.
func (a *filesAPI) roots(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.missing(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), filesDeadline)
	defer cancel()
	ids, ref := a.f.ListRoots(ctx, correlationID(r))
	if ref != nil {
		a.record(s, audit.FilesListed, "", string(ref.Code), correlationID(r))
		a.refused(w, r, ref)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": FilesSchemaVersion, "roots": ids})
}

// list answers POST /api/v1/files/list {root, path, after, hidden}. It is a
// POST so that a path is never in an address.
func (a *filesAPI) list(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Root   string `json:"root"`
		Path   string `json:"path"`
		After  string `json:"after"`
		Hidden bool   `json:"hidden"`
	}
	if a.missing(w, r) || !decodePluginBody(w, r, &body, maxFilesBody) || a.shareDown(w, r, body.Root, body.Path) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), filesDeadline)
	defer cancel()
	l, ref := a.f.List(ctx, files.Request{Root: body.Root, Path: body.Path, After: body.After, Hidden: body.Hidden}, correlationID(r))
	if ref != nil {
		a.record(s, audit.FilesListed, body.Root, string(ref.Code), correlationID(r))
		a.refused(w, r, ref)
		return
	}
	a.record(s, audit.FilesListed, body.Root, string(audit.Success), correlationID(r))
	writeJSON(w, http.StatusOK, struct {
		SchemaVersion int `json:"schema_version"`
		files.Listing
	}{FilesSchemaVersion, l})
}

// place is the body of view and download.
type place struct {
	Root string `json:"root"`
	Path string `json:"path"`
}

// view answers POST /api/v1/files/view: the text as it is in the file.
func (a *filesAPI) view(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body place
	if a.missing(w, r) || !decodePluginBody(w, r, &body, maxFilesBody) || a.shareDown(w, r, body.Root, body.Path) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), filesDeadline)
	defer cancel()
	st, ref := a.f.View(ctx, files.Request{Root: body.Root, Path: body.Path}, correlationID(r))
	if ref != nil {
		a.record(s, audit.FilesViewed, body.Root, string(ref.Code), correlationID(r))
		a.refused(w, r, ref)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	a.send(w, r, s, st, func(result audit.Result) {
		a.record(s, audit.FilesViewed, body.Root, string(result), correlationID(r))
	})
}

// prepare answers POST /api/v1/files/download: the file is opened, and a ticket
// lets the browser fetch it itself, so that the page never holds it.
func (a *filesAPI) prepare(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body place
	if a.missing(w, r) || !decodePluginBody(w, r, &body, maxFilesBody) || a.shareDown(w, r, body.Root, body.Path) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), filesDeadline)
	defer cancel()
	ticket, ref := a.f.Prepare(ctx, s, files.Request{Root: body.Root, Path: body.Path}, correlationID(r))
	if ref != nil {
		a.record(s, audit.FilesDownloaded, body.Root, string(ref.Code), correlationID(r))
		a.refused(w, r, ref)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": FilesSchemaVersion, "ticket": ticket})
}

// download answers GET /api/v1/files/download/<ticket>.
func (a *filesAPI) download(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.missing(w, r) {
		return
	}
	st, ok := a.f.Claim(s, strings.TrimPrefix(r.URL.Path, filesDownloadPath))
	if !ok {
		writeError(w, r, http.StatusNotFound, apiError{Code: "ticket_invalid", Message: "This download has expired.", Recovery: "Start the download again on the page."})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", attachment(st.Name))
	a.send(w, r, s, st, func(result audit.Result) {
		a.record(s, audit.FilesDownloaded, st.Root, string(result), st.CID)
	})
}

// send copies the stream to the browser, one piece at a time. An answer that
// cannot be completed is aborted, so that the browser does not take a short
// file for a complete one.
func (a *filesAPI) send(w http.ResponseWriter, r *http.Request, s *auth.Session, st *files.Stream, record func(audit.Result)) {
	defer st.Close()
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-finished:
		case <-r.Context().Done():
		case <-s.Done():
		case <-a.cfg.streamsDone:
		}
		st.Close()
	}()
	rc := http.NewResponseController(w)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	for {
		piece, err := st.Next()
		if err != nil {
			result := audit.FilesReadFailed
			if r.Context().Err() != nil {
				result = audit.FilesClientGone
			}
			record(result)
			panic(http.ErrAbortHandler)
		}
		_ = rc.SetWriteDeadline(time.Now().Add(filesWriteTimeout))
		if piece == nil {
			// The last bytes may still be in a buffer here.
			if rc.Flush() != nil {
				record(audit.FilesClientGone)
				panic(http.ErrAbortHandler)
			}
			record(audit.Success)
			return
		}
		if _, err := w.Write(piece); err != nil {
			record(audit.FilesClientGone)
			panic(http.ErrAbortHandler)
		}
	}
}

// attachment is the header that makes the browser save the file under its name:
// an ASCII form for old readers and the exact one (RFC 6266). Every byte that
// could end the value is replaced or encoded.
func attachment(name string) string {
	ascii := strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e || strings.ContainsRune(`"\/%;`, r) {
			return '_'
		}
		return r
	}, name)
	return `attachment; filename="` + ascii + `"; filename*=UTF-8''` + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
}

var filesRefusals = map[brokerclient.Code]struct {
	status            int
	message, recovery string
}{
	brokerclient.CodeBusy:                   {http.StatusConflict, "Another transfer is running.", "Try again in a moment."},
	brokerclient.CodeFilesRootUnknown:       {http.StatusNotFound, "This folder is not offered.", "Reload the page."},
	brokerclient.CodeFilesRootMissing:       {http.StatusNotFound, "This folder does not exist on the hardware.", "Reload the page."},
	brokerclient.CodeFilesPathInvalid:       {http.StatusBadRequest, "This path cannot be used.", "Open the folder again on the page."},
	brokerclient.CodeFilesBlocked:           {http.StatusForbidden, "This entry is blocked.", "Oarfish does not show key stores and system folders."},
	brokerclient.CodeFilesNotFound:          {http.StatusNotFound, "This entry no longer exists.", "Reload the folder."},
	brokerclient.CodeFilesNotADirectory:     {http.StatusConflict, "This entry is not a folder.", "Reload the folder."},
	brokerclient.CodeFilesNotAFile:          {http.StatusConflict, "This entry is not a file.", "Reload the folder."},
	brokerclient.CodeFilesNotText:           {http.StatusConflict, "This file is not text.", "Download it."},
	brokerclient.CodeFilesTooLarge:          {http.StatusConflict, "This file is too large.", "A view shows up to 1 MiB, a download holds up to 1 GiB."},
	brokerclient.CodeFilesDirectoryTooLarge: {http.StatusConflict, "This folder has too many entries.", "Oarfish shows folders of up to 50,000 entries."},
	brokerclient.CodeFilesReadFailed:        {http.StatusConflict, "This entry could not be read.", "Try again."},
}

// refused writes the typed error. A code that is not for the page is internal.
func (a *filesAPI) refused(w http.ResponseWriter, r *http.Request, ref *files.Refusal) {
	if ref.Code == brokerclient.CodeRateLimited {
		s := retryAfter(w, time.Duration(ref.RetryAfterS)*time.Second)
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again.", RetryAfterSeconds: s})
		return
	}
	if brokerclient.SwitchedOff(ref.Code) {
		writeError(w, r, http.StatusConflict, errFilesOff)
		return
	}
	if e, ok := filesRefusals[ref.Code]; ok {
		writeError(w, r, e.status, apiError{Code: string(ref.Code), Message: e.message, Recovery: e.recovery})
		return
	}
	code := "internal"
	if ref.Code == brokerclient.CodeUnavailable {
		code = "unavailable"
	}
	writeError(w, r, http.StatusServiceUnavailable, apiError{Code: code, Message: "The files cannot be read right now.", Recovery: "Try again. If it stays, check the installation of Oarfish on the hardware."})
}
