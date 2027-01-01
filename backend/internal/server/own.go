package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
	"github.com/swingstate/oarfish/backend/internal/ownsvc"
)

// Own containers and the sign-ins at registries (ADR 0023 D, E):
//
//	POST /api/v1/apps/own/folders        {drive, path}: what can be chosen there
//	POST /api/v1/apps/own/plan           the description; answers a plan
//	POST /api/v1/apps/own/settings       {name}: the description without values
//	POST /api/v1/apps/own/create         {plan}: followed with GET /api/v1/plugins/operation
//	GET  /api/v1/apps/registries         registry and user of each sign-in
//	POST /api/v1/apps/registries         {registry, user, token}
//	POST /api/v1/apps/registries/remove  {id}
//
// Every POST needs the administration mode. A value and a token are in no
// record, no answer and no error.

const (
	ownPluginID = "containers"
	ownMaxBody  = 160 << 10
)

// Own is what these routes need.
type Own struct {
	Asker interface {
		Ask(ctx context.Context, op string, input []byte, grant, cid string) ownsvc.Answer
	}
	Broker brokerclient.OwnAPI
}

// WithOwn adds the routes; without it they answer 503.
func WithOwn(o *Own) Option { return func(c *config) { c.own = o } }

// ready answers the grant when the plugin has the capability and the
// administration mode is open.
func (a *pluginsAPI) ownReady(w http.ResponseWriter, r *http.Request, s *auth.Session, capability string) (string, bool) {
	_, granted, ok := a.containerSource(w, r, ownPluginID)
	if !ok {
		return "", false
	}
	if a.cfg.own == nil {
		writeError(w, r, http.StatusServiceUnavailable, errPluginsUnavailable)
		return "", false
	}
	pa := authAPI{cfg: a.cfg}
	grant, ok := pa.grant(w, r, s)
	if !ok {
		return "", false
	}
	if !slices.Contains(granted, capability) {
		ownRefused(w, r, brokerclient.CodeCapabilityNotGranted)
		return "", false
	}
	return grant, true
}

func ownRefused(w http.ResponseWriter, r *http.Request, code brokerclient.Code) {
	switch code {
	case brokerclient.CodeBadRequest:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	case brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.CodeUnavailable:
		writeError(w, r, http.StatusServiceUnavailable, errPluginsUnavailable)
	case brokerclient.CodeRateLimited:
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: string(code), Message: "Too many requests.", Recovery: "Wait a moment and try again."})
	default:
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "Nothing was changed.", Recovery: "Check the entries and try again."})
	}
}

func (a *pluginsAPI) ownRecord(s *auth.Session, cid string, action audit.Action, code brokerclient.Code) {
	if a.cfg.audit == nil {
		return
	}
	if code != brokerclient.CodeSuccess {
		action = audit.ContainerFailed
	}
	a.cfg.audit.Record(audit.Event{User: s.Username, Action: action, Target: audit.PluginTarget(ownPluginID), Result: audit.PackageResult(string(code)), CorrelationID: cid})
}

func (a *pluginsAPI) ask(w http.ResponseWriter, r *http.Request, op string, input []byte, grant string) ownsvc.Answer {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(3 * time.Minute))
	// The worker goes on when the page is closed; its end is waited for.
	return a.cfg.own.Asker.Ask(context.WithoutCancel(r.Context()), op, input, grant, correlationID(r))
}

func (a *pluginsAPI) ownFolders(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Drive string `json:"drive"`
		Path  string `json:"path"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	grant, ok := a.ownReady(w, r, s, "container.create")
	if !ok {
		return
	}
	in, err := json.Marshal(body)
	if err != nil {
		ownRefused(w, r, brokerclient.CodeInternal)
		return
	}
	got := a.ask(w, r, brokerclient.OwnFolders, in, grant)
	if got.Code != brokerclient.CodeSuccess {
		ownRefused(w, r, got.Code)
		return
	}
	if got.Names == nil {
		got.Names = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "names": got.Names, "more": got.More})
}

// ownSettings reads the description of one container to change it.
func (a *pluginsAPI) ownSettings(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Name string `json:"name"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	if !owncontainer.ValidName(body.Name) {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	grant, ok := a.ownReady(w, r, s, "container.create")
	if !ok {
		return
	}
	in, err := json.Marshal(body)
	if err != nil {
		ownRefused(w, r, brokerclient.CodeInternal)
		return
	}
	got := a.ask(w, r, brokerclient.OwnSettings, in, grant)
	a.ownRecord(s, correlationID(r), audit.ContainerSettingsRead, got.Code)
	if got.Code != brokerclient.CodeSuccess {
		ownRefused(w, r, got.Code)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "spec": got.Spec})
}

// ownPlan completes the name of the image, checks the description and has it
// checked at the root side and at the registry.
func (a *pluginsAPI) ownPlan(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var raw json.RawMessage
	if !decodePluginBody(w, r, &raw, ownMaxBody) {
		return
	}
	defer clear(raw)
	grant, ok := a.ownReady(w, r, s, "container.create")
	if !ok {
		return
	}
	spec, err := owncontainer.Parse(raw)
	if err == nil {
		if full, ok := owncontainer.Reference(spec.Image); ok {
			spec.Image = full
		} else {
			writeError(w, r, http.StatusBadRequest, apiError{Code: "image_name_invalid", Message: "This is no name of an image.", Recovery: "Write it like nginx or ghcr.io/name/image:tag."})
			return
		}
		// A change keeps the log size the person chose.
		if spec.Change {
			if spec.MinFreeGB == 0 {
				spec.MinFreeGB = defaultMinFreeGB
			}
		} else if a.cfg.appPlace != nil {
			spec.LogMB, spec.MinFreeGB = a.cfg.appPlace.AppLimits()
		} else {
			spec.LogMB, spec.MinFreeGB = defaultLogMB, defaultMinFreeGB
		}
	}
	if err != nil || !spec.Valid() {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	var in bytes.Buffer
	enc := json.NewEncoder(&in)
	enc.SetEscapeHTML(false)
	if enc.Encode(spec) != nil {
		ownRefused(w, r, brokerclient.CodeInternal)
		return
	}
	defer clear(in.Bytes())
	got := a.ask(w, r, brokerclient.OwnPlan, in.Bytes(), grant)
	if got.Code != brokerclient.CodeSuccess {
		a.ownRecord(s, correlationID(r), audit.ContainerFailed, got.Code)
		ownRefused(w, r, got.Code)
		return
	}
	if got.Plan != nil {
		a.works.planned(got.Plan.ID, spec.Name, spec.Change)
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "plan": got.Plan})
}

func (a *pluginsAPI) ownCreate(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Plan string `json:"plan"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	if !isPreflight(body.Plan) {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	grant, ok := a.ownReady(w, r, s, "container.create")
	if !ok {
		return
	}
	cid := correlationID(r)
	ctx, cancel := context.WithTimeout(r.Context(), containersTimeout)
	defer cancel()
	code := a.cfg.own.Broker.OwnCreate(ctx, body.Plan, grant, cid)
	if code != brokerclient.CodeAccepted {
		a.ownRecord(s, cid, audit.ContainerFailed, code)
		ownRefused(w, r, code)
		return
	}
	a.works.begin(appWork{Operation: cid, Step: "create"}, "", body.Plan)
	done := audit.ContainerDeployed
	if a.works.changes(body.Plan) {
		done = audit.ContainerSettingsChanged
	}
	go a.followDeploy(s.Username, ownPluginID, cid, done)
	writeJSON(w, http.StatusOK, packageResponse{SchemaVersion: PluginsSchemaVersion, Code: string(code), Operation: cid})
}

func (a *pluginsAPI) registries(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	_, _, ok := a.containerSource(w, r, ownPluginID)
	if !ok {
		return
	}
	if a.cfg.own == nil {
		writeError(w, r, http.StatusServiceUnavailable, errPluginsUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), containersTimeout)
	defer cancel()
	list, code := a.cfg.own.Broker.RegistryList(ctx, correlationID(r))
	if code != brokerclient.CodeSuccess {
		ownRefused(w, r, code)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "registries": list})
}

func (a *pluginsAPI) registrySet(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Registry string `json:"registry"`
		User     string `json:"user"`
		Token    string `json:"token"`
	}
	if !decodePluginBody(w, r, &body, 16<<10) {
		return
	}
	if !owncontainer.ValidRegistry(body.Registry) || body.User == "" || body.Token == "" {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	grant, ok := a.ownReady(w, r, s, "registry.credentials")
	if !ok {
		return
	}
	in, err := json.Marshal(body)
	if err != nil {
		ownRefused(w, r, brokerclient.CodeInternal)
		return
	}
	defer clear(in)
	got := a.ask(w, r, brokerclient.RegistrySet, in, grant)
	a.ownRecord(s, correlationID(r), audit.RegistryAdded, got.Code)
	if got.Code != brokerclient.CodeSuccess {
		ownRefused(w, r, got.Code)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion})
}

func (a *pluginsAPI) registryRemove(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID string `json:"id"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	if !brokerclient.ValidRegistryID(body.ID) {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	grant, ok := a.ownReady(w, r, s, "registry.credentials")
	if !ok {
		return
	}
	cid := correlationID(r)
	ctx, cancel := context.WithTimeout(r.Context(), containersTimeout)
	defer cancel()
	code := a.cfg.own.Broker.RegistryRemove(ctx, body.ID, grant, cid)
	a.ownRecord(s, cid, audit.RegistryRemoved, code)
	if code != brokerclient.CodeSuccess {
		ownRefused(w, r, code)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion})
}
