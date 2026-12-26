package server

// The updates of the operating system (OSU1): GET /api/v1/os, POST
// /api/v1/os/action and GET /api/v1/os/operation. The service holds no plan of
// its own: it asks the broker each time.

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// OSSchemaVersion is the schema version of the os routes.
const OSSchemaVersion = 1

// Why the updates of the system are not offered.
const (
	OSBrokerUnavailable = "broker_unavailable"
	OSNeedsComponentSet = "needs_component_set"
)

// OSBroker is what these routes need of the broker's client.
type OSBroker interface {
	Available() bool
	Status(ctx context.Context, cid string) (brokerclient.Status, brokerclient.Code)
	OSState(ctx context.Context, cid string) (brokerclient.OSState, brokerclient.Code)
	OSChange(ctx context.Context, action brokerclient.OSAction, plan, group, grant, cid string) brokerclient.Code
	OperationStatus(ctx context.Context, operation, cid string) (brokerclient.Operation, brokerclient.Code)
}

var _ OSBroker = (*brokerclient.Client)(nil)

// WithOS gives the server the updates of the operating system.
func WithOS(b OSBroker, newID func() string) Option {
	return func(c *config) { c.os, c.newOSID = b, newID }
}

type osAPI struct {
	authAPI
	b     OSBroker
	newID func() string
}

type osResponse struct {
	SchemaVersion int `json:"schema_version"`
	// Reason is why updates cannot be managed here, "" when they can.
	Reason  string                  `json:"reason"`
	Plan    *brokerclient.OSPlan    `json:"plan"`
	Running *brokerclient.OSRunning `json:"running"`
}

var errOSUnavailable = apiError{Code: "unavailable", Message: "Updates of the system cannot be managed here.", Recovery: "Check the installation of Oarfish on the hardware."}

func osRefused(w http.ResponseWriter, r *http.Request, code brokerclient.Code) {
	switch code {
	case brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.CodeUnavailable, brokerclient.CodeOperationUnknown:
		writeError(w, r, http.StatusServiceUnavailable, errOSUnavailable)
	default:
		if !slices.Contains(brokerclient.PackageCodes, code) {
			code = brokerclient.CodeInternal
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The request was refused.", Recovery: "Reload the page; the state shown there is current."})
	}
}

// get answers GET /api/v1/os.
func (a *osAPI) get(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	answer := func(reason string, st brokerclient.OSState) {
		writeJSON(w, http.StatusOK, osResponse{SchemaVersion: OSSchemaVersion, Reason: reason, Plan: st.Plan, Running: st.Running})
	}
	if a.b == nil || !a.b.Available() {
		answer(OSBrokerUnavailable, brokerclient.OSState{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), brokerclient.OSDeadline)
	defer cancel()
	st, code := a.b.Status(ctx, a.newID())
	switch {
	case code != brokerclient.CodeSuccess:
		answer(OSBrokerUnavailable, brokerclient.OSState{})
		return
	case !slices.Contains(st.Operations, brokerclient.OpOSState):
		answer(OSNeedsComponentSet, brokerclient.OSState{})
		return
	}
	state, code := a.b.OSState(ctx, correlationID(r))
	if code != brokerclient.CodeSuccess {
		osRefused(w, r, code)
		return
	}
	answer("", state)
}

func (a *osAPI) record(user, cid string, action brokerclient.OSAction, code brokerclient.Code) {
	if a.cfg.audit == nil {
		return
	}
	e := audit.Event{User: user, Action: audit.OSFailed, Target: audit.TargetOS, Result: audit.PackageResult(string(code)), CorrelationID: cid}
	if code == brokerclient.CodeSuccess {
		e.Action = map[brokerclient.OSAction]audit.Action{brokerclient.OSRefresh: audit.OSChecked,
			brokerclient.OSApply: audit.OSUpdated, brokerclient.OSRepair: audit.OSRepaired}[action]
	}
	a.cfg.audit.Record(e)
}

// change answers POST /api/v1/os/action.
func (a *osAPI) change(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Action string `json:"action"`
		Plan   string `json:"plan"`
		Group  string `json:"group"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	action := brokerclient.OSAction(body.Action)
	var valid bool
	switch action {
	case brokerclient.OSRefresh, brokerclient.OSRepair:
		valid = body.Plan == "" && body.Group == ""
	case brokerclient.OSApply:
		valid = isPreflight(body.Plan) && slices.Contains(brokerclient.OSGroups, body.Group)
	}
	if !valid {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.b == nil {
		writeError(w, r, http.StatusServiceUnavailable, errOSUnavailable)
		return
	}
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	cid := correlationID(r)
	grant, open := a.cfg.admin.Grant(s)
	if !open {
		a.record(s.Username, cid, action, brokerclient.CodeAdminRequired)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), brokerclient.OSDeadline)
	defer cancel()
	code := a.b.OSChange(ctx, action, body.Plan, body.Group, grant, cid)
	if code != brokerclient.CodeAccepted {
		a.record(s.Username, cid, action, code)
		osRefused(w, r, code)
		return
	}
	go a.follow(s.Username, cid, action)
	writeJSON(w, http.StatusOK, packageResponse{SchemaVersion: OSSchemaVersion, Code: string(code), Operation: cid})
}

// follow asks for the end of an operation and records it, also when the page
// is closed. It exists only while the operation runs.
func (a *osAPI) follow(user, cid string, action brokerclient.OSAction) {
	poll := a.cfg.operationPoll
	if poll <= 0 {
		poll = operationPoll
	}
	t := time.NewTicker(poll)
	defer t.Stop()
	end := time.NewTimer(2 * time.Hour)
	defer end.Stop()
	for {
		select {
		case <-a.cfg.streamsDone:
			return
		case <-end.C:
			a.record(user, cid, action, brokerclient.CodeTimeout)
			return
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), brokerclient.OSDeadline)
		o, code := a.b.OperationStatus(ctx, cid, a.newID())
		cancel()
		switch {
		case code == brokerclient.CodeSuccess && o.Done:
			a.record(user, cid, action, o.Result)
			return
		case code == brokerclient.CodeSuccess || code == brokerclient.CodeUnavailable || code == brokerclient.CodeBusy:
		default:
			a.record(user, cid, action, code)
			return
		}
	}
}

// step answers GET /api/v1/os/operation.
func (a *osAPI) step(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q, ok := query(w, r, "operation")
	if !ok {
		return
	}
	id := q.Get("operation")
	if !isCorrelationID(id) {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.b == nil {
		writeError(w, r, http.StatusServiceUnavailable, errOSUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), brokerclient.OSDeadline)
	defer cancel()
	o, code := a.b.OperationStatus(ctx, id, correlationID(r))
	switch code {
	case brokerclient.CodeSuccess:
		writeJSON(w, http.StatusOK, operationResponse{SchemaVersion: OSSchemaVersion, Operation: o})
	case brokerclient.CodeOperationNotFound:
		writeError(w, r, http.StatusNotFound, apiError{Code: string(code), Message: "This operation is not known.", Recovery: "Reload the page; the state shown there is current."})
	default:
		osRefused(w, r, code)
	}
}
