package server

import (
	"context"
	"net/http"
	"slices"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// HostObjects is what the two routes of a host object need (ADR 0015 P10 H3
// and H4, G9.1). *hostobject.Source implements it.
type HostObjects interface {
	Object(ctx context.Context, ref string) (host.Object, bool)
	Use(ctx context.Context, ref, preflight, grant, cid string) brokerclient.Code
}

// WithHostObjects enables GET /api/v1/plugins/object and POST
// /api/v1/plugins/use. Without it they answer 503.
func WithHostObjects(h HostObjects) Option { return func(c *config) { c.objects = h } }

type objectResponse struct {
	SchemaVersion int         `json:"schema_version"`
	Object        host.Object `json:"object"`
}

// software is the plugin and the ref of its software, when the plugin runs
// and has one. The answer is written when not.
func (a *pluginsAPI) software(w http.ResponseWriter, r *http.Request, id string) (pluginhost.Plugin, string, bool) {
	if a.unavailable(w, r) {
		return pluginhost.Plugin{}, "", false
	}
	if a.objects == nil {
		writeError(w, r, http.StatusServiceUnavailable, errPluginsUnavailable)
		return pluginhost.Plugin{}, "", false
	}
	p, found := a.h.Plugin(id)
	switch {
	case !found:
		writePluginError(w, r, pluginhost.ErrUnknown)
	case p.State != pluginhost.StateActive && p.State != pluginhost.StateNeedsApproval:
		writePluginError(w, r, pluginhost.ErrNotRunnable)
	case p.Manifest == nil || len(p.Manifest.HostSoftware) != 1:
		writePluginError(w, r, pluginhost.ErrContribution)
	default:
		return p, p.Manifest.HostSoftware[0], true
	}
	return pluginhost.Plugin{}, "", false
}

// object answers GET /api/v1/plugins/object?id=: what the host holds of the
// plugin's software, and the id of these facts.
func (a *pluginsAPI) object(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q, ok := query(w, r, "id")
	if !ok {
		return
	}
	_, ref, ok := a.software(w, r, q.Get("id"))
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
	writeJSON(w, http.StatusOK, objectResponse{SchemaVersion: PluginsSchemaVersion, Object: o})
}

// use answers POST /api/v1/plugins/use {id, preflight}: the confirmed use of
// an object Oarfish did not set up. It needs the administration mode and is
// audited as host_use_confirmed with the target host/package/<ref>.
func (a *pluginsAPI) use(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID        string `json:"id"`
		Preflight string `json:"preflight"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	p, ref, ok := a.software(w, r, body.ID)
	if !ok {
		return
	}
	if !isPreflight(body.Preflight) {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	record := func(result audit.Result) {
		if a.cfg.audit != nil {
			a.cfg.audit.Record(audit.Event{User: s.Username, Action: audit.HostUseConfirmed, Target: audit.HostTarget(string(host.ObjectKind), ref),
				Result: result, CorrelationID: correlationID(r), Plugin: p.ID})
		}
	}
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	grant, open := a.cfg.admin.Grant(s)
	if !open {
		record(audit.AdminRequired)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), hostDeadline)
	defer cancel()
	code := a.objects.Use(ctx, ref, body.Preflight, grant, correlationID(r))
	record(audit.PluginResult(string(code)))
	switch code {
	case brokerclient.CodeSuccess, brokerclient.CodeAlreadyInState:
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "code": string(code)})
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
			code = brokerclient.Code("internal")
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The use was not confirmed.", Recovery: "Reload the page; the state shown there is current."})
	}
}

// isPreflight: 64 lowercase hexadecimal digits.
func isPreflight(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}
