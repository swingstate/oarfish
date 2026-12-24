package server

import (
	"net/http"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/files"
)

// The setting of Files (ADR 0017 A3.5): how much a trash may take. Changing it
// needs the administration mode: it decides what a delete keeps.

type filesSettings struct {
	SchemaVersion int `json:"schema_version"`
	TrashPercent  int `json:"trash_percent"`
}

func (a *filesAPI) trashPercent() int {
	if a.cfg.filesTrash != nil {
		return a.cfg.filesTrash()
	}
	return defaultTrashPercent
}

func (a *filesAPI) settings(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.missing(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, filesSettings{FilesSchemaVersion, a.trashPercent()})
}

func (a *filesAPI) setSettings(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		TrashPercent *int `json:"trash_percent"`
	}
	if a.missing(w, r) || !decodePluginBody(w, r, &body, 128) {
		return
	}
	if body.TrashPercent == nil || *body.TrashPercent < 0 || *body.TrashPercent > files.MaxTrashPercent {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	record := func(result audit.Result) {
		if a.cfg.audit != nil {
			a.cfg.audit.Record(audit.Event{User: s.Username, Action: audit.SettingChanged, Target: audit.TargetFiles, Result: result, CorrelationID: correlationID(r)})
		}
	}
	if _, open := a.cfg.admin.Grant(s); !open {
		record(audit.AdminRequired)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return
	}
	if a.cfg.filesTrashSet == nil || a.cfg.filesTrashSet(*body.TrashPercent) != nil {
		record(audit.Failed)
		writeError(w, r, http.StatusInternalServerError, apiError{Code: "internal", Message: "The setting could not be saved.", Recovery: "Try again."})
		return
	}
	record(audit.Success)
	writeJSON(w, http.StatusOK, filesSettings{FilesSchemaVersion, a.trashPercent()})
}
