package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/boardlist"
)

// Boards installs board profile lists (ADR 0026), downloaded or uploaded. No
// grant: only a list the owner signed, never an older one, is taken.
type Boards struct {
	Fetch interface {
		FetchBoardList(context.Context) (list, sig []byte, err error)
	}
	// Install verifies and stores; Apply puts the installed list to use.
	Install func(list, sig []byte) (changed bool, err error)
	Apply   func()
	Audit   func(audit.Event)
	NewID   func() string

	mu sync.Mutex
}

// WithBoards enables the routes of /api/v1/boards. Without it they answer 503.
func WithBoards(b *Boards) Option { return func(c *config) { c.boards = b } }

type boardsAPI struct{ b *Boards }

const maxBoardUpload = 2*boardlist.MaxList + 4*boardlist.MaxSig

func (a *boardsAPI) unavailable(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusServiceUnavailable, apiError{Code: "board_list_unavailable",
		Message: "Board profiles cannot be installed here.", Recovery: "Update Oarfish, then try again."})
}

func (a *boardsAPI) check(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.b == nil || a.b.Fetch == nil {
		a.unavailable(w, r)
		return
	}
	if !decodeOptionalBody(w, r, &struct{}{}) {
		return
	}
	list, sig, err := a.b.Fetch.FetchBoardList(r.Context())
	if err != nil {
		writeError(w, r, http.StatusBadGateway, apiError{Code: "board_list_missing",
			Message: "The board profiles could not be downloaded.", Recovery: "Try again later."})
		return
	}
	a.install(w, r, s, list, sig)
}

func (a *boardsAPI) upload(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.b == nil {
		a.unavailable(w, r)
		return
	}
	var req struct {
		List      string `json:"list"`
		Signature string `json:"signature"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBoardUpload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || dec.More() {
		writeError(w, r, http.StatusBadRequest, apiError{Code: "board_list_invalid",
			Message: "The files are not a board profile list.", Recovery: "Choose boards.json and boards.json.sig."})
		return
	}
	a.install(w, r, s, []byte(req.List), []byte(req.Signature))
}

func (a *boardsAPI) install(w http.ResponseWriter, r *http.Request, s *auth.Session, list, sig []byte) {
	a.b.mu.Lock()
	defer a.b.mu.Unlock()
	changed, err := a.b.Install(list, sig)
	if err != nil {
		status, code, message := http.StatusInternalServerError, "board_list_failed", "The board profiles could not be stored."
		switch {
		case errors.Is(err, boardlist.ErrInvalid):
			status, code, message = http.StatusUnprocessableEntity, "board_list_invalid", "The board profile list is not valid."
		case errors.Is(err, boardlist.ErrSignature):
			status, code, message = http.StatusUnprocessableEntity, "board_list_signature", "The signature of the board profile list is not accepted."
		case errors.Is(err, boardlist.ErrOld):
			status, code, message = http.StatusConflict, "board_list_old", "The board profile list is older than the one in use."
		case errors.Is(err, boardlist.ErrConflict):
			status, code, message = http.StatusConflict, "board_list_conflict", "The list differs from the one in use under the same number."
		}
		writeError(w, r, status, apiError{Code: code, Message: message, Recovery: "Try again with a current list."})
		return
	}
	if changed {
		a.b.Apply()
		if a.b.Audit != nil {
			a.b.Audit(audit.Event{User: s.Username, Action: audit.BoardListInstalled, Target: audit.TargetDevice,
				Result: audit.Success, CorrelationID: a.b.NewID()})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "changed": changed})
}
