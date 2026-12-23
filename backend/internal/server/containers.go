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

// The containers of the engines (ADR 0019 C4, C5):
//
//	GET  /api/v1/plugins/containers?id=   the engines that are there, and their containers
//	POST /api/v1/plugins/containers {id, engine, step, container, preflight}
//
// step is start, stop or restart, or use: the confirmed use of a Docker that
// was there before Oarfish. The core asks, the broker decides again. Every POST
// needs the administration mode and is audited. The plugin takes no part.

const containersTimeout = 60 * time.Second

// Containers is what these routes need; *hostobject.Source implements it.
type Containers interface {
	Containers(ctx context.Context, engine, cid string) (brokerclient.ContainerList, brokerclient.Code)
	ContainerStep(ctx context.Context, engine, step, id, grant, cid string) brokerclient.Code
	ContainerUse(ctx context.Context, preflight, grant, cid string) brokerclient.Code
}

type engineContainers struct {
	Engine string `json:"engine"`
	// Usable is false for a Docker whose use is not confirmed; Preflight is
	// the id of what was seen, for the confirmation.
	Usable    bool                     `json:"usable"`
	Preflight string                   `json:"preflight,omitempty"`
	Rows      []brokerclient.Container `json:"rows"`
	More      bool                     `json:"more"`
	// Code says why the list could not be read.
	Code string `json:"code,omitempty"`
}

type containersResponse struct {
	SchemaVersion int                `json:"schema_version"`
	Engines       []engineContainers `json:"engines"`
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
	res := containersResponse{SchemaVersion: PluginsSchemaVersion, Engines: []engineContainers{}, Control: slices.Contains(granted, "container.control")}
	for _, engine := range brokerclient.ContainerEngines {
		o, ok := a.objects.Object(ctx, engine)
		if !ok {
			continue
		}
		e := engineContainers{Engine: engine, Rows: []brokerclient.Container{}}
		switch {
		case engine == host.RefPodman && o.State == host.HostManaged, engine == host.RefDocker && o.State == host.HostInUse:
			e.Usable = true
			list, code := src.Containers(ctx, engine, correlationID(r))
			if code != brokerclient.CodeSuccess {
				e.Code = string(code)
			} else {
				e.Rows, e.More = list.Rows, list.More
			}
		case engine == host.RefDocker && o.State == host.HostForeign:
			e.Preflight = o.Preflight
		default:
			continue
		}
		res.Engines = append(res.Engines, e)
	}
	writeJSON(w, http.StatusOK, res)
}

var containerActions = map[string]audit.Action{"start": audit.ContainerStarted, "stop": audit.ContainerStopped, "restart": audit.ContainerRestarted,
	"use": audit.HostUseConfirmed}

func (a *pluginsAPI) containerStep(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID        string `json:"id"`
		Engine    string `json:"engine"`
		Container string `json:"container"`
		Step      string `json:"step"`
		Preflight string `json:"preflight"`
	}
	if !decodePluginBody(w, r, &body, maxAuthBody) {
		return
	}
	src, granted, ok := a.containerSource(w, r, body.ID)
	if !ok {
		return
	}
	action, known := containerActions[body.Step]
	use := body.Step == "use"
	valid := known && slices.Contains(brokerclient.ContainerEngines, body.Engine)
	if use {
		valid = valid && body.Engine == host.RefDocker && body.Container == "" && isPreflight(body.Preflight)
	} else {
		valid = valid && body.Preflight == "" && brokerclient.ValidContainerID(body.Container)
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
		e := audit.Event{User: s.Username, Action: action, Target: audit.PluginTarget(body.ID), Result: audit.PackageResult(string(code)), CorrelationID: cid}
		switch {
		case use:
			e.Target, e.Result, e.Plugin = audit.HostTarget(string(host.ObjectKind), body.Engine), audit.PluginResult(string(code)), body.ID
		case code != brokerclient.CodeSuccess:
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
	var code brokerclient.Code
	if use {
		code = src.ContainerUse(ctx, body.Preflight, grant, cid)
	} else {
		code = src.ContainerStep(ctx, body.Engine, body.Step, body.Container, grant, cid)
	}
	record(code)
	if code != brokerclient.CodeSuccess {
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The container was not changed.", Recovery: "Reload the page; the state shown there is current."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion})
}
