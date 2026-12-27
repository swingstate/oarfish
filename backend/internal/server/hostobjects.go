package server

import (
	"context"
	"net/http"
	"slices"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/hostobject"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// HostObjects is what the routes of a host object need (ADR 0015 P10 H3 and
// H4; ADR 0016 T2, T3). *hostobject.Source implements it.
type HostObjects interface {
	Object(ctx context.Context, ref string) (host.Object, bool)
	Use(ctx context.Context, ref, preflight, grant, cid string) brokerclient.Code
	Adopt(ctx context.Context, ref, preflight, grant, cid string) brokerclient.Code
	Package(ctx context.Context, ref string, action brokerclient.PackageAction, plan, preflight, grant, cid string) brokerclient.Code
	Operation(ctx context.Context, ref, operation, cid string) (brokerclient.Operation, brokerclient.Code)
	Control(ctx context.Context, ref string, action brokerclient.TailscaleAction, grant, cid string) brokerclient.Code
	Status(ctx context.Context) (brokerclient.TailscaleStatus, brokerclient.Code)
}

// WithHostObjects enables the routes of a host object: object, use, package,
// operation and control under /api/v1/plugins. Without it they answer 503.
func WithHostObjects(h HostObjects) Option { return func(c *config) { c.objects = h } }

type objectResponse struct {
	SchemaVersion int         `json:"schema_version"`
	Object        host.Object `json:"object"`
	// Actions are what the page offers for this object: install, remove,
	// adopt and purge, by the state and what the plugin was granted.
	Actions []string `json:"actions"`
	// Operation is the id of an installation or a removal that runs, so that a
	// reloaded page follows it.
	Operation string `json:"operation,omitempty"`
}

// offered are the actions for an object in this state. The broker decides
// again.
func offered(o host.Object, granted []string) []string {
	out := []string{}
	switch {
	case o.State == host.HostAbsent && slices.Contains(granted, "package.install:"+o.Ref):
		out = append(out, "install")
	case o.State == host.HostManaged && slices.Contains(granted, "package.remove:"+o.Ref):
		out = append(out, "remove")
	// An engine changed outside Oarfish, or left half installed, can be
	// removed and then installed again (ADR 0019 A12).
	case o.Ref == host.RefPodman && o.State == host.HostDrifted && slices.Contains(granted, "package.remove:"+o.Ref):
		out = append(out, "remove")
	}
	if (o.State == host.HostForeign || o.State == host.HostInUse) && o.Install == host.InstallPackage && slices.Contains(granted, capControl) {
		out = append(out, "adopt")
	}
	// The memory limits of a managed engine (ADR 0019 A4).
	if o.Ref == host.RefPodman && o.State == host.HostManaged && o.Memory == "off" && slices.Contains(granted, "package.install:"+o.Ref) {
		out = append(out, "memory")
	}
	// A complete removal is for Tailscale only: an engine has none (ADR 0019 C9).
	if o.Ref == host.RefTailscale && hostobject.Purgeable(o) && slices.Contains(granted, "package.remove:"+o.Ref) {
		out = append(out, "purge")
	}
	return out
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
	p, ref, ok := a.software(w, r, q.Get("id"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), hostDeadline)
	defer cancel()
	// Read before the object: what ends between the two is followed once more.
	running := a.running.of(ref)
	o, ok := a.objects.Object(ctx, ref)
	if !ok {
		writePluginError(w, r, pluginhost.ErrContribution)
		return
	}
	res := objectResponse{SchemaVersion: PluginsSchemaVersion, Object: o, Actions: offered(o, p.Granted), Operation: running}
	if running != "" {
		// What the host holds changes right now: nothing is offered or
		// confirmed.
		res.Actions, res.Object.Confirmable = []string{}, false
	}
	writeJSON(w, http.StatusOK, res)
}

// use answers POST /api/v1/plugins/use {id, preflight, adopt}: the confirmed
// use of an object Oarfish did not set up, or with adopt its takeover. It
// needs the administration mode and is audited as host_use_confirmed with the
// target host/package/<ref>.
func (a *pluginsAPI) use(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID        string `json:"id"`
		Preflight string `json:"preflight"`
		Adopt     bool   `json:"adopt"`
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
	if body.Adopt && !granted(p, capControl) {
		record(audit.PluginResult(string(brokerclient.CodeCapabilityNotGranted)))
		writeError(w, r, http.StatusConflict, apiError{Code: string(brokerclient.CodeCapabilityNotGranted), Message: "The use was not confirmed.", Recovery: "Allow the extension to control the software."})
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
	confirm := a.objects.Use
	if body.Adopt {
		confirm = a.objects.Adopt
	}
	code := confirm(ctx, ref, body.Preflight, grant, correlationID(r))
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
