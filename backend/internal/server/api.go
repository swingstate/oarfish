package server

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
)

// apiError is the typed error of the /api/v1 surface (Pflichtenheft 8.7): a
// user-readable message, a technical code, a recovery hint and the server's
// correlation ID of the request. RetryAfterSeconds is set on rate_limited only.
type apiError struct {
	Code              string `json:"code"`
	Message           string `json:"message"`
	Recovery          string `json:"recovery"`
	CorrelationID     string `json:"correlation_id"`
	RetryAfterSeconds int    `json:"retry_after_seconds,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, e apiError) {
	e.CorrelationID = correlationID(r)
	writeJSON(w, status, map[string]apiError{"error": e})
}

// access says who may call a route.
type access int

const (
	// needsSession: a valid session; state-changing methods also need the CSRF header.
	needsSession access = iota
	// public: no session (session status and login). Still refused in setup mode
	// unless setupOpen is set.
	public
)

// endpoint is one method of one route.
type endpoint struct {
	access access
	// setupOpen endpoints stay reachable while no account exists (session
	// status and setup); every other one answers setup_required (E5).
	setupOpen bool
	// activity: a request here counts as use of the session and moves its idle
	// deadline. The event stream and the session status do not (E2).
	activity bool
	// content: the body is the content of a file, not JSON. A form cannot
	// send this type either, and the token and the origin are checked.
	content bool
	handle  func(w http.ResponseWriter, r *http.Request, s *auth.Session)
}

type route struct {
	target    audit.Target
	endpoints map[string]endpoint
}

func (rt route) allow() string {
	methods := make([]string, 0, len(rt.endpoints))
	for m := range rt.endpoints {
		methods = append(methods, m)
	}
	sort.Strings(methods)
	return strings.Join(methods, ", ")
}

// stateChanging is every method except GET, HEAD and OPTIONS (E3).
func stateChanging(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// apiHandler serves /api/v1. Only the four account endpoints, the update routes, the
// service action and the power route accept a state-changing method; everything else is GET only and takes no body. Every
// route except session status, login and setup needs a session (D-C46).
func apiHandler(cfg config) http.Handler {
	a := &authAPI{cfg: cfg}
	routes := apiRoutes(cfg, a)
	return apiServe(a, cfg, routes)
}

// apiRoutes is the table of the routes; apiTarget names the same targets for a
// request that is refused before the table is looked at.
func apiRoutes(cfg config, a *authAPI) map[string]route {
	al := &appListAPI{l: cfg.appList}
	bo := &boardsAPI{b: cfg.boards}
	u := &updateAPI{authAPI: *a, svc: cfg.updater}
	sv := &servicesAPI{authAPI: *a, svc: cfg.services}
	pw := &powerAPI{authAPI: *a, p: cfg.power}
	ad := &adminAPI{authAPI: *a}
	st := &settingsAPI{authAPI: *a, c: cfg.settings}
	fi := &filesAPI{authAPI: *a, f: cfg.files}
	sto := &storageAPI{authAPI: *a, m: cfg.storage}
	mon := &monitorAPI{authAPI: *a, m: cfg.monitor}
	hu := &hardwareUserAPI{authAPI: *a, m: cfg.hardwareUser}
	ssh := &sshAccessAPI{authAPI: *a, m: cfg.sshAccess}
	nc := &networkConfigAPI{authAPI: *a, m: cfg.networkConfig}
	sha := &sharesAPI{authAPI: *a, m: cfg.shares}
	pl := &pluginsAPI{authAPI: *a, h: cfg.plugins, objects: cfg.objects}
	osu := &osAPI{authAPI: *a, b: cfg.os, newID: cfg.newOSID}
	bk := &backupAPI{authAPI: *a}
	return map[string]route{
		"/api/v1/session": {target: audit.TargetSession, endpoints: map[string]endpoint{
			http.MethodGet:    {access: public, setupOpen: true, handle: a.sessionStatus},
			http.MethodPost:   {access: public, handle: a.login},
			http.MethodDelete: {access: needsSession, activity: true, handle: a.logout},
		}},
		"/api/v1/session/mfa": {target: audit.TargetSession, endpoints: map[string]endpoint{
			http.MethodPost: {access: public, handle: a.loginCode},
		}},
		"/api/v1/account/mfa": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: a.mfaStatus},
		}},
		"/api/v1/account/mfa/setup": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.mfaSetup},
		}},
		"/api/v1/account/mfa/enable": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.mfaEnable},
		}},
		"/api/v1/account/mfa/disable": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.mfaDisable},
		}},
		"/api/v1/account/mfa/recovery": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.mfaRecovery},
		}},
		"/api/v1/account/mfa/trusted": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.mfaUntrust},
		}},
		"/api/v1/setup": {target: audit.TargetSetup, endpoints: map[string]endpoint{
			http.MethodPost: {access: public, setupOpen: true, handle: a.setup},
		}},
		"/api/v1/account/password": {target: audit.TargetPassword, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.changePassword},
		}},
		"/api/v1/account": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: a.account},
		}},
		"/api/v1/account/profile": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.changeProfile},
		}},
		"/api/v1/account/sessions": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.endSessions},
		}},
		"/api/v1/admin": {target: audit.TargetAdmin, endpoints: map[string]endpoint{
			http.MethodPost:   {access: needsSession, activity: true, handle: ad.open},
			http.MethodDelete: {access: needsSession, activity: true, handle: ad.close},
		}},
		"/api/v1/settings": {target: audit.TargetSettings, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, activity: true, handle: st.get},
			http.MethodPost: {access: needsSession, activity: true, handle: st.change},
		}},
		"/api/v1/settings/confirm": {target: audit.TargetSettings, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: st.confirm},
		}},
		"/api/v1/settings/notice": {target: audit.TargetSettings, endpoints: map[string]endpoint{
			http.MethodDelete: {access: needsSession, activity: true, handle: st.dismiss},
		}},
		"/api/v1/about": {target: audit.TargetAbout, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: handleAbout(cfg)},
		}},
		"/api/v1/device": {target: audit.TargetDevice, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
				if cfg.device == nil {
					writeError(w, r, http.StatusServiceUnavailable, apiError{
						Code:     "device_info_unavailable",
						Message:  "Device detection is not available in this build.",
						Recovery: "Restart Oarfish.",
					})
					return
				}
				handleDevice(w, cfg.device)
			}},
		}},
		"/api/v1/host": {target: audit.TargetHost, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: handleHost(cfg)},
		}},
		"/api/v1/metrics": {target: audit.TargetMetrics, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
				handleMetrics(w, r, cfg)
			}},
		}},
		"/api/v1/update": {target: audit.TargetUpdate, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: u.state},
		}},
		"/api/v1/update/notice": {target: audit.TargetUpdate, endpoints: map[string]endpoint{
			// A notice is not use of the session: it does not extend it (E2).
			http.MethodGet: {access: needsSession, handle: u.notice},
		}},
		"/api/v1/update/check": {target: audit.TargetUpdate, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: u.check},
		}},
		"/api/v1/update/apply": {target: audit.TargetUpdate, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: u.apply},
		}},
		"/api/v1/update/discard": {target: audit.TargetUpdate, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: u.discard},
		}},
		"/api/v1/update/channel": {target: audit.TargetUpdate, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: u.channel},
		}},
		"/api/v1/apps/check": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: al.check},
		}},
		"/api/v1/boards/check": {target: audit.TargetDevice, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: bo.check},
		}},
		"/api/v1/boards/upload": {target: audit.TargetDevice, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: bo.upload},
		}},
		"/api/v1/services": {target: audit.TargetServices, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: sv.list},
		}},
		// Polled while the Activity page is open: not use of the session.
		"/api/v1/services/usage": {target: audit.TargetServices, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, handle: handleUsage(cfg)},
		}},
		// Polled while the Hardware page is open: not use of the session.
		"/api/v1/processes": {target: audit.TargetServices, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, handle: handleProcesses(cfg)},
		}},
		// Polled while the tab Prozesse is open: not use of the session.
		"/api/v1/processes/all": {target: audit.TargetServices, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, handle: handleProcessList(cfg)},
		}},
		"/api/v1/journal": {target: audit.TargetServices, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: handleJournal(cfg)},
		}},
		"/api/v1/changes": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: handleChanges(cfg)},
		}},
		"/api/v1/services/action": {target: audit.TargetServices, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, activity: true, handle: sv.lastAction},
			http.MethodPost: {access: needsSession, activity: true, handle: sv.action},
		}},
		"/api/v1/power": {target: audit.TargetPower, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, activity: true, handle: pw.waiting},
			http.MethodPost: {access: needsSession, activity: true, handle: pw.request},
		}},
		"/api/v1/plugins": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: pl.list},
		}},
		"/api/v1/plugins/detail": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: pl.detail},
		}},
		"/api/v1/plugins/manage": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: pl.manage},
		}},
		"/api/v1/plugins/view": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: pl.view},
		}},
		"/api/v1/plugins/action": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: pl.action},
		}},
		"/api/v1/plugins/object": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: pl.object},
		}},
		"/api/v1/plugins/use": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: pl.use},
		}},
		"/api/v1/plugins/package": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: pl.packageStart},
		}},
		"/api/v1/plugins/containers": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, activity: true, handle: pl.containers},
			http.MethodPost: {access: needsSession, activity: true, handle: pl.containerStep},
		}},
		"/api/v1/apps/own/folders": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: pl.ownFolders},
		}},
		"/api/v1/apps/own/plan": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: pl.ownPlan},
		}},
		"/api/v1/apps/own/settings": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: pl.ownSettings},
		}},
		"/api/v1/apps/own/create": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: pl.ownCreate},
		}},
		"/api/v1/apps/registries": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, activity: true, handle: pl.registries},
			http.MethodPost: {access: needsSession, activity: true, handle: pl.registrySet},
		}},
		"/api/v1/apps/registries/remove": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: pl.registryRemove},
		}},
		"/api/v1/plugins/operation": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: false, handle: pl.operation},
		}},
		// The page asks while a login is open: that does not keep the session
		// alive.
		"/api/v1/plugins/control": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, activity: false, handle: pl.controlState},
			http.MethodPost: {access: needsSession, activity: true, handle: pl.control},
		}},
		// The card "Fernzugriff" of the page Netzwerk (contract 11.1).
		"/api/v1/plugins/connectivity": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: pl.connectivity},
		}},
		"/api/v1/storage": {target: audit.TargetStorage, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: sto.get},
		}},
		// The page of the plugin Überwachung (ADR 0031 M5, ORB-MON-008).
		"/api/v1/monitor": {target: audit.TargetMonitor, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: a.whileMonitorOn(mon.get)},
		}},
		"/api/v1/monitor/history": {target: audit.TargetMonitor, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: a.whileMonitorOn(mon.history)},
		}},
		"/api/v1/monitor/check": {target: audit.TargetMonitor, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileMonitorOn(mon.check)},
		}},
		"/api/v1/monitor/settings": {target: audit.TargetMonitor, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileMonitorOn(mon.setSettings)},
		}},
		"/api/v1/storage/health": {target: audit.TargetStorage, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: sto.healthOf},
		}},
		"/api/v1/storage/action": {target: audit.TargetStorage, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: sto.change},
		}},
		// The page asks again and again while a change runs: no use of the session.
		"/api/v1/storage/operation": {target: audit.TargetStorage, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, handle: sto.step},
		}},
		// The updates of the operating system (OSU1).
		"/api/v1/os": {target: audit.TargetOS, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: osu.get},
		}},
		"/api/v1/os/action": {target: audit.TargetOS, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: osu.change},
		}},
		// The page asks again and again while an update runs: no use of the session.
		"/api/v1/os/operation": {target: audit.TargetOS, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, handle: osu.step},
		}},
		// Files (ADR 0017 F-10): a path is in a body, never in an address.
		// The user of the hardware (ADR 0021): names and keys are in bodies only.
		"/api/v1/account/user": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, activity: true, handle: hu.get},
			http.MethodPost: {access: needsSession, activity: true, handle: hu.user},
		}},
		"/api/v1/account/keys": {target: audit.TargetAccount, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: hu.keys},
		}},
		// SSH access (ADR 0028 W7).
		"/api/v1/network/ssh": {target: audit.TargetDevice, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, handle: ssh.get},
			http.MethodPost: {access: needsSession, activity: true, handle: ssh.act},
		}},
		"/api/v1/network/config": {target: audit.TargetDevice, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, handle: nc.get},
			http.MethodPost: {access: needsSession, activity: true, handle: nc.act},
		}},
		"/api/v1/network/test": {target: audit.TargetDevice, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: nc.test},
		}},
		"/api/v1/backup": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: bk.create},
		}},
		"/api/v1/backup/inspect": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: bk.inspect},
		}},
		"/api/v1/backup/restore": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: bk.restore},
		}},
		"/api/v1/network/wifi": {target: audit.TargetDevice, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: wifiHandler(cfg)},
		}},
		"/api/v1/backup/state": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, handle: bk.state},
		}},
		"/api/v1/backup/notice": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: bk.notice},
		}},
		"/api/v1/backup/saved": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: bk.saved},
		}},
		"/api/v1/backup/previous": {target: audit.TargetPlugins, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: bk.previous},
		}},
		"/api/v1/shares": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: a.whileFilesOn(sha.get)},
		}},
		"/api/v1/shares/action": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileFilesOn(sha.change)},
		}},
		"/api/v1/files": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: fi.available},
		}},
		"/api/v1/files/settings": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodGet:  {access: needsSession, activity: true, handle: a.whileFilesOn(fi.settings)},
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileFilesOn(fi.setSettings)},
		}},
		"/api/v1/files/roots": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: a.whileFilesOn(fi.roots)},
		}},
		"/api/v1/files/list": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileFilesOn(fi.list)},
		}},
		"/api/v1/files/view": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileFilesOn(fi.view)},
		}},
		"/api/v1/files/download": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileFilesOn(fi.prepare)},
		}},
		"/api/v1/files/change": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileFilesOn(fi.change)},
			http.MethodGet:  {access: needsSession, handle: a.whileFilesOn(fi.changeState)},
		}},
		"/api/v1/files/change/cancel": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileFilesOn(fi.changeCancel)},
		}},
		"/api/v1/files/upload": {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodPost: {access: needsSession, activity: true, handle: a.whileFilesOn(fi.prepareUpload)},
		}},
		filesUploadPath: {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodPut: {access: needsSession, activity: true, content: true, handle: a.whileFilesOn(fi.upload)},
		}},
		filesDownloadPath: {target: audit.TargetFiles, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, activity: true, handle: a.whileFilesOn(fi.download)},
		}},
		"/api/v1/events": {target: audit.TargetEvents, endpoints: map[string]endpoint{
			http.MethodGet: {access: needsSession, handle: func(w http.ResponseWriter, r *http.Request, s *auth.Session) {
				handleEvents(w, r, cfg, s)
			}},
		}},
	}
}

func apiServe(a *authAPI, cfg config, routes map[string]route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasPrefix(path, filesDownloadPath) {
			path = filesDownloadPath // a route with a variable part, the ticket
		}
		if strings.HasPrefix(path, filesUploadPath) {
			path = filesUploadPath
		}
		rt, ok := routes[path]
		if !ok {
			writeError(w, r, http.StatusNotFound, apiError{
				Code:     "not_found",
				Message:  "This API endpoint does not exist.",
				Recovery: "Use GET /api/v1/session, GET /api/v1/device, GET /api/v1/metrics or GET /api/v1/events.",
			})
			return
		}
		ep, ok := rt.endpoints[r.Method]
		if !ok {
			w.Header().Set("Allow", rt.allow())
			writeError(w, r, http.StatusMethodNotAllowed, apiError{
				Code:     "method_not_allowed",
				Message:  "This endpoint does not accept this method.",
				Recovery: "Use " + rt.allow() + ".",
			})
			return
		}
		changing := stateChanging(r.Method)
		if changing {
			if !originAllowed(r) {
				a.reject(r, rt.target, audit.OriginRejected)
				writeError(w, r, http.StatusForbidden, apiError{
					Code:     "origin_rejected",
					Message:  "The request does not come from the Oarfish page.",
					Recovery: "Open Oarfish in the browser and use it there.",
				})
				return
			}
			if !jsonContentType(r) && !(ep.content && octetContentType(r)) {
				writeError(w, r, http.StatusUnsupportedMediaType, apiError{
					Code:     "unsupported_media_type",
					Message:  "This endpoint only accepts JSON.",
					Recovery: "Send Content-Type: application/json.",
				})
				return
			}
		} else if r.ContentLength > 0 || len(r.TransferEncoding) > 0 {
			writeError(w, r, http.StatusBadRequest, apiError{
				Code:     "request_body_not_allowed",
				Message:  "This endpoint does not take a request body.",
				Recovery: "Send the request without a body.",
			})
			return
		}
		m := cfg.auth
		if m == nil && ep.access == public {
			writeError(w, r, http.StatusServiceUnavailable, apiError{
				Code:     "auth_unavailable",
				Message:  "Sign-in is not available in this build.",
				Recovery: "Restart Oarfish.",
			})
			return
		}
		if m != nil && !ep.setupOpen && m.SetupRequired() {
			writeError(w, r, http.StatusUnauthorized, errSetupRequired)
			return
		}
		var sess *auth.Session
		if ep.access == needsSession {
			var ok bool
			if sess, ok = a.session(w, r, ep.activity); !ok {
				writeError(w, r, http.StatusUnauthorized, apiError{
					Code:     "unauthenticated",
					Message:  "You are not signed in, or the session has ended.",
					Recovery: "Sign in again.",
				})
				return
			}
			if changing && !csrfValid(r, sess) {
				a.reject(r, rt.target, audit.CSRFFailed)
				if strings.HasPrefix(r.URL.Path, "/api/v1/backup") {
					a.cfg.backup.failed("request", "csrf_failed")
				}
				writeError(w, r, http.StatusForbidden, apiError{
					Code:     "csrf_failed",
					Message:  "The request is missing its protection token.",
					Recovery: "Reload the page and try again.",
				})
				return
			}
		}
		ep.handle(w, r, sess)
	})
}

var errSetupRequired = apiError{
	Code:     "setup_required",
	Message:  "Oarfish has no administrator account yet.",
	Recovery: "Create the account on the setup page with the setup token from the device.",
}

// retryAfter writes the Retry-After header (whole seconds, rounded up) and
// returns the same number for the error body.
func retryAfter(w http.ResponseWriter, d time.Duration) int {
	s := int((d + time.Second - 1) / time.Second)
	if s < 1 {
		s = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(s))
	return s
}
