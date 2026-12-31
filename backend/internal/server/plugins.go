package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// PluginsSchemaVersion is the version of the answers of /api/v1/plugins.
const PluginsSchemaVersion = 1

// PluginHost is what the plugin routes need (ADR 0015 P6, P7; G8.3).
// *pluginhost.Host implements it.
type PluginHost interface {
	Overview(ctx context.Context, refresh bool) pluginhost.Overview
	Plugin(id string) (pluginhost.Plugin, bool)
	Failures(id string) int
	View(ctx context.Context, r pluginhost.ViewRequest) (pluginhost.ViewAnswer, error)
	Action(ctx context.Context, r pluginhost.ActionRequest) ([]contract.Elem, error)
	Provider(ctx context.Context, id, contractID, request string) (pluginhost.ProviderAnswer, error)
	Manage(ctx context.Context, id, op, grant string) brokerclient.Code
	ActionNeedsGrant(id string) bool
}

var _ PluginHost = (*pluginhost.Host)(nil)

// WithPlugins enables the routes of the plugin system. Without it they
// answer 503 plugins_unavailable; the page "Erweiterungen" does not exist.
func WithPlugins(h PluginHost) Option { return func(c *config) { c.plugins = h } }

// WithPublish enables the routes of publishing apps (ADR 0030; PUB2). Without
// it they answer 503 plugins_unavailable.
func WithPublish(p PublishSource) Option { return func(c *config) { c.publish = p } }

type pluginsAPI struct {
	authAPI
	h       PluginHost
	objects HostObjects
	// publish is the broker source of the publishing routes (PUB2).
	publish PublishSource
	// publishWorks is the followed publish operation and its one-time URI.
	publishWorks publishWorks
	// running are the package operations that are followed.
	running runningOperations
	// connecting is the sign-in or connect whose success is not yet read.
	connecting awaitedConnection
	// works is the last work on an app.
	works appWorks
}

var errPluginsUnavailable = apiError{
	Code:     "plugins_unavailable",
	Message:  "Extensions are not available.",
	Recovery: "Extensions are switched off or the privilege broker cannot be reached. Oarfish works without them.",
}

func (a *pluginsAPI) unavailable(w http.ResponseWriter, r *http.Request) bool {
	if a.h != nil {
		return false
	}
	writeError(w, r, http.StatusServiceUnavailable, errPluginsUnavailable)
	return true
}

// pluginEntry is one plugin of GET /api/v1/plugins.
type pluginEntry struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
	NameKey string `json:"name_key,omitempty"`
	Summary string `json:"summary_key,omitempty"`
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
	// ReasonDetail says for an unavailable plugin what does not fit.
	ReasonDetail string `json:"reason_detail,omitempty"`
	Failures     int    `json:"failures"`
	// Contributions are the extension points the core shows for an active
	// plugin, and for a failed one, whose parts show the error state with a
	// link to the page "Erweiterungen" (contract 6); empty otherwise.
	Contributions []contribution `json:"contributions"`
	// Texts are the plugin's locale files (de, en), at most 64 KiB each
	// (contract C-7): the renderer resolves the plugin's keys with them.
	Texts map[string]map[string]string `json:"texts,omitempty"`
	// HostSoftware are the refs of the software the plugin works with: the
	// core shows their object state and its own confirmation beside the
	// plugin's section.
	HostSoftware []string `json:"host_software,omitempty"`
}

type contribution struct {
	Point    string `json:"point"`
	Group    string `json:"group,omitempty"`
	Page     string `json:"page,omitempty"`
	View     string `json:"view,omitempty"`
	Object   string `json:"object,omitempty"`
	LabelKey string `json:"label_key,omitempty"`
	Action   string `json:"action,omitempty"`
	// NeedsAdmin: an action here can reach a changing call; the page asks
	// for the administration mode first.
	NeedsAdmin bool `json:"needs_admin,omitempty"`
}

type pluginsResponse struct {
	SchemaVersion int           `json:"schema_version"`
	System        string        `json:"system"`
	AnyAvailable  bool          `json:"any_available"`
	Plugins       []pluginEntry `json:"plugins"`
}

func (a *pluginsAPI) entry(p pluginhost.Plugin) pluginEntry {
	e := pluginEntry{ID: p.ID, State: p.State, Reason: p.Reason, ReasonDetail: p.Detail, Failures: a.h.Failures(p.ID), Contributions: []contribution{}}
	if p.Manifest == nil {
		return e
	}
	m := p.Manifest
	e.Version, e.NameKey, e.Summary, e.Texts = m.Version, m.NameKey, m.SummaryKey, m.Texts
	if p.State == pluginhost.StateActive || p.State == pluginhost.StateNeedsApproval || p.State == pluginhost.StateFailed {
		e.HostSoftware = m.HostSoftware
		admin := a.h.ActionNeedsGrant(p.ID)
		for _, c := range m.Contributions {
			if c.Point == contract.PointProvider {
				continue // the core shows providers itself
			}
			e.Contributions = append(e.Contributions, contribution{Point: c.Point, Group: c.Group, Page: c.Page, View: c.View,
				Object: c.Object, LabelKey: c.LabelKey, Action: c.Action, NeedsAdmin: admin})
		}
	}
	return e
}

// list answers GET /api/v1/plugins. With fresh=1 (the page "Erweiterungen")
// the host reads the broker's registry, at most every 10 s; without it the
// answer comes from memory, so that the navigation and the other pages do not
// start the broker.
func (a *pluginsAPI) list(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	q, ok := query(w, r, "fresh")
	if !ok {
		return
	}
	o := a.h.Overview(r.Context(), q.Get("fresh") == "1")
	resp := pluginsResponse{SchemaVersion: PluginsSchemaVersion, System: o.System, AnyAvailable: o.AnyAvailable, Plugins: []pluginEntry{}}
	for _, p := range o.Plugins {
		// An unavailable plugin is listed with its reason and nothing to
		// install (ADR 0016 T6); it is not offered (ORB-PLG-007).
		resp.Plugins = append(resp.Plugins, a.entry(p))
	}
	writeJSON(w, http.StatusOK, resp)
}

// hostFact is one fact the install dialog shows, with the id of what the
// dialog showed (ADR 0015 P10 H4 rule 3).
type hostFact struct {
	Kind      string `json:"kind"`
	Ref       string `json:"ref"`
	State     string `json:"state"`
	Preflight string `json:"preflight"`
}

type capabilityEntry struct {
	ID        string `json:"id"`
	ReasonKey string `json:"reason_key"`
	Granted   bool   `json:"granted"`
}

type detailPlatforms struct {
	Arch       []string `json:"arch"`
	OSAdapters []string `json:"os_adapters"`
	Boards     []string `json:"boards"`
	Requires   []string `json:"requires"`
}

type pluginDetail struct {
	SchemaVersion int             `json:"schema_version"`
	Plugin        pluginEntry     `json:"plugin"`
	Publisher     string          `json:"publisher,omitempty"`
	Sandbox       string          `json:"sandbox,omitempty"`
	StateMaxBytes int             `json:"state_max_bytes,omitempty"`
	Platforms     detailPlatforms `json:"platforms"`
	// KeepsPackages: removing the plugin leaves its system packages
	// installed (none for probe).
	KeepsPackages bool              `json:"keeps_packages"`
	Capabilities  []capabilityEntry `json:"capabilities"`
	Packages      []string          `json:"packages"`
	HostSoftware  []string          `json:"host_software"`
	HostTouches   []string          `json:"host_touches"`
	Effects       []string          `json:"effects"`
	HostFacts     []hostFact        `json:"host_facts"`
	// HostRead is known, or unavailable when the inventory could not be read
	// (unknown is not absent).
	HostRead string `json:"host_read"`
	// Diagnostic is the answer of the provider contract diagnostic.probe,
	// shown on this entry only (D-C124 item 3); null when the plugin does not
	// provide it or is not active.
	Diagnostic *pluginhost.DiagnosticState `json:"diagnostic"`
	// DiagnosticProvided: the manifest provides diagnostic.probe, so a null
	// answer of an active plugin is "Antwortet nicht" (contract table C-6).
	DiagnosticProvided bool `json:"diagnostic_provided"`
}

// detail answers GET /api/v1/plugins/detail?id=: what the install dialog of
// specification 7.3 shows, with the host facts the plugin's capabilities and
// software refs may see.
func (a *pluginsAPI) detail(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	q, ok := query(w, r, "id")
	if !ok {
		return
	}
	p, found := a.h.Plugin(q.Get("id"))
	if !found {
		writePluginError(w, r, pluginhost.ErrUnknown)
		return
	}
	d := pluginDetail{SchemaVersion: PluginsSchemaVersion, Plugin: a.entry(p), Capabilities: []capabilityEntry{},
		Packages: []string{}, HostSoftware: []string{}, HostTouches: []string{}, Effects: []string{}, HostFacts: []hostFact{}, HostRead: "known"}
	if m := p.Manifest; m != nil {
		d.Publisher, d.Sandbox, d.StateMaxBytes, d.KeepsPackages = m.Publisher, m.Sandbox, m.StateMaxBytes, m.KeepsPackages
		d.Platforms = detailPlatforms{Arch: nonNil(m.Platforms.Arch), OSAdapters: nonNil(m.Platforms.OSAdapters),
			Boards: nonNil(m.Platforms.Boards), Requires: nonNil(m.Platforms.Requires)}
		declared := []string{}
		for _, c := range m.Capabilities {
			granted := false
			for _, g := range p.Granted {
				granted = granted || g == c.ID
			}
			d.Capabilities = append(d.Capabilities, capabilityEntry{ID: c.ID, ReasonKey: c.ReasonKey, Granted: granted})
			declared = append(declared, c.ID)
		}
		for _, pk := range m.Packages {
			d.Packages = append(d.Packages, pk.Ref)
		}
		d.HostSoftware = append(d.HostSoftware, m.HostSoftware...)
		d.HostTouches = append(d.HostTouches, m.HostTouches...)
		d.Effects = append(d.Effects, m.Effects...)
		if a.cfg.host == nil {
			d.HostRead = "unavailable"
		} else {
			ctx, cancel := context.WithTimeout(r.Context(), hostDeadline)
			inv := host.ForPlugin(a.cfg.host.Inventory(ctx), declared, m.HostSoftware, host.Product)
			cancel()
			for _, k := range inv.Kinds {
				for _, f := range k.Facts {
					d.HostFacts = append(d.HostFacts, hostFact{Kind: string(k.Kind), Ref: f.Ref, State: f.State,
						Preflight: host.PreflightID(string(k.Kind), f.Ref, f.State)})
				}
			}
		}
		for _, c := range m.Contributions {
			if c.Point != contract.PointProvider || c.Contract != "diagnostic.probe" {
				continue
			}
			d.DiagnosticProvided = true
			if p.State != pluginhost.StateActive {
				break
			}
			ctx, cancel := context.WithTimeout(r.Context(), contract.Limits.BudgetOther+time.Second)
			if pa, err := a.h.Provider(ctx, p.ID, c.Contract, "state"); err == nil {
				if s, ok := pa.Data.(pluginhost.DiagnosticState); ok {
					d.Diagnostic = &s
				}
			}
			cancel()
		}
	}
	writeJSON(w, http.StatusOK, d)
}

// manageAudit is the audit action of each operation of the page.
var manageAudit = map[string]audit.Action{
	pluginhost.ManageInstall:    audit.PluginInstalled,
	pluginhost.ManageApprove:    audit.PluginApproved,
	pluginhost.ManageActivate:   audit.PluginActivated,
	pluginhost.ManageDeactivate: audit.PluginDeactivated,
	pluginhost.ManageRemove:     audit.PluginRemoved,
	pluginhost.ManageRemoveKeep: audit.PluginRemoved,
}

// manage answers POST /api/v1/plugins/manage {id, op}. Every operation that
// reaches the broker needs the administration mode (the catalogue's proof
// admin); "retry" clears the core's own failure count and needs none. Each is
// audited with the target plugin/<id>; removing with the data adds the entry
// plugin_data_deleted.
func (a *pluginsAPI) manage(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	var body struct {
		ID string `json:"id"`
		Op string `json:"op"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	p, found := a.h.Plugin(body.ID)
	_, knownOp := manageAudit[body.Op]
	if !found || !knownOp && body.Op != pluginhost.ManageRetry {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if body.Op == pluginhost.ManageRetry {
		a.h.Manage(r.Context(), p.ID, body.Op, "")
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "code": "success"})
		return
	}
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	grant, open := a.cfg.admin.Grant(s)
	if !open {
		a.recordPlugin(r, s.Username, manageAudit[body.Op], p.ID, audit.AdminRequired)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return
	}
	var shares *sharesLeft
	if p.ID == pluginFiles && slices.Contains([]string{pluginhost.ManageDeactivate, pluginhost.ManageRemove, pluginhost.ManageRemoveKeep}, body.Op) && a.filesOn(r.Context()) {
		// Each share may take the time of a server that does not answer.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(3 * time.Minute))
		shares = a.closeFiles(r, s, grant)
	}
	code := a.h.Manage(r.Context(), p.ID, body.Op, grant)
	a.recordPlugin(r, s.Username, manageAudit[body.Op], p.ID, audit.PluginResult(string(code)))
	if body.Op == pluginhost.ManageRemove && (code == brokerclient.CodeSuccess || code == brokerclient.CodeAlreadyInState) {
		a.recordPlugin(r, s.Username, audit.PluginDataDeleted, p.ID, audit.PluginResult(string(code)))
	}
	switch code {
	case brokerclient.CodeSuccess, brokerclient.CodeAlreadyInState:
		out := map[string]any{"schema_version": PluginsSchemaVersion, "code": string(code)}
		if shares != nil {
			out["shares"] = shares
		}
		writeJSON(w, http.StatusOK, out)
	case brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.CodeUnavailable:
		writeError(w, r, http.StatusServiceUnavailable, apiError{Code: "unavailable", Message: "The privilege broker cannot be reached.", Recovery: "Check the installation of Oarfish on the device."})
	case brokerclient.CodePluginsDisabled:
		writeError(w, r, http.StatusServiceUnavailable, errPluginsUnavailable)
	case brokerclient.CodeRateLimited:
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again."})
	default:
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The extension could not be changed.", Recovery: "Reload the page; the state shown there is current."})
	}
}

// sharesLeft is what the page says after Files was switched off: the shares
// that are still connected because something uses them.
type sharesLeft struct {
	Known     bool     `json:"known"`
	Connected []string `json:"connected"`
}

// closeFiles ends what Files does and disconnects the shares, while the plugin
// still may (ADR 0017 A4). A share that cannot be disconnected does not keep the
// plugin on. A person who leaves the page does not leave half of it.
func (a *pluginsAPI) closeFiles(r *http.Request, s *auth.Session, grant string) *sharesLeft {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
	defer cancel()
	if a.cfg.files != nil {
		a.cfg.files.StopAll(ctx)
	}
	if a.cfg.shares == nil {
		return &sharesLeft{Known: true, Connected: []string{}}
	}
	left, known := a.cfg.shares.disconnectAll(ctx, grant, func(code brokerclient.Code) {
		if a.cfg.audit == nil {
			return
		}
		e := audit.Event{User: s.Username, Action: audit.ShareFailed, Target: audit.TargetFiles, Result: audit.ShareResult(string(code)), CorrelationID: correlationID(r)}
		if code == brokerclient.CodeSuccess {
			e.Action = audit.ShareUnmounted
		}
		a.cfg.audit.Record(e)
	})
	return &sharesLeft{Known: known, Connected: left}
}

func (a *pluginsAPI) recordPlugin(r *http.Request, user string, action audit.Action, id string, result audit.Result) {
	if a.cfg.audit == nil {
		return
	}
	a.cfg.audit.Record(audit.Event{User: user, Action: action, Target: audit.PluginTarget(id), Result: result,
		CorrelationID: correlationID(r), Plugin: id})
}

type viewResponse struct {
	SchemaVersion int             `json:"schema_version"`
	ReadAt        string          `json:"read_at"`
	Stale         bool            `json:"stale"`
	Elements      []contract.Elem `json:"elements"`
}

// view answers GET /api/v1/plugins/view?id=&point=&view= (and page, object,
// ref, cursor): the plugin's checked answer.
func (a *pluginsAPI) view(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	q, ok := query(w, r, "id", "point", "view", "page", "object", "ref", "cursor")
	if !ok {
		return
	}
	ans, err := a.h.View(r.Context(), pluginhost.ViewRequest{ID: q.Get("id"), Point: q.Get("point"), View: q.Get("view"),
		Page: q.Get("page"), Object: q.Get("object"), Ref: q.Get("ref"), Cursor: q.Get("cursor")})
	if err != nil {
		writePluginError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, viewResponse{SchemaVersion: PluginsSchemaVersion, ReadAt: ans.At.UTC().Format(time.RFC3339),
		Stale: ans.Stale, Elements: ans.Elements})
}

// maxActionBody bounds an action: 16 arguments of 1024 characters and the
// envelope.
const maxActionBody = 20 << 10

// action answers POST /api/v1/plugins/action {id, point, name, object, ref,
// args}: only an action the plugin offered. When the plugin can reach a
// changing call, the administration mode is needed and its grant goes with
// the action; otherwise none is sent.
func (a *pluginsAPI) action(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	var body struct {
		ID     string            `json:"id"`
		Point  string            `json:"point"`
		Name   string            `json:"name"`
		Object string            `json:"object"`
		Ref    string            `json:"ref"`
		Args   map[string]string `json:"args"`
	}
	if !decodePluginBody(w, r, &body, maxActionBody) {
		return
	}
	if _, found := a.h.Plugin(body.ID); !found {
		writePluginError(w, r, pluginhost.ErrUnknown)
		return
	}
	grant := ""
	if a.h.ActionNeedsGrant(body.ID) {
		if a.cfg.admin == nil {
			writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
			return
		}
		g, open := a.cfg.admin.Grant(s)
		if !open {
			writeError(w, r, http.StatusForbidden, errAdminRequired)
			return
		}
		grant = g
	}
	elems, err := a.h.Action(r.Context(), pluginhost.ActionRequest{ID: body.ID, Point: body.Point, Name: body.Name,
		Object: body.Object, Ref: body.Ref, Args: body.Args, Grant: grant})
	if err != nil {
		writePluginError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, viewResponse{SchemaVersion: PluginsSchemaVersion, ReadAt: time.Now().UTC().Format(time.RFC3339), Elements: elems})
}

// writePluginError maps the host's errors. Nothing a plugin wrote reaches the
// answer.
func writePluginError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, pluginhost.ErrUnknown):
		writeError(w, r, http.StatusNotFound, apiError{Code: "plugin_unknown", Message: "This extension does not exist.", Recovery: "Open the page Erweiterungen."})
	case errors.Is(err, pluginhost.ErrSystem):
		writeError(w, r, http.StatusServiceUnavailable, errPluginsUnavailable)
	case errors.Is(err, pluginhost.ErrNotRunnable):
		writeError(w, r, http.StatusConflict, apiError{Code: "plugin_inactive", Message: "The extension is not active.", Recovery: "Activate it on the page Erweiterungen."})
	case errors.Is(err, pluginhost.ErrContribution):
		writeError(w, r, http.StatusNotFound, apiError{Code: "contribution_unknown", Message: "The extension has no such view or action.", Recovery: "Reload the page."})
	case errors.Is(err, pluginhost.ErrBadRequest):
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	case errors.Is(err, pluginhost.ErrBusy):
		w.Header().Set("Retry-After", "5")
		writeError(w, r, http.StatusServiceUnavailable, apiError{Code: "plugins_busy", Message: "Two extensions are at work.", Recovery: "Try again in a few seconds."})
	case errors.Is(err, pluginhost.ErrRateLimited):
		w.Header().Set("Retry-After", "10")
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Extensions were started too often.", Recovery: "Try again in a few seconds."})
	case errors.Is(err, pluginhost.ErrRefused):
		writeError(w, r, http.StatusBadGateway, apiError{Code: "plugin_error", Message: "The extension could not answer.", Recovery: "Try again. Oarfish itself is not affected."})
	default:
		writeError(w, r, http.StatusBadGateway, apiError{Code: "plugin_failed", Message: "The extension did not answer as it must.", Recovery: "Try again later. Oarfish itself is not affected."})
	}
}

// maxQueryValue bounds one query value.
const maxQueryValue = 256

// query reads the query: only the named keys, each at most once and short.
func query(w http.ResponseWriter, r *http.Request, keys ...string) (url.Values, bool) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	ok := err == nil && len(r.URL.RawQuery) <= 2048
	for k, v := range q {
		known := false
		for _, n := range keys {
			known = known || n == k
		}
		ok = ok && known && len(v) == 1 && len(v[0]) <= maxQueryValue
	}
	if !ok {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	}
	return q, ok
}

// decodePluginBody reads one JSON object of at most limit bytes with the
// struct's members only.
func decodePluginBody(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, e := dec.Token(); !errors.Is(e, io.EOF) {
			err = errors.New("trailing data")
		}
	}
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, r, http.StatusRequestEntityTooLarge, apiError{Code: "request_too_large", Message: "The request is too large.", Recovery: "Send a smaller request."})
		return false
	}
	writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	return false
}
