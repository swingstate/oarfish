package server

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// The routes of publishing apps (ADR 0030 V7, V8; PUB2, the owner decision of
// PUB2: the page is the core's own, like the page Apps):
//
//	GET  /api/v1/plugins/publish                 the state, the followed operation, the one-time URI
//	POST /api/v1/plugins/publish {id, action, base, user, password, second, app, sub, login, code}
//
// action is status (GET only), setup, add, change, remove, off, on, unlock,
// update, second or secondconfirm. The core asks, the broker decides again:
// every request names the plugin "publish", and the broker checks its registry
// and the grant of publish.manage. Every POST needs the administration mode
// and the granted capability, and is audited; no name, password or one-time
// code is in a record. The operations that take longer than one request
// (setup, on, unlock, update, second, secondconfirm) answer accepted with the
// id of the operation; the service follows them until they end (so that their
// end is in the audit log when the page is closed), and the GET route answers
// the step and, once, the provisioning URI of a setup or a switch on. The
// plugin process takes no part in a change.

// publishTimeout bounds one synchronous publish operation inside the request;
// the followed ones run detached and are polled.
const publishTimeout = 30 * time.Second

// PublishSource is what the routes need of the broker; *brokerclient.Client
// implements it.
type PublishSource interface {
	Available() bool
	PublishStatus(ctx context.Context, cid string) (brokerclient.PublishState, brokerclient.Code)
	Publish(ctx context.Context, op string, args brokerclient.PublishArgs, grant, cid string) brokerclient.Code
	OperationStatus(ctx context.Context, operation, cid string) (brokerclient.Operation, brokerclient.Code)
}

// publishWork is the followed operation the page asks about: while it runs
// and, when it failed, after its end. It is kept in memory only. Session is
// the id of the session that started the operation; the one-time provisioning
// URI is served to that session only, never to another one.
type publishWork struct {
	Operation string `json:"operation"`
	Action    string `json:"action"`
	Done      bool   `json:"done"`
	Result    string `json:"result,omitempty"`
	Session   string `json:"-"`
}

// publishWorks keeps the last followed operation and the one-time provisioning
// URI of a setup or a switch on. The URI is kept until the operation is
// confirmed, discarded or replaced (a new operation, or an end without a URI,
// clears it); it is served only on an explicit ask, only to the session that
// started the operation and only while the administration mode is open, so a
// visit to the dashboard or another session cannot consume it.
type publishWorks struct {
	mu           sync.Mutex
	last         *publishWork
	provisioning string
}

func (w *publishWorks) begin(action, cid, sessionID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.last = &publishWork{Operation: cid, Action: action, Session: sessionID}
	w.provisioning = ""
}

// end keeps the result and the one-time URI of a followed operation. An end
// without a URI (a confirmation, a discard, a failure) clears it.
func (w *publishWorks) end(cid, result, provisioning string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil || w.last.Operation != cid {
		return
	}
	w.last.Done, w.last.Result = true, result
	w.provisioning = provisioning
}

func (w *publishWorks) current() *publishWork {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil {
		return nil
	}
	c := *w.last
	return &c
}

// provisioningFor answers the one-time URI to the session that started the
// operation, while the administration mode is open. It does not consume it.
func (w *publishWorks) provisioningFor(sessionID string, adminOpen bool) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !adminOpen || w.last == nil || w.last.Session != sessionID {
		return ""
	}
	return w.provisioning
}

// publishAction maps the action of the request to the operation and the audit
// action. The followed operations answer accepted.
var publishActions = map[string]struct {
	op       string
	audit    audit.Action
	followed bool
}{
	"setup":         {brokerclient.OpPublishSetup, audit.PublishSetUp, true},
	"add":           {brokerclient.OpPublishAdd, audit.PublishAdded, false},
	"change":        {brokerclient.OpPublishChange, audit.PublishChanged, false},
	"remove":        {brokerclient.OpPublishRemove, audit.PublishRemoved, false},
	"off":           {brokerclient.OpPublishOff, audit.PublishSwitchedOff, false},
	"on":            {brokerclient.OpPublishOn, audit.PublishSwitchedOn, true},
	"unlock":        {brokerclient.OpPublishUnlock, audit.PublishUnlocked, true},
	"update":        {brokerclient.OpPublishUpdate, audit.PublishUpdated, true},
	"second":        {brokerclient.OpPublishSecond, audit.PublishSecondSet, true},
	"secondconfirm": {brokerclient.OpPublishSecondConfirm, audit.PublishSecondSet, true},
}

// publishSource answers the broker source when the plugin "publish" is active
// and holds the granted capability publish.manage.
func (a *pluginsAPI) publishSource(w http.ResponseWriter, r *http.Request, id string) (PublishSource, []string, bool) {
	if a.unavailable(w, r) {
		return nil, nil, false
	}
	if id != "publish" {
		writePluginError(w, r, pluginhost.ErrUnknown)
		return nil, nil, false
	}
	p, found := a.h.Plugin(id)
	switch {
	case !found:
		writePluginError(w, r, pluginhost.ErrUnknown)
	case p.State != pluginhost.StateActive && p.State != pluginhost.StateNeedsApproval:
		writePluginError(w, r, pluginhost.ErrNotRunnable)
	case !slices.Contains(p.Granted, "publish.manage"):
		writePluginError(w, r, pluginhost.ErrContribution)
	default:
		if a.publish == nil || !a.publish.Available() {
			writeError(w, r, http.StatusServiceUnavailable, errPluginsUnavailable)
			return nil, nil, false
		}
		return a.publish, p.Granted, true
	}
	return nil, nil, false
}

// publishGet answers GET /api/v1/plugins/publish: the state of publishing and
// the followed operation while it runs or after it failed. The one-time
// provisioning URI of a setup or a switch on is answered only on an explicit
// ask (provisioning=1, the page asks, the dashboard card does not), only to
// the session that started the operation and only while the administration
// mode is open; it is kept until it is confirmed, discarded or replaced.
func (a *pluginsAPI) publishGet(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	q, ok := query(w, r, "id", "provisioning")
	if !ok {
		return
	}
	src, _, ok := a.publishSource(w, r, q.Get("id"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), publishTimeout)
	defer cancel()
	st, code := src.PublishStatus(ctx, correlationID(r))
	type response struct {
		SchemaVersion int                        `json:"schema_version"`
		State         *brokerclient.PublishState `json:"state,omitempty"`
		Code          string                     `json:"code,omitempty"`
		Work          *publishWork               `json:"work,omitempty"`
		Provisioning  string                     `json:"provisioning,omitempty"`
	}
	res := response{SchemaVersion: PluginsSchemaVersion, Work: a.publishWorks.current()}
	if q.Get("provisioning") == "1" && a.cfg.admin != nil {
		_, open := a.cfg.admin.Grant(s)
		res.Provisioning = a.publishWorks.provisioningFor(s.ID, open)
	}
	if code == brokerclient.CodeSuccess {
		res.State = &st
	} else {
		res.Code = string(code)
	}
	writeJSON(w, http.StatusOK, res)
}

// publishPost answers POST /api/v1/plugins/publish: it starts one operation.
func (a *pluginsAPI) publishPost(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID       string `json:"id"`
		Action   string `json:"action"`
		Base     string `json:"base"`
		User     string `json:"user"`
		Password string `json:"password"`
		Second   bool   `json:"second"`
		App      string `json:"app"`
		Sub      string `json:"sub"`
		Login    string `json:"login"`
		Code     string `json:"code"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	src, _, ok := a.publishSource(w, r, body.ID)
	if !ok {
		return
	}
	action, known := publishActions[body.Action]
	// Every member that the action does not take stays empty; the broker
	// checks the forms and names what is wrong.
	valid := known
	switch body.Action {
	case "setup":
		valid = valid && body.App == "" && body.Sub == "" && body.Login == "" && body.Code == ""
	case "add":
		valid = valid && body.Base == "" && body.User == "" && body.Password == "" && !body.Second && body.Code == ""
	case "change":
		valid = valid && body.Base == "" && body.User == "" && body.Password == "" && !body.Second && body.Sub == "" && body.Code == ""
	case "remove":
		valid = valid && body.Base == "" && body.User == "" && body.Password == "" && !body.Second && body.Sub == "" && body.Login == "" && body.Code == ""
	case "off", "on", "unlock", "update":
		valid = valid && body.Base == "" && body.User == "" && body.Password == "" && !body.Second && body.App == "" && body.Sub == "" && body.Login == "" && body.Code == ""
	case "second":
		valid = valid && body.Base == "" && body.User == "" && body.App == "" && body.Sub == "" && body.Login == "" && body.Code == ""
	case "secondconfirm":
		valid = valid && body.Base == "" && body.User == "" && !body.Second && body.App == "" && body.Sub == "" && body.Login == ""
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
	record := func(code brokerclient.Code) {
		if a.cfg.audit == nil {
			return
		}
		e := audit.Event{User: s.Username, Action: action.audit, Target: audit.PluginTarget(body.ID), Result: audit.PluginResult(string(code)), CorrelationID: cid}
		if code != brokerclient.CodeSuccess && code != brokerclient.CodeAccepted {
			e.Action = audit.PublishFailed
		}
		a.cfg.audit.Record(e)
	}
	// The source has already checked the granted capability; here the
	// administration mode decides, as on every changing route.
	grant, open := a.cfg.admin.Grant(s)
	if !open {
		record(brokerclient.CodeAdminRequired)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return
	}
	args := brokerclient.PublishArgs{Base: body.Base, User: body.User, Password: body.Password, Second: body.Second,
		App: body.App, Sub: body.Sub, Login: body.Login, Code: body.Code}
	ctx, cancel := context.WithTimeout(r.Context(), publishTimeout)
	defer cancel()
	code := src.Publish(ctx, action.op, args, grant, cid)
	if code == brokerclient.CodeAccepted {
		// The operation runs detached; the service follows it until it ends,
		// so that the end is in the audit log when the page is closed.
		a.publishWorks.begin(body.Action, cid, s.ID)
		go a.followPublish(s.Username, body.ID, cid, action.audit)
		writeJSON(w, http.StatusOK, packageResponse{SchemaVersion: PluginsSchemaVersion, Code: string(code), Operation: cid})
		return
	}
	record(code)
	if code != brokerclient.CodeSuccess {
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "Publishing was not changed.", Recovery: "Reload the page; the state shown there is current."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion})
}

// followPublish asks for the end of a followed publish operation and records
// it, with the one-time provisioning URI for the page. It exists only while
// the operation runs, and ends with the service.
func (a *pluginsAPI) followPublish(user, plugin, cid string, done audit.Action) {
	src := a.publish
	if src == nil {
		return
	}
	poll := a.cfg.operationPoll
	if poll <= 0 {
		poll = operationPoll
	}
	record := func(code brokerclient.Code, provisioning string) {
		a.publishWorks.end(cid, string(code), provisioning)
		if a.cfg.audit == nil {
			return
		}
		e := audit.Event{User: user, Action: audit.PublishFailed, Target: audit.PluginTarget(plugin), Result: audit.PluginResult(string(code)), CorrelationID: cid}
		if code == brokerclient.CodeSuccess {
			e.Action = done
		}
		a.cfg.audit.Record(e)
	}
	t := time.NewTicker(poll)
	defer t.Stop()
	end := time.After(operationLimit)
	for {
		select {
		case <-a.cfg.streamsDone:
			return
		case <-end:
			record(brokerclient.CodeTimeout, "")
			return
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), hostDeadline)
		o, code := src.OperationStatus(ctx, cid, cid)
		cancel()
		switch {
		case code == brokerclient.CodeSuccess && o.Done:
			provisioning := ""
			if o.Publish != nil {
				provisioning = o.Publish.Provisioning
			}
			record(o.Result, provisioning)
			return
		case code == brokerclient.CodeSuccess || code == brokerclient.CodeUnavailable:
		default:
			record(code, "")
			return
		}
	}
}
