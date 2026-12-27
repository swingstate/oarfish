package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/admin"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/services"
)

// ADR 0014 S3, TR1b-1: the routes of the administration mode and the gate on the
// service action.

const adminPath = "/api/v1/admin"

func adminFixture(t *testing.T) (*accessFixture, *fakeAdmin, *fakeServiceControl, session) {
	t.Helper()
	f := newAccessFixture(t, clock.System())
	f.admin = &fakeAdmin{closed: true}
	svc := &fakeServiceControl{broker: true, submit: services.SubmitAccepted}
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	f.handler = NewHandler(assets, WithAuth(f.auth.m), WithAudit(f.audit), WithServices(svc), WithAdmin(f.admin))
	return f, f.admin, svc, f.setupViaAPI()
}

func TestAdminRoutesNeedASessionAndTheCSRFLayers(t *testing.T) {
	f, a, _, s := adminFixture(t)
	b := `{"password":"` + testPassword + `"}`
	expect(t, f.do(req{method: http.MethodPost, path: adminPath, body: b}), http.StatusUnauthorized, "unauthenticated")
	expect(t, f.do(req{method: http.MethodDelete, path: adminPath}), http.StatusUnauthorized, "unauthenticated")
	expect(t, f.do(req{method: http.MethodPost, path: adminPath, session: &s, noCSRF: true, body: b}), http.StatusForbidden, "csrf_failed")
	expect(t, f.do(req{method: http.MethodPost, path: adminPath, session: &s, origin: "http://evil.example", body: b}), http.StatusForbidden, "origin_rejected")
	expect(t, f.do(req{method: http.MethodPost, path: adminPath, session: &s, contentType: "text/plain", body: b}), http.StatusUnsupportedMediaType, "unsupported_media_type")
	expect(t, f.do(req{method: http.MethodGet, path: adminPath, session: &s}), http.StatusMethodNotAllowed, "method_not_allowed")
	if len(a.openCalls) != 0 {
		t.Fatalf("a refused request reached the mode: %q", a.openCalls)
	}
}

func TestAdminOpenAndClose(t *testing.T) {
	f, a, _, s := adminFixture(t)
	if v := sessionAdmin(t, f, s); v.Open {
		t.Fatalf("open before the password: %+v", v)
	}
	rec := f.do(req{method: http.MethodPost, path: adminPath, session: &s, body: `{"password":"` + testPassword + `"}`})
	expect(t, rec, http.StatusOK, "")
	var out struct {
		SchemaVersion int       `json:"schema_version"`
		Admin         adminView `json:"admin"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.SchemaVersion != 1 || !out.Admin.Open || out.Admin.RemainingSeconds != 750 {
		t.Fatalf("%s %v", rec.Body, err)
	}
	if len(a.openCalls) != 1 || a.openCalls[0] != testPassword {
		t.Fatalf("open calls %q", a.openCalls)
	}
	if strings.Contains(rec.Body.String(), testGrant) {
		t.Fatal("the grant is in the answer")
	}
	// The session status carries the same.
	if v := sessionAdmin(t, f, s); !v.Open || v.RemainingSeconds != 750 {
		t.Fatalf("%+v", v)
	}
	expect(t, f.do(req{method: http.MethodDelete, path: adminPath, session: &s}), http.StatusOK, "")
	if a.closes != 1 {
		t.Fatalf("closes %d", a.closes)
	}
	if v := sessionAdmin(t, f, s); v.Open {
		t.Fatalf("open after the end: %+v", v)
	}
	// Ending a mode that is not open is not an error.
	expect(t, f.do(req{method: http.MethodDelete, path: adminPath, session: &s}), http.StatusOK, "")
}

func sessionAdmin(t *testing.T, f *accessFixture, s session) adminView {
	t.Helper()
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/session", session: &s})
	expect(t, rec, http.StatusOK, "")
	var out struct {
		Admin *adminView `json:"admin"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Admin == nil {
		t.Fatalf("no admin member: %s", rec.Body)
	}
	return *out.Admin
}

func TestAdminOpenErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{&admin.Error{Code: "wrong_password"}, http.StatusForbidden, "wrong_password"},
		{&admin.Error{Code: "rate_limited", RetryAfterS: 7}, http.StatusTooManyRequests, "rate_limited"},
		{&admin.Error{Code: "too_many_grants"}, http.StatusConflict, "too_many_grants"},
		{admin.ErrUnavailable, http.StatusServiceUnavailable, "unavailable"},
		{&admin.Error{Code: "internal"}, http.StatusBadGateway, "internal"},
		{&admin.Error{Code: "bad_request"}, http.StatusBadGateway, "internal"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			f, a, _, s := adminFixture(t)
			a.openErr = tc.err
			rec := f.do(req{method: http.MethodPost, path: adminPath, session: &s, body: `{"password":"` + testPassword + `"}`})
			expect(t, rec, tc.status, tc.code)
			if tc.code == "rate_limited" && (rec.Header().Get("Retry-After") != "7" || !strings.Contains(rec.Body.String(), `"retry_after_seconds":7`)) {
				t.Errorf("wait: %s %v", rec.Body, rec.Header())
			}
			if strings.Contains(rec.Body.String(), testPassword) {
				t.Error("the password is in the answer")
			}
		})
	}
}

// The answers of the service's own account check (the first enrolment path) are
// the same as for any password check.
func TestAdminOpenAccountErrors(t *testing.T) {
	f, a, _, s := adminFixture(t)
	a.openErr = errors.New("some other failure")
	expect(t, f.do(req{method: http.MethodPost, path: adminPath, session: &s, body: `{"password":"x"}`}), http.StatusServiceUnavailable, "account_unavailable")
}

func TestAdminOpenBody(t *testing.T) {
	f, a, _, s := adminFixture(t)
	for _, b := range []string{``, `{}`, `{"password":""}`, `{"password":7}`, `{"password":"x","force":true}`, `{"pass":"x"}`, `[]`, `{"password":"x"} {}`,
		`{"password":"` + strings.Repeat("x", 513) + `"}`} {
		expect(t, f.do(req{method: http.MethodPost, path: adminPath, session: &s, body: b}), http.StatusBadRequest, "")
	}
	expect(t, f.do(req{method: http.MethodPost, path: adminPath, session: &s, body: `{"password":"` + strings.Repeat("x", 1100) + `"}`}), http.StatusRequestEntityTooLarge, "")
	if len(a.openCalls) != 0 {
		t.Fatalf("a bad body reached the mode: %q", a.openCalls)
	}
}

func TestAdminWithoutAModeInTheBuild(t *testing.T) {
	f := newAccessFixture(t, clock.System())
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	f.handler = NewHandler(assets, WithAuth(f.auth.m), WithAudit(f.audit))
	s := f.setupViaAPI()
	expect(t, f.do(req{method: http.MethodPost, path: adminPath, session: &s, body: `{"password":"x"}`}), http.StatusServiceUnavailable, "admin_unavailable")
	expect(t, f.do(req{method: http.MethodDelete, path: adminPath, session: &s}), http.StatusServiceUnavailable, "admin_unavailable")
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/session", session: &s})
	if !strings.Contains(rec.Body.String(), `"open":false`) {
		t.Errorf("%s", rec.Body)
	}
}

// The service action needs the mode: 403 admin_required, audited as the action
// on the unit, and the job is not started.
func TestServiceActionNeedsTheMode(t *testing.T) {
	f, a, svc, s := adminFixture(t)
	b := `{"unit":"demo-app.service","action":"restart"}`
	expect(t, f.do(req{method: http.MethodPost, path: actionPath, session: &s, body: b}), http.StatusForbidden, "admin_required")
	if strings.Contains(svc.callList(), "submit") {
		t.Fatalf("a job started without the mode: %s", svc.callList())
	}
	var found bool
	for _, l := range f.auditLines(t) {
		if l["action"] == "service_restart" {
			found = true
			if l["result"] != "admin_required" || l["target"] != "service/demo-app.service" || l["user"] != testUser {
				t.Errorf("%v", l)
			}
		}
	}
	if !found {
		t.Error("the refusal is not audited")
	}
	// The body checks come first: an invalid request is 400 and not audited.
	expect(t, f.do(req{method: http.MethodPost, path: actionPath, session: &s, body: `{"unit":"../x","action":"restart"}`}), http.StatusBadRequest, "invalid_request")
	a.closed = false
	expect(t, f.do(req{method: http.MethodPost, path: actionPath, session: &s, body: b}), http.StatusAccepted, "")
	if len(svc.submitted) != 1 || svc.submitted[0].Grant != testGrant {
		t.Fatalf("%+v", svc.submitted)
	}
}

// The password of a change reaches the mode as it does the account, and a new
// account's password is enrolled.
func TestSetupEnrolsAndChangeReplacesTheVerifier(t *testing.T) {
	f := newAccessFixture(t, clock.System())
	a := &fakeAdmin{}
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	f.handler = NewHandler(assets, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(a))
	s := f.setupViaAPI()
	if len(a.enrolls) != 1 || a.enrolls[0] != testPassword {
		t.Fatalf("enrolls %q", a.enrolls)
	}
	const next = "Another-Sentinel-Pw-71c2"
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/account/password", session: &s, body: passwordBody(testPassword, next)}), http.StatusOK, "")
	if len(a.changes) != 1 || a.changes[0] != testPassword+">"+next {
		t.Fatalf("changes %q", a.changes)
	}
	// A refused change (wrong current password) does not reach the mode.
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/account/password", session: &s, body: passwordBody("wrong-password-123", next+"x")}), http.StatusForbidden, "wrong_password")
	if len(a.changes) != 1 {
		t.Fatalf("changes %q", a.changes)
	}
}

// How long the mode lasts is a choice of the account; changing it needs the open
// mode, and the next opening uses it (ADR 0014 A15).
func TestAdminMinutes(t *testing.T) {
	f, a, _, s := adminFixture(t)
	const path = "/api/v1/account/profile"
	set := func(v string) req {
		return req{method: http.MethodPost, path: path, session: &s, body: `{"admin_minutes":` + v + `}`}
	}
	a.closed = true
	expect(t, f.do(set("60")), http.StatusForbidden, "admin_required")
	a.closed = false
	for _, bad := range []string{"0", "7", "61", "-5", "721"} {
		expect(t, f.do(set(bad)), http.StatusBadRequest, "invalid_request")
	}
	open := req{method: http.MethodPost, path: adminPath, session: &s, body: `{"password":"` + testPassword + `"}`}
	expect(t, f.do(open), http.StatusOK, "")
	for _, good := range []string{"5", "720"} {
		w := f.do(set(good))
		expect(t, w, http.StatusOK, "")
		if !strings.Contains(w.Body.String(), `"admin_minutes":`+good+`,"admin_choice":true`) {
			t.Fatalf("%s", w.Body.String())
		}
	}
	// Another change of the profile keeps it and needs no mode.
	a.closed = true
	expect(t, f.do(req{method: http.MethodPost, path: path, session: &s, body: `{"display_name":"Test"}`}), http.StatusOK, "")
	expect(t, f.do(open), http.StatusOK, "")
	if len(a.minutes) != 2 || a.minutes[0] != 15 || a.minutes[1] != 720 {
		t.Fatalf("opened for %v", a.minutes)
	}
}
