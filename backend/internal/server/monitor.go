package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/metrics"
	"github.com/swingstate/oarfish/backend/internal/monitor"
)

// MonitorSource is what the routes of /api/v1/monitor need. *monitor.Service
// implements it.
type MonitorSource interface {
	Page() monitor.PageData
	History() monitor.HistoryData
	SetHistory(ctx context.Context, on bool) error
	SetSettings(ctx context.Context, settings []monitor.JobSetting) error
	SetLimits(ctx context.Context, limits metrics.Thresholds) error
	SetPlace(ctx context.Context, place monitor.Place, grant string) error
	RunNow(ctx context.Context, id monitor.JobID) error
}

// WithMonitor enables the routes of /api/v1/monitor (ADR 0031 M5).
func WithMonitor(m MonitorSource) Option { return func(c *config) { c.monitor = m } }

// WithMonitorActive says whether the plugin Überwachung is switched on
// (ADR 0031 M1). Without it the plugin counts as off.
func WithMonitorActive(active func(ctx context.Context) bool) Option {
	return func(c *config) { c.monitorActive = active }
}

// WithMonitorSync sets the call that brings the scheduler to the state of the
// plugin after a change of it (activation, deactivation, removal).
func WithMonitorSync(sync func(ctx context.Context)) Option {
	return func(c *config) { c.monitorSync = sync }
}

// pluginMonitor is the plugin that switches the page and the scheduler on.
const pluginMonitor = "monitor"

var errMonitorOff = apiError{Code: "plugin_inactive", Message: "Monitoring is switched off.", Recovery: "Switch on the plugin Monitoring."}

func (a *authAPI) monitorOn(ctx context.Context) bool {
	return a.cfg.monitorActive != nil && a.cfg.monitorActive(ctx)
}

// whileMonitorOn is the lock of the service in front of every route of the
// page (ADR 0031 M5), as whileFilesOn is for Files: it answers before a body
// is read or a job starts.
func (a *authAPI) whileMonitorOn(h func(http.ResponseWriter, *http.Request, *auth.Session)) func(http.ResponseWriter, *http.Request, *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, s *auth.Session) {
		if !a.monitorOn(r.Context()) {
			writeError(w, r, http.StatusConflict, errMonitorOff)
			return
		}
		h(w, r, s)
	}
}

type monitorAPI struct {
	authAPI
	m MonitorSource
}

// get answers the data of the page (ORB-MON-008).
func (a *monitorAPI) get(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.m == nil {
		writeError(w, r, http.StatusServiceUnavailable, errMonitorOff)
		return
	}
	writeJSON(w, http.StatusOK, a.m.Page())
}

// check is "Jetzt prüfen" (ORB-MON-008): it runs exactly this job now. The
// route is rate limited per job (minManualGap of the service); a run in
// progress answers busy.
func (a *monitorAPI) check(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.m == nil {
		writeError(w, r, http.StatusServiceUnavailable, errMonitorOff)
		return
	}
	var body struct {
		Job monitor.JobID `json:"job"`
	}
	if !decodePluginBody(w, r, &body, 128) {
		return
	}
	err := a.m.RunNow(r.Context(), body.Job)
	var rl *monitor.RateLimited
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": monitor.PageSchemaVersion, "code": "success"})
	case errors.As(err, &rl):
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "This check ran too recently.",
			Recovery: "Wait a moment and try again.", RetryAfterSeconds: retryAfter(w, time.Duration(rl.Wait)*time.Second)})
	case errors.Is(err, monitor.ErrBusy):
		writeError(w, r, http.StatusConflict, apiError{Code: "busy", Message: "A check is running.", Recovery: "Wait for it to end and try again."})
	case errors.Is(err, monitor.ErrJobOff):
		writeError(w, r, http.StatusConflict, apiError{Code: "job_off", Message: "This check is switched off.", Recovery: "Switch it on in the settings of the page."})
	case errors.Is(err, monitor.ErrUnknownJob):
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	case errors.Is(err, monitor.ErrPluginOff):
		writeError(w, r, http.StatusConflict, errMonitorOff)
	default:
		writeError(w, r, http.StatusInternalServerError, apiError{Code: "internal", Message: "The check could not be run.", Recovery: "Try again."})
	}
}

// setSettings applies the settings of the dialog: on/off per job and an
// interval from the closed list. Changing them needs the administration mode,
// as the setting of Files does; the change is recorded.
// history answers the data of the charts (ORB-MON-017).
func (a *monitorAPI) history(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.m == nil {
		writeError(w, r, http.StatusServiceUnavailable, errMonitorOff)
		return
	}
	writeJSON(w, http.StatusOK, a.m.History())
}

func (a *monitorAPI) setSettings(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.m == nil {
		writeError(w, r, http.StatusServiceUnavailable, errMonitorOff)
		return
	}
	var body struct {
		Jobs []monitor.JobSetting `json:"jobs"`
		// History: the switch of the recording; absent leaves it.
		History *bool `json:"history"`
		// Limits: the warning limits; absent leaves them.
		Limits *metrics.Thresholds `json:"limits"`
		// Place: where the history is kept; absent leaves it.
		Place *monitor.Place `json:"place"`
	}
	if !decodePluginBody(w, r, &body, 4<<10) {
		return
	}
	if len(body.Jobs) == 0 && body.History == nil && body.Limits == nil && body.Place == nil || body.Place != nil && !body.Place.Valid() || body.Limits != nil && !body.Limits.Valid() || len(body.Jobs) > len(monitor.JobIDs()) {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	record := func(result audit.Result) {
		a.record(r, s.Username, audit.SettingChanged, audit.TargetMonitor, result)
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
	// The place first: when it is refused, nothing else changes.
	var err error
	if body.Place != nil {
		err = a.m.SetPlace(r.Context(), *body.Place, grant)
	}
	if err == nil {
		err = a.m.SetSettings(r.Context(), body.Jobs)
	}
	if err == nil && body.History != nil {
		err = a.m.SetHistory(r.Context(), *body.History)
	}
	if err == nil && body.Limits != nil {
		err = a.m.SetLimits(r.Context(), *body.Limits)
	}
	switch {
	case err == nil:
		record(audit.Success)
		writeJSON(w, http.StatusOK, a.m.Page())
	case errors.Is(err, monitor.ErrUnknownJob), errors.Is(err, monitor.ErrIntervalNotOffered):
		record(audit.Failed)
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	case errors.Is(err, monitor.ErrPlaceUnusable):
		record(audit.Failed)
		writeError(w, r, http.StatusConflict, apiError{Code: "place_unusable", Message: "The drive cannot be used.", Recovery: "Choose another drive."})
	case errors.Is(err, monitor.ErrPlaceTaken):
		record(audit.Failed)
		writeError(w, r, http.StatusConflict, apiError{Code: "place_taken", Message: "This folder is already in use.", Recovery: "Choose another folder name."})
	case errors.Is(err, monitor.ErrPluginOff):
		record(audit.Failed)
		writeError(w, r, http.StatusConflict, errMonitorOff)
	default:
		record(audit.Failed)
		writeError(w, r, http.StatusInternalServerError, apiError{Code: "internal", Message: "The setting could not be saved.", Recovery: "Try again."})
	}
}
