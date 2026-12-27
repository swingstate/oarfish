package server

import (
	"net/http"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
)

// ChangesSchemaVersion is the version of GET /api/v1/changes.
const ChangesSchemaVersion = 1

// maxChanges is how many entries one answer holds.
const maxChanges = 500

// notChanges are the entries that changed nothing: reading files and requests
// that were refused before anything happened.
var notChanges = map[audit.Action]bool{
	audit.RequestRejected: true, audit.FilesListed: true, audit.FilesViewed: true, audit.FilesDownloaded: true, audit.JournalRead: true,
}

type changesResponse struct {
	SchemaVersion int            `json:"schema_version"`
	Truncated     bool           `json:"truncated"`
	Changes       []audit.Change `json:"changes"`
}

// handleChanges answers the tab Änderungen of the page Aktivität from the audit
// file (ADR 0009 E7; D-C164). Read only.
func handleChanges(cfg config) func(http.ResponseWriter, *http.Request, *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
		v := changesResponse{SchemaVersion: ChangesSchemaVersion, Changes: []audit.Change{}}
		if cfg.audit != nil {
			v.Changes, v.Truncated = cfg.audit.Changes(maxChanges, func(a audit.Action) bool { return !notChanges[a] })
		}
		writeJSON(w, http.StatusOK, v)
	}
}
