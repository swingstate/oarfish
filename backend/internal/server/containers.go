package server

import (
	"context"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/containerview"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
	"github.com/swingstate/oarfish/backend/internal/sticks"
	"github.com/swingstate/oarfish/backend/internal/version"
)

// The containers of the engines (ADR 0019 C4, C5):
//
//	GET  /api/v1/plugins/containers?id=   the engines that are there, and their containers
//	GET  /api/v1/plugins/containers?id=&view=sizes   the room Podman's containers take (A16)
//	GET  /api/v1/plugins/containers?id=&view=images  the images Podman keeps (A18)
//	GET  /api/v1/plugins/containers?id=&view=sticks  the radio sticks plugged in (A26)
//	POST /api/v1/plugins/containers {id, engine, step, container, preflight, template, port, place, email, password, lines}
//
// The steps details and logs (A21) answer what one container is set up with
// and the end of what it wrote; both are content and audited.
//
// The step settings answers the settings of an app Oarfish set up (A30), a
// secret without its value; settings_set changes them and is followed like
// deploy.
//
// step is start, stop or restart, or use: the confirmed use of a Docker that
// was there before Oarfish, or deploy: a new app from a template, answered
// with the operation GET /api/v1/plugins/operation follows, or remove: an app
// Oarfish set up, or image_remove: an image nothing uses, or update: the version of the app list for such an app, followed
// like deploy, or place: where the data of new apps goes. The core asks, the broker decides again. Every POST
// needs the administration mode and is audited. The plugin takes no part.

const containersTimeout = 60 * time.Second

// Containers is what these routes need; *hostobject.Source implements it.
type Containers interface {
	Containers(ctx context.Context, engine, cid string) (brokerclient.ContainerList, brokerclient.Code)
	ContainerSizes(ctx context.Context, cid string) ([]brokerclient.ContainerSize, brokerclient.Code)
	ContainerImages(ctx context.Context, cid string) ([]brokerclient.ContainerImage, brokerclient.Code)
	ContainerImageRemove(ctx context.Context, id, grant, cid string) brokerclient.Code
	ContainerStep(ctx context.Context, engine, step, id, grant, cid string) brokerclient.Code
	ContainerUse(ctx context.Context, preflight, grant, cid string) brokerclient.Code
	ContainerDeploy(ctx context.Context, choice brokerclient.Deploy, grant, cid string) brokerclient.Code
	ContainerRemove(ctx context.Context, id, grant, cid string) brokerclient.Code
	ContainerSettings(ctx context.Context, id, grant, cid string) (*appsettings.View, brokerclient.Code)
	ContainerSettingsSet(ctx context.Context, id string, s appsettings.Settings, grant, cid string) brokerclient.Code
	ContainerUpdate(ctx context.Context, step, id, grant, cid string) brokerclient.Code
	ContainerAutoSet(ctx context.Context, id string, on bool, grant, cid string) brokerclient.Code
	ContainerInspect(ctx context.Context, engine, id, grant, cid string) (*containerview.Details, brokerclient.Code)
	ContainerLogs(ctx context.Context, engine, id string, lines int, grant, cid string) (*containerview.Log, brokerclient.Code)
}

// The limits of a new app while there is no setting for them (ADR 0019 A1).
const (
	defaultLogMB = 5
	// maxSettingsBody holds the variables of one app.
	maxSettingsBody  = 6 << 10
	defaultMinFreeGB = 2
)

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
	// Deploy: apps may be added and removed.
	Deploy bool `json:"deploy"`
	// Create: own containers; Registries: sign-ins (ADR 0023 D, E).
	Create     bool `json:"create"`
	Registries bool `json:"registries"`
	// Place is where the data of new apps goes, "" the system card; nil
	// while nothing is chosen.
	Place *string `json:"place"`
	// Limits of apps added from now on.
	Limits appLimits `json:"limits"`
	// Work is the last work on an app while it runs or after it failed.
	Work *appWork `json:"work,omitempty"`
	// Verified: the marks of the app list that hold here.
	Verified *verifiedApps `json:"verified,omitempty"`
	// ListChecked is when the app list was last checked with success;
	// CheckDue asks the page to check it now (ADR 0023 A3).
	ListChecked string `json:"list_checked_at,omitempty"`
	CheckDue    bool   `json:"list_check_due,omitempty"`
	// Auto: automatic updates can be switched on (the plugin monitor is on).
	Auto bool `json:"auto,omitempty"`
}

type appLimits struct {
	LogMB     int `json:"log_mb"`
	MinFreeGB int `json:"min_free_gb"`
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
	q, ok := query(w, r, "id", "view")
	if !ok {
		return
	}
	if q.Has("view") && q.Get("view") != "sizes" && q.Get("view") != "images" && q.Get("view") != "sticks" {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	src, granted, ok := a.containerSource(w, r, q.Get("id"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), containersTimeout)
	defer cancel()
	if q.Get("view") == "sticks" {
		// Read from sysfs by the service itself; no right is needed.
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "sticks": sticks.List("/")})
		return
	}
	if q.Get("view") == "images" {
		images, code := src.ContainerImages(ctx, correlationID(r))
		if code != brokerclient.CodeSuccess {
			writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The images could not be read.", Recovery: "Reload the page later."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "images": images})
		return
	}
	if q.Has("view") {
		sizes, code := src.ContainerSizes(ctx, correlationID(r))
		if code != brokerclient.CodeSuccess {
			writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The sizes could not be read.", Recovery: "Reload the page later."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion, "sizes": sizes})
		return
	}
	res := containersResponse{SchemaVersion: PluginsSchemaVersion, Engines: []engineContainers{}, Control: slices.Contains(granted, "container.control"), Deploy: slices.Contains(granted, "container.deploy"),
		Create: a.cfg.own != nil && slices.Contains(granted, "container.create"), Registries: a.cfg.own != nil && slices.Contains(granted, "registry.credentials")}
	res.Limits = appLimits{defaultLogMB, defaultMinFreeGB}
	if a.cfg.appPlace != nil {
		res.Limits.LogMB, res.Limits.MinFreeGB = a.cfg.appPlace.AppLimits()
		if place, chosen := a.cfg.appPlace.AppPlace(); chosen {
			res.Place = &place
		}
	}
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
				if engine == host.RefPodman {
					a.works.listed(list.Rows)
					if a.cfg.appFront != nil && !list.More {
						a.cfg.appFront.Set(httpsPorts(list.Rows))
					}
					res.Verified = verifiedHere(a.cfg.device, version.Version, list.Marks)
				}
			}
		case engine == host.RefDocker && o.State == host.HostForeign:
			e.Preflight = o.Preflight
		default:
			continue
		}
		res.Engines = append(res.Engines, e)
	}
	res.Work = a.works.current()
	res.Auto = res.Deploy && a.cfg.monitorActive != nil && a.cfg.monitorActive(ctx)
	if l := a.cfg.appList; l != nil && res.Deploy {
		res.ListChecked = l.checked()
		// Only with the update notice on does Oarfish look by itself.
		res.CheckDue = a.cfg.settings != nil && a.cfg.settings.State().UpdateNotice && l.due()
	}
	writeJSON(w, http.StatusOK, res)
}

var containerActions = map[string]audit.Action{"start": audit.ContainerStarted, "stop": audit.ContainerStopped, "restart": audit.ContainerRestarted,
	"use": audit.HostUseConfirmed, "deploy": audit.ContainerDeployed, "remove": audit.ContainerRemoved, "update": audit.ContainerUpdated,
	"update_back": audit.ContainerUpdateUndone, "update_forget": audit.ContainerPreviousDeleted, "remove_data": audit.ContainerDataRemoved,
	"auto_on": audit.ContainerAutoOn, "auto_off": audit.ContainerAutoOff,
	"settings": audit.ContainerSettingsRead, "settings_set": audit.ContainerSettingsChanged,
	"details": audit.ContainerInspected, "logs": audit.ContainerLogRead,
	"place": audit.ContainerPlaceSet, "limits": audit.ContainerLimitsSet, "image_remove": audit.ContainerImageRemoved}

func (a *pluginsAPI) containerStep(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID        string `json:"id"`
		Engine    string `json:"engine"`
		Container string `json:"container"`
		Image     string `json:"image"`
		Step      string `json:"step"`
		Preflight string `json:"preflight"`
		Template  string `json:"template"`
		Port      int    `json:"port"`
		Place     string `json:"place"`
		Email     string `json:"email"`
		Password  string `json:"password"`
		User      string `json:"user"`
		Stick     string `json:"stick"`
		LogMB     int    `json:"log_mb"`
		MinFreeGB int    `json:"min_free_gb"`
		Lines     int    `json:"lines"`
		// Memory and Env: settings_set only, with port and log_mb.
		Memory int               `json:"memory"`
		Env    []appsettings.Var `json:"env"`
		Host   string            `json:"host"`
		// Folders: settings_set only; without it they stay as they are.
		Folders *[]owncontainer.Folder `json:"folders"`
	}
	if !decodePluginBody(w, r, &body, maxSettingsBody) {
		return
	}
	src, granted, ok := a.containerSource(w, r, body.ID)
	if !ok {
		return
	}
	action, known := containerActions[body.Step]
	use := body.Step == "use"
	valid := known && slices.Contains(brokerclient.ContainerEngines, body.Engine)
	deploy := body.Step == "deploy"
	updating := body.Step == "update" || body.Step == "update_back" || body.Step == "update_forget" || body.Step == "remove_data"
	auto := body.Step == "auto_on" || body.Step == "auto_off"
	choice := brokerclient.Deploy{Template: body.Template, Port: body.Port, LogMB: defaultLogMB, MinFreeGB: defaultMinFreeGB,
		Email: body.Email, Password: body.Password, User: body.User, Stick: body.Stick}
	// Safebucket's page talks to its store directly: both are set up for the
	// address this request came to.
	if deploy && body.Template == "safebucket" {
		choice.Host = hostName(r.Host)
	}
	setting := body.Step == "settings_set"
	settings := appsettings.Settings{Port: body.Port, Memory: body.Memory, LogMB: body.LogMB, Env: body.Env, Host: body.Host, Folders: body.Folders}
	if !setting {
		valid = valid && body.Memory == 0 && body.Env == nil && body.Host == "" && body.Folders == nil
	}
	if !deploy {
		valid = valid && body.Template == "" && (body.Port == 0 || setting) && body.Email == "" && body.Password == "" && body.User == "" && body.Stick == ""
	}
	placing, limiting := body.Step == "place", body.Step == "limits"
	if !limiting {
		valid = valid && (body.LogMB == 0 || setting) && body.MinFreeGB == 0
	}
	if !placing {
		valid = valid && body.Place == ""
	}
	reading := body.Step == "details" || body.Step == "logs" || body.Step == "settings"
	if body.Step == "logs" {
		valid = valid && slices.Contains(containerview.LineCounts, body.Lines)
	} else {
		valid = valid && body.Lines == 0
	}
	imaging := body.Step == "image_remove"
	if !imaging {
		valid = valid && body.Image == ""
	}
	switch {
	case imaging:
		valid = valid && body.Engine == host.RefPodman && body.Container == "" && body.Preflight == "" && brokerclient.ValidContainerID(body.Image)
	case use:
		valid = valid && body.Engine == host.RefDocker && body.Container == "" && isPreflight(body.Preflight)
	case deploy:
		valid = valid && body.Engine == host.RefPodman && body.Container == "" && body.Preflight == "" && choice.Valid()
	case placing:
		valid = valid && body.Engine == host.RefPodman && body.Container == "" && body.Preflight == "" && a.cfg.appPlace != nil &&
			(body.Place == "" || brokerclient.ValidPlace(body.Place))
	case limiting:
		valid = valid && body.Engine == host.RefPodman && body.Container == "" && body.Preflight == "" && a.cfg.appPlace != nil &&
			validLimits(body.LogMB, body.MinFreeGB)
	default:
		valid = valid && body.Preflight == "" && brokerclient.ValidContainerID(body.Container) && (!setting || settings.Valid())
		if body.Step == "remove" || updating || auto || setting || body.Step == "settings" {
			valid = valid && body.Engine == host.RefPodman
		}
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
		case code != brokerclient.CodeSuccess && !placing && !limiting && !reading:
			e.Action = audit.ContainerFailed
		}
		a.cfg.audit.Record(e)
	}
	needed := "container.control"
	if reading {
		needed = "container.read"
	}
	if body.Step == "settings" || setting || deploy || placing || limiting || imaging || body.Step == "remove" || updating || auto {
		needed = "container.deploy"
	}
	grant, open := a.cfg.admin.Grant(s)
	// An existing folder is given with the right that gives it to an own container.
	if !open || !slices.Contains(granted, needed) || body.Folders != nil && !slices.Contains(granted, "container.create") {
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
	if placing {
		if err := a.cfg.appPlace.SetAppPlace(body.Place); err != nil {
			record(brokerclient.CodeUnavailable)
			writeError(w, r, http.StatusConflict, apiError{Code: "place_not_saved", Message: "The choice was not saved.", Recovery: "Try again."})
			return
		}
		record(brokerclient.CodeSuccess)
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion})
		return
	}
	if limiting {
		if err := a.cfg.appPlace.SetAppLimits(body.LogMB, body.MinFreeGB); err != nil {
			record(brokerclient.CodeUnavailable)
			writeError(w, r, http.StatusConflict, apiError{Code: "place_not_saved", Message: "The choice was not saved.", Recovery: "Try again."})
			return
		}
		record(brokerclient.CodeSuccess)
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion})
		return
	}
	if deploy {
		if a.cfg.appPlace != nil {
			choice.LogMB, choice.MinFreeGB = a.cfg.appPlace.AppLimits()
		}
		chosen := false
		if a.cfg.appPlace != nil {
			choice.Place, chosen = a.cfg.appPlace.AppPlace()
		}
		// A port kept for an app that is gone is free for the new one.
		if a.cfg.appFront != nil {
			a.cfg.appFront.Release(choice.Port)
		}
		if !chosen {
			writeError(w, r, http.StatusConflict, apiError{Code: "place_not_chosen", Message: "No place for the data of apps is chosen.", Recovery: "Choose one on the page Apps."})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), containersTimeout)
	defer cancel()
	var code brokerclient.Code
	if reading {
		var details *containerview.Details
		var log *containerview.Log
		var view *appsettings.View
		if body.Step == "settings" {
			view, code = src.ContainerSettings(ctx, body.Container, grant, cid)
		} else if body.Step == "details" {
			details, code = src.ContainerInspect(ctx, body.Engine, body.Container, grant, cid)
		} else {
			log, code = src.ContainerLogs(ctx, body.Engine, body.Container, body.Lines, grant, cid)
		}
		record(code)
		if code != brokerclient.CodeSuccess {
			writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The container could not be read.", Recovery: "Reload the page; the state shown there is current."})
			return
		}
		writeJSON(w, http.StatusOK, struct {
			SchemaVersion int                    `json:"schema_version"`
			Details       *containerview.Details `json:"details,omitempty"`
			Log           *containerview.Log     `json:"log,omitempty"`
			Settings      *appsettings.View      `json:"settings,omitempty"`
		}{PluginsSchemaVersion, details, log, view})
		return
	}
	switch {
	case use:
		code = src.ContainerUse(ctx, body.Preflight, grant, cid)
	case deploy:
		if code = src.ContainerDeploy(ctx, choice, grant, cid); code == brokerclient.CodeAccepted {
			a.works.begin(appWork{Operation: cid, Step: body.Step, App: body.Template}, "", "")
			// Recorded when it ends.
			go a.followDeploy(s.Username, body.ID, cid, audit.ContainerDeployed)
			writeJSON(w, http.StatusOK, packageResponse{SchemaVersion: PluginsSchemaVersion, Code: string(code), Operation: cid})
			return
		}
	case setting:
		// A port kept for an app that is gone is free for this one.
		if a.cfg.appFront != nil {
			a.cfg.appFront.Release(settings.Port)
		}
		if code = src.ContainerSettingsSet(ctx, body.Container, settings, grant, cid); code == brokerclient.CodeAccepted {
			a.works.begin(appWork{Operation: cid, Step: body.Step}, body.Container, "")
			go a.followDeploy(s.Username, body.ID, cid, action)
			writeJSON(w, http.StatusOK, packageResponse{SchemaVersion: PluginsSchemaVersion, Code: string(code), Operation: cid})
			return
		}
	case updating:
		if code = src.ContainerUpdate(ctx, body.Step, body.Container, grant, cid); code == brokerclient.CodeAccepted {
			a.works.begin(appWork{Operation: cid, Step: body.Step}, body.Container, "")
			go a.followDeploy(s.Username, body.ID, cid, action)
			writeJSON(w, http.StatusOK, packageResponse{SchemaVersion: PluginsSchemaVersion, Code: string(code), Operation: cid})
			return
		}
	case imaging:
		code = src.ContainerImageRemove(ctx, body.Image, grant, cid)
	case auto:
		if code = src.ContainerAutoSet(ctx, body.Container, body.Step == "auto_on", grant, cid); code == brokerclient.CodeSuccess {
			a.cfg.backup.AppsChanged()
		}
	case body.Step == "remove":
		code = src.ContainerRemove(ctx, body.Container, grant, cid)
	default:
		code = src.ContainerStep(ctx, body.Engine, body.Step, body.Container, grant, cid)
	}
	record(code)
	if code != brokerclient.CodeSuccess {
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The container was not changed.", Recovery: "Reload the page; the state shown there is current."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": PluginsSchemaVersion})
}

// followDeploy asks for the end of a deploy and records it. It exists only
// while the deploy runs, and ends with the service.
func (a *pluginsAPI) followDeploy(user, plugin, cid string, done audit.Action) {
	poll := a.cfg.operationPoll
	if poll <= 0 {
		poll = operationPoll
	}
	record := func(code brokerclient.Code) {
		a.works.end(cid, code)
		if code == brokerclient.CodeSuccess && done == audit.ContainerSettingsChanged {
			a.cfg.backup.AppsChanged()
		}
		if a.cfg.audit == nil {
			return
		}
		e := audit.Event{User: user, Action: audit.ContainerFailed, Target: audit.PluginTarget(plugin), Result: audit.PackageResult(string(code)), CorrelationID: cid}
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
			record(brokerclient.CodeTimeout)
			return
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), hostDeadline)
		o, code := a.objects.Operation(ctx, host.RefPodman, cid, cid)
		cancel()
		switch {
		case code == brokerclient.CodeSuccess && o.Done:
			record(o.Result)
			return
		case code == brokerclient.CodeSuccess || code == brokerclient.CodeUnavailable:
		default:
			record(code)
			return
		}
	}
}

// hostName is the name or address of a Host header without its port.
func hostName(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}
