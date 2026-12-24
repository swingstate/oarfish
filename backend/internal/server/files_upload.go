package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/files"
)

// An upload (ADR 0017 A3.6): a request that names the file and gets a ticket,
// then the content to that ticket. Name and path are in the body of the first
// only, and the record has the root, never a name.

const (
	// filesUploadPath is followed by a ticket.
	filesUploadPath = "/api/v1/files/upload/"
	// uploadReadTimeout ends an upload whose browser stopped sending.
	uploadReadTimeout = time.Minute
)

// prepareUpload answers POST /api/v1/files/upload.
func (a *filesAPI) prepareUpload(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Root    string `json:"root"`
		Path    string `json:"path"`
		Name    string `json:"name"`
		Size    int64  `json:"size"`
		Replace bool   `json:"replace"`
		// Given when an opened text is saved: the file as it was.
		BaseSize  int64 `json:"base_size"`
		BaseMTime int64 `json:"base_mtime"`
	}
	if a.missing(w, r) || !decodePluginBody(w, r, &body, maxChangeBody) || a.shareDown(w, r, body.Root, body.Path) {
		return
	}
	cid := correlationID(r)
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	grant, open := a.cfg.admin.Grant(s)
	if !open {
		a.record(s, audit.FilesUploaded, body.Root, string(audit.AdminRequired), cid)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return
	}
	if body.Size > brokerclient.MaxUploadBytes {
		a.refused(w, r, &files.Refusal{Code: brokerclient.CodeFilesTooMany})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), filesDeadline)
	defer cancel()
	q := files.ChangeRequest{Root: body.Root, Path: body.Path, Name: body.Name, Size: body.Size, Replace: body.Replace}
	action := audit.FilesUploaded
	if body.BaseMTime != 0 {
		if body.Size > brokerclient.MaxEditBytes || body.BaseSize > brokerclient.MaxEditBytes {
			a.refused(w, r, &files.Refusal{Code: brokerclient.CodeFilesTooMany})
			return
		}
		action = audit.FilesSaved
		q.Replace, q.BaseSize, q.BaseMTime, q.TrashPercent = false, body.BaseSize, body.BaseMTime, a.trashPercent()
	}
	ticket, ref := a.f.PrepareUpload(ctx, s, q, grant, cid)
	if ref != nil {
		a.record(s, action, body.Root, string(ref.Code), cid)
		a.refused(w, r, ref)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": FilesSchemaVersion, "ticket": ticket, "id": cid})
}

// upload answers PUT /api/v1/files/upload/<ticket> with the end of the upload.
func (a *filesAPI) upload(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.missing(w, r) {
		return
	}
	u, ok := a.f.ClaimUpload(s, strings.TrimPrefix(r.URL.Path, filesUploadPath))
	if !ok {
		writeError(w, r, http.StatusNotFound, apiError{Code: "ticket_invalid", Message: "This upload has expired.", Recovery: "Start the upload again on the page."})
		return
	}
	// A wrong length ends the change as cancelled: the worker counts.
	finished := make(chan struct{})
	go func() {
		select {
		case <-finished:
		case <-s.Done():
			a.f.CancelChange(s, u.Change.State().ID)
		}
	}()
	rc := http.NewResponseController(w)
	body := http.MaxBytesReader(w, r.Body, u.Size+1)
	_ = u.Send(body, func() {
		_ = rc.SetReadDeadline(time.Now().Add(uploadReadTimeout))
		_ = rc.SetWriteDeadline(time.Now().Add(uploadReadTimeout + filesDeadline))
	})
	close(finished)
	_ = rc.SetWriteDeadline(time.Now().Add(filesDeadline))
	st := u.Change.State()
	action := audit.FilesUploaded
	if st.Op == string(brokerclient.FilesSave) {
		action = audit.FilesSaved
	}
	a.watch(s.Username, action, u.Change)
	if st.Code != string(brokerclient.CodeSuccess) {
		a.refused(w, r, &files.Refusal{Code: brokerclient.Code(st.Code)})
		return
	}
	writeJSON(w, http.StatusOK, changeAnswer{SchemaVersion: FilesSchemaVersion, ID: st.ID, ChangeState: st})
}
