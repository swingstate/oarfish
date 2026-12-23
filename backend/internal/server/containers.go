package server

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// The containers of the engine Podman (ADR 0019 C4, C5):
//
//	GET  /api/v1/plugins/containers?id=          the list
//	POST /api/v1/plugins/containers {id, container, step}  start, stop, restart
//
// The core asks, the broker decides again. A step needs the administration mode
// and is audited. The plugin takes no part.

const containersTimeout = 60 * time.Second

// Containers is what these routes need; *hostobject.Source implements it.
type Containers interface {
	Containers(ctx context.Context, engine, cid string) (brokerclient.ContainerList, brokerclient.Code)
	ContainerStep(ctx context.Context, engine, step, id, grant, cid string) brokerclient.Code
}

type containersResponse struct {
	SchemaVersion int                      `json:"schema_version"`
	Rows          []brokerclient.Container `json:"rows"`
	More          bool                     `json:"more"`
	// Control: the person may start and stop what is listed.
	Control bool `json:"control"`
}

func (a *pluginsAPI) containerSource(w http.ResponseWriter, r *http.Request, id string) (Containers, []string, bool) {
	p, ref, ok := a.software(w, r, id)
	if !ok {
		return nil, nil, false
	}
	c, has := a.objects.(Containers)
	if !has || ref != host.RefPodman || !slices.Contains(p.Granted, "container.read") {
		writePluginError(w, r, pluginhost.ErrContribution)
		return nil, nil, false
	}
	return c, p.Granted, true
}

func (a *pluginsAPI) containers(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q, ok := query(w, r, "id")
	if !ok {
		return
	}
	src, granted, ok := a.containerSource(w, r, q.Get("id"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), containersTimeout)
	defer cancel()
	list, code := src.Containers(ctx, host.RefPodman, correlationID(r))
	if code != brokerclient.CodeSuccess {
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The containers cannot be read.", Recovery: "Reload the page in a moment."})
		return
	}
	writeJSON(w, http.StatusOK, containersResponse{SchemaVersion: PluginsSchemaVersion, Rows: list.Rows, More: list.More,
		Control: slices.Contains(granted, "container.control")})
}

var containerActions = map[string]audit.Action{"start": audit.ContainerStarted, "stop": audit.ContainerStopped, "restart": audit.ContainerRestarted}

func (a *pluginsAPI) containerStep(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID        string `json:"id"`
		Container string `json:"container"`
		Step      string `json:"step"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	src, granted, ok := a.containerSource(w, r, body.ID)
	if !ok {
		return
	}
	action, known := containerActions[body.Step]
	if !known || !brokerclient.ValidContainerID(body.Container) {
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
		e := audit.Event{User: s.Username, Action: action, Target: audit.PluginTarget(body.ID), Result: audit.PackageResult(string(code)), CorrelationID: cid}
		if code != brokerclient.CodeSuccess {
			e.Action = audit.ContainerFailed
		}
		a.cfg.audit.Record(e)
	}
	grant, open := a.cfg.admin.Grant(s)
	if !open || !slices.Contains(granted, "container.control") {
		code := brokerclient.CodeAdminRequired
		if open {
			code = brokerclient.CodeCapabilityNotGranted
		}
		record(code)
		if !open {
			writeError(w, r, http.StatusForbidden, errAdminRequired)
			return
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The container was not changed.", Recovery: "Allow the extension to control containers."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), containersTimeout)
	defer cancel()
	code := src.ContainerStep(ctx, host.RefPodman, body.Step, body.Container, grant, cid)
	record(code)
	if code != brokerclient.CodeSuccess {
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The container was not changed.", Recovery: "Reload the page; the state shown there is current."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion})
}
