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
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// Sign-in and control of Tailscale (ADR 0016 T2, T3; G9.2). The core offers
// them beside the plugin's section and opens every dialog; a plugin has no call
// for them.
//
//	GET  /api/v1/plugins/control ?id=   the state and what can be done
//	POST /api/v1/plugins/control        {id, action}
//
// action is login_start, up, down or logout; each needs the administration
// mode. The login address is in the answer of the GET only, for the signed-in
// person; it is in no log, no audit record and no plugin.

const (
	capControl = "tailscale.control"

	// controlDeadline is below the write timeout of the server and above the
	// client's deadline for the broker.
	controlDeadline = 27 * time.Second

	// connectWindow is how long after a sign-in or a connect a connected state
	// counts as its result.
	connectWindow = 10 * time.Minute
)

// awaitedConnection is the last sign-in or connect that has not yet been seen
// connected.
type awaitedConnection struct {
	mu                sync.Mutex
	user, plugin, cid string
	until             time.Time
}

func (c *awaitedConnection) set(user, plugin, cid string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.user, c.plugin, c.cid, c.until = user, plugin, cid, now.Add(connectWindow)
}

func (c *awaitedConnection) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cid = ""
}

// take returns the awaited one once.
func (c *awaitedConnection) take(now time.Time) (user, plugin, cid string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cid == "" || now.After(c.until) {
		return "", "", "", false
	}
	cid, c.cid = c.cid, ""
	return c.user, c.plugin, cid, true
}

type controlResponse struct {
	SchemaVersion int    `json:"schema_version"`
	ObjectState   string `json:"object_state"`
	// Code is success when the state was read, else why not.
	Code  string `json:"code,omitempty"`
	State string `json:"state,omitempty"`
	// Connected: the daemon runs and has an address.
	Connected bool `json:"connected"`
	// Offline: the daemon runs, but the tailnet does not see the node.
	Offline  bool     `json:"offline,omitempty"`
	LoginURL string   `json:"login_url,omitempty"`
	Actions  []string `json:"actions"`
}

// controllable are the actions for the daemon in this state: a daemon Oarfish
// only uses is never signed in or out.
func controllable(object, state string) []string {
	managed := object == host.HostManaged
	switch state {
	case "NeedsLogin":
		if managed {
			return []string{"login_start"}
		}
	case "Stopped":
		if managed {
			return []string{"up", "logout"}
		}
		return []string{"up"}
	case "Running", "Starting", "NeedsMachineAuth":
		if managed {
			return []string{"down", "logout"}
		}
		return []string{"down"}
	}
	return []string{}
}

// controlState answers GET /api/v1/plugins/control. The daemon is read only
// for a plugin that was granted the control, of an object Oarfish set up or
// uses.
func (a *pluginsAPI) controlState(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q, ok := query(w, r, "id")
	if !ok {
		return
	}
	p, ref, ok := a.software(w, r, q.Get("id"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), hostDeadline)
	defer cancel()
	o, ok := a.objects.Object(ctx, ref)
	if !ok {
		writePluginError(w, r, pluginhost.ErrContribution)
		return
	}
	res := controlResponse{SchemaVersion: PluginsSchemaVersion, ObjectState: o.State, Actions: []string{}}
	if granted(p, capControl) && (o.State == host.HostManaged || o.State == host.HostInUse) && a.running.of(ref) == "" {
		st, code := a.objects.Status(ctx)
		res.Code = string(code)
		if code == brokerclient.CodeSuccess {
			res.State, res.LoginURL, res.Actions = st.State, st.LoginURL, controllable(o.State, st.State)
			res.Offline = st.Offline
			res.Connected = st.State == "Running" && len(st.Addresses) > 0 && !st.Offline
			if res.Connected {
				a.connected()
			}
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func granted(p pluginhost.Plugin, capability string) bool {
	return slices.Contains(p.Granted, capability)
}

func (a *pluginsAPI) record(user, plugin, cid string, action audit.Action, result audit.Result) {
	if a.cfg.audit != nil {
		a.cfg.audit.Record(audit.Event{User: user, Action: action, Target: audit.PluginTarget(plugin), Result: result, CorrelationID: cid})
	}
}

// connected records the awaited connection, once.
func (a *pluginsAPI) connected() {
	if user, plugin, cid, ok := a.connecting.take(time.Now()); ok {
		a.record(user, plugin, cid, audit.TailscaleConnected, audit.Success)
	}
}

var controlEvents = map[brokerclient.TailscaleAction]audit.Action{
	brokerclient.TailscaleLogin:  audit.TailscaleLoginStarted,
	brokerclient.TailscaleDown:   audit.TailscaleDisconnected,
	brokerclient.TailscaleLogout: audit.TailscaleLoggedOut,
}

// control answers POST /api/v1/plugins/control.
func (a *pluginsAPI) control(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	p, ref, ok := a.software(w, r, body.ID)
	if !ok {
		return
	}
	action := brokerclient.TailscaleAction(body.Action)
	switch action {
	case brokerclient.TailscaleLogin, brokerclient.TailscaleUp, brokerclient.TailscaleDown, brokerclient.TailscaleLogout:
	default:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	cid := correlationID(r)
	refused := func(code brokerclient.Code) {
		a.record(s.Username, p.ID, cid, audit.TailscaleFailed, audit.PackageResult(string(code)))
		controlFailed(w, r, code)
	}
	if !granted(p, capControl) {
		refused(brokerclient.CodeCapabilityNotGranted)
		return
	}
	grant, open := a.cfg.admin.Grant(s)
	if !open {
		refused(brokerclient.CodeAdminRequired)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), controlDeadline)
	defer cancel()
	code := a.objects.Control(ctx, ref, action, grant, cid)
	if code != brokerclient.CodeSuccess {
		refused(code)
		return
	}
	if event, has := controlEvents[action]; has {
		a.record(s.Username, p.ID, cid, event, audit.Success)
	}
	switch action {
	case brokerclient.TailscaleLogin, brokerclient.TailscaleUp:
		a.connecting.set(s.Username, p.ID, cid, time.Now())
	default:
		a.connecting.clear()
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "code": string(code)})
}

func controlFailed(w http.ResponseWriter, r *http.Request, code brokerclient.Code) {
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
		if !slices.Contains(brokerclient.TailscaleCodes, code) {
			code = brokerclient.CodeInternal
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The connection was not changed.", Recovery: "Reload the page; the state shown there is current."})
	}
}
