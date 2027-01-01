package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/metrics"
	"github.com/swingstate/oarfish/backend/internal/monitor"
)

// fakeMonitor is a MonitorSource that answers fixed data and records the calls.
type fakeMonitor struct {
	page     monitor.PageData
	settings []monitor.JobSetting
	runJob   monitor.JobID
	runErr   error
	setErr   error
	place    monitor.Place
	grant    string
}

func (f *fakeMonitor) History() monitor.HistoryData { return monitor.HistoryData{SchemaVersion: 1} }

func (f *fakeMonitor) SetHistory(context.Context, bool) error { return nil }

func (f *fakeMonitor) Page() monitor.PageData { return f.page }

func (f *fakeMonitor) SetSettings(ctx context.Context, settings []monitor.JobSetting) error {
	f.settings = settings
	return f.setErr
}

func (f *fakeMonitor) SetLimits(context.Context, metrics.Thresholds) error { return nil }

func (f *fakeMonitor) RunNow(ctx context.Context, id monitor.JobID) error {
	f.runJob = id
	for _, known := range monitor.JobIDs() {
		if id == known {
			return f.runErr
		}
	}
	return monitor.ErrUnknownJob
}

func fakeMonitorPage() monitor.PageData {
	return monitor.PageData{SchemaVersion: 1, On: true, Jobs: []monitor.JobView{
		{ID: monitor.JobSensors, On: true, EveryMin: 5, Choices: []int{5, 15, 60}, Checks: []monitor.CheckView{{ID: monitor.CheckTemperature, State: "ok"}}},
	}}
}

// TestMonitorRoutesNeedThePlugin: while the plugin Überwachung is off, every
// route of its page is refused before the service is asked. The table of the
// routes is read, so that a new route cannot be forgotten (ADR 0031 M1, M5).
func TestMonitorRoutesNeedThePlugin(t *testing.T) {
	f := newAccessFixture(t, clock.System())
	m := &fakeMonitor{page: fakeMonitorPage()}
	on := false
	asked := 0
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("x")}},
		WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(&fakeAdmin{}), WithMonitor(m),
		WithMonitorActive(func(context.Context) bool { asked++; return on }))
	s := f.setupViaAPI()

	routes := 0
	for path, rt := range apiRoutes(config{}, &authAPI{}) {
		if !strings.HasPrefix(path, "/api/v1/monitor") {
			continue
		}
		for method, ep := range rt.endpoints {
			routes++
			q := req{method: method, path: path, session: &s}
			if stateChanging(method) {
				q.body = "{}"
			}
			_ = ep
			expect(t, f.do(q), http.StatusConflict, "plugin_inactive")
		}
	}
	if routes != 4 || asked < routes {
		t.Errorf("%d routes, asked %d times", routes, asked)
	}
	if m.runJob != "" || len(m.settings) != 0 {
		t.Error("the service was asked while the plugin is off")
	}
	// Without the question the plugin counts as off.
	f.handler = NewHandler(fstest.MapFS{}, WithAuth(f.auth.m), WithAudit(f.audit), WithMonitor(m))
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/monitor", session: &s}), http.StatusConflict, "plugin_inactive")
}

// TestMonitorPageAndCheck: the page answers its data, "Jetzt prüfen" runs
// exactly the named job and answers the rate limit with the wait, and the
// settings need the administration mode and are recorded.
func TestMonitorPageAndCheck(t *testing.T) {
	f := newAccessFixture(t, clock.System())
	m := &fakeMonitor{page: fakeMonitorPage()}
	on := true
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("x")}},
		WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(&fakeAdmin{closed: true}), WithMonitor(m),
		WithMonitorActive(func(context.Context) bool { return on }))
	s := f.setupViaAPI()

	// The page data.
	res := f.do(req{method: http.MethodGet, path: "/api/v1/monitor", session: &s})
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"sensors"`) {
		t.Fatalf("page: %d %s", res.Code, res.Body.String())
	}
	// A state-changing request without the CSRF token is refused.
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/monitor/check", session: &s, body: `{"job":"sensors"}`, noCSRF: true}), http.StatusForbidden, "csrf_failed")
	// "Jetzt prüfen" runs exactly this job.
	res = f.do(req{method: http.MethodPost, path: "/api/v1/monitor/check", session: &s, body: `{"job":"sensors"}`})
	if res.Code != http.StatusOK || m.runJob != monitor.JobSensors {
		t.Fatalf("check: %d %s, job %q", res.Code, res.Body.String(), m.runJob)
	}
	// An unknown job is a bad request.
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/monitor/check", session: &s, body: `{"job":"teleport"}`}), http.StatusBadRequest, "invalid_request")
	// The rate limit answers 429 with the wait in the header and the body.
	m.runErr = &monitor.RateLimited{Wait: 42}
	res = f.do(req{method: http.MethodPost, path: "/api/v1/monitor/check", session: &s, body: `{"job":"sensors"}`})
	if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") != "42" || !strings.Contains(res.Body.String(), `"retry_after_seconds":42`) {
		t.Errorf("rate limited: %d %q %s", res.Code, res.Header().Get("Retry-After"), res.Body.String())
	}
	m.runErr = nil
	// The settings need the administration mode.
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/monitor/settings", session: &s, body: `{"jobs":[{"id":"sensors","on":true,"every_min":15}]}`}), http.StatusForbidden, "admin_required")
	// With the administration mode open they are applied and recorded.
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("x")}},
		WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(&fakeAdmin{}), WithMonitor(m),
		WithMonitorActive(func(context.Context) bool { return on }))
	res = f.do(req{method: http.MethodPost, path: "/api/v1/monitor/settings", session: &s, body: `{"jobs":[{"id":"sensors","on":true,"every_min":15}]}`})
	if res.Code != http.StatusOK || len(m.settings) != 1 || m.settings[0].EveryMin != 15 {
		t.Fatalf("settings: %d %s, %+v", res.Code, res.Body.String(), m.settings)
	}
	// An interval outside the closed list is refused by the service.
	m.setErr = monitor.ErrIntervalNotOffered
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/monitor/settings", session: &s, body: `{"jobs":[{"id":"sensors","on":true,"every_min":7}]}`}), http.StatusBadRequest, "invalid_request")
	m.setErr = nil
}

func (m *fakeMonitor) SetPlace(_ context.Context, p monitor.Place, grant string) error {
	m.place, m.grant = p, grant
	return m.setErr
}
