package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
)

type fakeOS struct {
	old     bool
	changes []string
}

func (f *fakeOS) Available() bool { return true }
func (f *fakeOS) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	if f.old {
		return brokerclient.Status{Operations: []string{"status"}}, brokerclient.CodeSuccess
	}
	return brokerclient.Status{Operations: []string{brokerclient.OpOSState}}, brokerclient.CodeSuccess
}
func (f *fakeOS) OSState(context.Context, string) (brokerclient.OSState, brokerclient.Code) {
	return brokerclient.OSState{Plan: &brokerclient.OSPlan{ID: strings.Repeat("a", 64), Packages: []brokerclient.OSPackage{}}}, brokerclient.CodeSuccess
}
func (f *fakeOS) OSChange(_ context.Context, action brokerclient.OSAction, _, group, _, _ string) brokerclient.Code {
	f.changes = append(f.changes, string(action)+" "+group)
	return brokerclient.CodeAccepted
}
func (f *fakeOS) OperationStatus(context.Context, string, string) (brokerclient.Operation, brokerclient.Code) {
	return brokerclient.Operation{Name: "os.apply", Done: true, Steps: 4, Step: 4, Result: brokerclient.CodeSuccess}, brokerclient.CodeSuccess
}

func TestOSRoutes(t *testing.T) {
	fake := &fakeOS{}
	f := newAccessFixture(t, clock.System())
	mode := &fakeAdmin{closed: true}
	f.admin = mode
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin),
		WithOS(fake, func() string { return "0123456789abcdef" }), func(cfg *config) { cfg.operationPoll = time.Millisecond })
	s := f.setupViaAPI()
	get := req{method: http.MethodGet, path: "/api/v1/os", session: &s}
	rec := f.do(get)
	expect(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"reason":"","plan":{`) {
		t.Fatalf("%s", rec.Body.String())
	}
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/os"}), http.StatusUnauthorized, "unauthenticated")
	post := func(body string) req {
		return req{method: http.MethodPost, path: "/api/v1/os/action", body: body, session: &s}
	}
	for _, bad := range []string{`{"action":"apply","group":"all"}`, `{"action":"apply","plan":"` + strings.Repeat("a", 64) + `","group":"kernel"}`,
		`{"action":"refresh","group":"all"}`, `{"action":"upgrade"}`} {
		expect(t, f.do(post(bad)), http.StatusBadRequest, "invalid_request")
	}
	if len(fake.changes) != 0 {
		t.Fatalf("changes %v", fake.changes)
	}
	// Without the administration mode nothing reaches the broker.
	expect(t, f.do(post(`{"action":"refresh"}`)), http.StatusForbidden, "admin_required")
	mode.closed = false
	expect(t, f.do(post(`{"action":"apply","plan":"`+strings.Repeat("a", 64)+`","group":"security"}`)), http.StatusOK, "")
	if len(fake.changes) != 1 || fake.changes[0] != "apply security" {
		t.Errorf("changes %v", fake.changes)
	}
	fake.old = true
	if rec := f.do(get); !strings.Contains(rec.Body.String(), `"reason":"needs_component_set"`) {
		t.Errorf("%s", rec.Body.String())
	}
}
