package server

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// The routes of a package operation (ADR 0016 T2, T9; G9.2). The core drives
// it: the plugin's page offers it, the core's dialog asks, and a plugin takes
// no part in it.
//
//	POST /api/v1/plugins/package   {id, action, plan, preflight}
//	GET  /api/v1/plugins/operation ?id=&operation=
//
// action is plan, install, remove or purge. All need the administration mode
// and answer accepted with the id of the operation; the page asks the second
// route for its step. An installation and a removal are also followed by the
// service until they end, so that their end is in the audit log when the page
// is closed. No name of a package, a source or a file comes from a request.

const (
	// operationPoll is how often the service asks for the step of an
	// installation or a removal; operationLimit is longer than the worker may
	// run (ADR 0014 S1: 60 minutes).
	operationPoll  = 3 * time.Second
	operationLimit = 65 * time.Minute
)

// runningOperations are the installations and removals the service follows,
// by the software's ref.
type runningOperations struct {
	mu  sync.Mutex
	ids map[string]string
}

func (r *runningOperations) of(ref string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ids[ref]
}

func (r *runningOperations) start(ref, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ids == nil {
		r.ids = map[string]string{}
	}
	r.ids[ref] = id
}

func (r *runningOperations) end(ref, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ids[ref] == id {
		delete(r.ids, ref)
	}
}

type packageResponse struct {
	SchemaVersion int    `json:"schema_version"`
	Code          string `json:"code"`
	Operation     string `json:"operation"`
}

type operationResponse struct {
	SchemaVersion int                    `json:"schema_version"`
	Operation     brokerclient.Operation `json:"operation"`
}

func packageRefused(w http.ResponseWriter, r *http.Request, code brokerclient.Code) {
	switch code {
	case brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.CodeUnavailable:
		writeError(w, r, http.StatusServiceUnavailable, apiError{Code: "unavailable", Message: "The privilege broker cannot be reached.", Recovery: "Check the installation of Oarfish on the device."})
	case brokerclient.CodePluginsDisabled:
		writeError(w, r, http.StatusServiceUnavailable, errPluginsUnavailable)
	case brokerclient.CodeRateLimited:
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again."})
	default:
		known := false
		for _, c := range brokerclient.PackageCodes {
			known = known || c == code
		}
		if !known {
			code = brokerclient.CodeInternal
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The package was not changed.", Recovery: "Reload the page; the state shown there is current."})
	}
}

// packageAudit records one end or refusal of a package operation.
func (a *pluginsAPI) packageAudit(user, plugin, cid string, action brokerclient.PackageAction, code brokerclient.Code) {
	if a.cfg.audit == nil {
		return
	}
	failed, installed, removed := audit.TailscaleFailed, audit.TailscaleInstalled, audit.TailscaleRemoved
	if plugin == "containers" {
		failed, installed, removed = audit.EngineFailed, audit.EngineInstalled, audit.EngineRemoved
	}
	e := audit.Event{User: user, Action: failed, Target: audit.PluginTarget(plugin), Result: audit.PackageResult(string(code)), CorrelationID: cid}
	if code == brokerclient.CodeSuccess {
		e.Action = installed
		if action == brokerclient.PackageRemoveAction || action == brokerclient.PackagePurgeAction {
			e.Action = removed
		}
		if action == brokerclient.PackageMemoryAction && plugin == "containers" {
			e.Action = audit.EngineMemory
		}
	}
	a.cfg.audit.Record(e)
}

// packageStart answers POST /api/v1/plugins/package.
func (a *pluginsAPI) packageStart(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID        string `json:"id"`
		Action    string `json:"action"`
		Plan      string `json:"plan"`
		Preflight string `json:"preflight"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	p, ref, ok := a.software(w, r, body.ID)
	if !ok {
		return
	}
	action := brokerclient.PackageAction(body.Action)
	var valid bool
	switch action {
	case brokerclient.PackagePlanAction:
		valid = body.Plan == "" && isPreflight(body.Preflight)
	case brokerclient.PackageInstallAction:
		valid = isPreflight(body.Plan) && isPreflight(body.Preflight)
	case brokerclient.PackageRemoveAction, brokerclient.PackagePurgeAction, brokerclient.PackageMemoryAction:
		valid = body.Plan == "" && isPreflight(body.Preflight)
	}
	if !valid {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	cid := correlationID(r)
	grant, open := a.cfg.admin.Grant(s)
	if !open {
		a.packageAudit(s.Username, p.ID, cid, action, brokerclient.CodeAdminRequired)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), hostDeadline)
	defer cancel()
	code := a.objects.Package(ctx, ref, action, body.Plan, body.Preflight, grant, cid)
	if code != brokerclient.CodeAccepted {
		a.packageAudit(s.Username, p.ID, cid, action, code)
		packageRefused(w, r, code)
		return
	}
	if action != brokerclient.PackagePlanAction {
		a.running.start(ref, cid)
		go a.follow(s.Username, p.ID, ref, cid, action)
	}
	writeJSON(w, http.StatusOK, packageResponse{SchemaVersion: PluginsSchemaVersion, Code: string(code), Operation: cid})
}

// follow asks for the end of an installation or a removal and records it. It
// exists only while such an operation runs, and ends with the service.
func (a *pluginsAPI) follow(user, plugin, ref, cid string, action brokerclient.PackageAction) {
	poll, limit := a.cfg.operationPoll, operationLimit
	if poll <= 0 {
		poll = operationPoll
	}
	defer a.running.end(ref, cid)
	t := time.NewTicker(poll)
	defer t.Stop()
	end := time.After(limit)
	for {
		select {
		case <-a.cfg.streamsDone:
			return
		case <-end:
			a.packageAudit(user, plugin, cid, action, brokerclient.CodeTimeout)
			return
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), hostDeadline)
		o, code := a.objects.Operation(ctx, ref, cid, cid)
		cancel()
		switch {
		case code == brokerclient.CodeSuccess && o.Done:
			a.packageAudit(user, plugin, cid, action, o.Result)
			return
		case code == brokerclient.CodeSuccess || code == brokerclient.CodeUnavailable:
			// It runs, or the broker is between two starts.
		default:
			a.packageAudit(user, plugin, cid, action, code)
			return
		}
	}
}

// operation answers GET /api/v1/plugins/operation: the step or the end of a
// package operation.
func (a *pluginsAPI) operation(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q, ok := query(w, r, "id", "operation")
	if !ok {
		return
	}
	_, ref, ok := a.software(w, r, q.Get("id"))
	if !ok {
		return
	}
	id := q.Get("operation")
	if !isCorrelationID(id) {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), hostDeadline)
	defer cancel()
	o, code := a.objects.Operation(ctx, ref, id, correlationID(r))
	switch code {
	case brokerclient.CodeSuccess:
		if o.Done {
			// The page sees the end first: what it asks next offers the
			// buttons again, before the service has followed it.
			a.running.end(ref, id)
		}
		writeJSON(w, http.StatusOK, operationResponse{SchemaVersion: PluginsSchemaVersion, Operation: o})
	case brokerclient.CodeOperationNotFound:
		writeError(w, r, http.StatusNotFound, apiError{Code: string(code), Message: "This operation is not known.", Recovery: "Reload the page; the state shown there is current."})
	default:
		packageRefused(w, r, code)
	}
}

// isCorrelationID: 16 lowercase hexadecimal digits.
func isCorrelationID(s string) bool {
	return len(s) == 16 && isPreflight(s+s+s+s)
}
