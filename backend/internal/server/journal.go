package server

import (
	"context"
	"net/http"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/journalsvc"
	"github.com/swingstate/oarfish/backend/internal/unitname"
)

// The journal view (ADR 0027), tab Protokoll of the page Aktivität. The
// session is enough to read it; what arrives here is masked already.

// JournalReader is what the route needs of the package journalsvc.
type JournalReader interface {
	Read(ctx context.Context, q journalsvc.Query, cid string) (journalsvc.Result, brokerclient.Code)
}

// WithJournal switches the journal view on.
func WithJournal(j JournalReader) Option { return func(c *config) { c.journal = j } }

const (
	journalMaxBody   = 2 << 10
	journalMaxSearch = 100
)

var journalCursorForm = regexp.MustCompile(`^s=[0-9a-f]{32};i=[0-9a-f]{1,16};b=[0-9a-f]{32};m=[0-9a-f]{1,16};t=[0-9a-f]{1,16};x=[0-9a-f]{1,16}$`)

var errJournalUnavailable = apiError{Code: "journal_unavailable", Message: "The journal cannot be read.", Recovery: "Update the components."}

// handleJournal answers POST /api/v1/journal. The record says that the journal
// was read, never what was searched or found.
func handleJournal(cfg config) func(http.ResponseWriter, *http.Request, *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, s *auth.Session) {
		var body struct {
			Since    string `json:"since"`
			Priority string `json:"priority"`
			Unit     string `json:"unit"`
			Before   string `json:"before"`
			Search   string `json:"search"`
		}
		if !decodePluginBody(w, r, &body, journalMaxBody) {
			return
		}
		since := body.Since == "15m" || body.Since == "1h" || body.Since == "boot"
		priority := body.Priority == "all" || body.Priority == "notice" || body.Priority == "warning" || body.Priority == "error"
		unit := body.Unit == "" || body.Unit == "kernel" || unitname.Valid(body.Unit)
		before := body.Before == "" || journalCursorForm.MatchString(body.Before)
		if !since || !priority || !unit || !before || utf8.RuneCountInString(body.Search) > journalMaxSearch {
			writeError(w, r, http.StatusBadRequest, errInvalidRequest)
			return
		}
		if cfg.journal == nil {
			writeError(w, r, http.StatusServiceUnavailable, errJournalUnavailable)
			return
		}
		cid := correlationID(r)
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Second))
		res, code := cfg.journal.Read(r.Context(), journalsvc.Query{
			JournalQuery: brokerclient.JournalQuery{Since: body.Since, Priority: body.Priority, Unit: body.Unit, Before: body.Before},
			Search:       body.Search,
		}, cid)
		if cfg.audit != nil {
			result := audit.Success
			if code != brokerclient.CodeSuccess {
				result = audit.Failed
			}
			cfg.audit.Record(audit.Event{User: s.Username, Action: audit.JournalRead, Target: audit.TargetServices, Result: result, CorrelationID: cid})
		}
		switch code {
		case brokerclient.CodeSuccess:
			writeJSON(w, http.StatusOK, res)
		case brokerclient.CodeBusy:
			writeError(w, r, http.StatusConflict, apiError{Code: "busy", Message: "The journal is being read.", Recovery: "Wait a moment and try again."})
		case brokerclient.CodeRateLimited:
			writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again."})
		case brokerclient.CodeBadRequest, brokerclient.CodeUnavailable:
			writeError(w, r, http.StatusServiceUnavailable, errJournalUnavailable)
		default:
			writeError(w, r, http.StatusBadGateway, apiError{Code: "journal_failed", Message: "The journal could not be read.", Recovery: "Try again."})
		}
	}
}
