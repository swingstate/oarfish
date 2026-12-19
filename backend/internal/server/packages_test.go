package server

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
)

var pkgPlan = strings.Repeat("a", 64)
var pkgFacts = strings.Repeat("b", 64)

func packageBody(action, plan, preflight string) string {
	return `{"id":"probe","action":"` + action + `","plan":"` + plan + `","preflight":"` + preflight + `"}`
}

func TestPackageStart(t *testing.T) {
	objects := &fakeObjects{code: brokerclient.CodeAccepted}
	f, s := objectsFixture(t, tailscaleFake(t), objects)
	post := func(body string) req {
		return req{method: http.MethodPost, path: "/api/v1/plugins/package", body: body, session: &s}
	}
	f.admin.closed = true
	expect(t, f.do(post(packageBody("plan", "", pkgFacts))), http.StatusForbidden, "admin_required")
	f.admin.closed = false

	rec := f.do(post(packageBody("plan", "", pkgFacts)))
	expect(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"code":"accepted","operation":"`+objects.started+`"`) {
		t.Errorf("%s", rec.Body.String())
	}
	if want := "tailscale plan  " + pkgFacts + " "; !strings.HasPrefix(objects.packages[0], want) {
		t.Errorf("%q", objects.packages[0])
	}
	for _, bad := range []string{
		packageBody("upgrade", "", pkgFacts), packageBody("plan", pkgPlan, pkgFacts), packageBody("install", "", pkgFacts),
		packageBody("install", "tailscale", pkgFacts), packageBody("remove", "", "x"),
		`{"id":"probe","action":"plan","preflight":"` + pkgFacts + `","package":"nginx"}`,
	} {
		expect(t, f.do(post(bad)), http.StatusBadRequest, "invalid_request")
	}
	r := post(packageBody("plan", "", pkgFacts))
	r.noCSRF = true
	if rec := f.do(r); rec.Code != http.StatusForbidden {
		t.Errorf("without CSRF: %d", rec.Code)
	}
	if len(objects.packages) != 1 {
		t.Errorf("started %v", objects.packages)
	}

	for code, status := range map[brokerclient.Code]int{
		brokerclient.CodeOSBusy: http.StatusConflict, brokerclient.CodeHostForeignPresent: http.StatusConflict,
		brokerclient.CodeHostChanged: http.StatusConflict, brokerclient.CodeUnavailable: http.StatusServiceUnavailable,
		brokerclient.CodeRateLimited: http.StatusTooManyRequests, brokerclient.CodeAdminRequired: http.StatusForbidden,
		brokerclient.CodePluginsDisabled: http.StatusServiceUnavailable,
	} {
		objects.code = code
		if rec := f.do(post(packageBody("remove", "", pkgFacts))); rec.Code != status {
			t.Errorf("%s: %d %s", code, rec.Code, rec.Body.String())
		}
	}
}

// TestPackageFollowed: an installation and a removal are followed until they
// end, and their end is audited also when no page asks.
func TestPackageFollowed(t *testing.T) {
	for _, c := range []struct {
		action string
		result brokerclient.Code
		want   audit.Action
	}{
		{"install", brokerclient.CodeSuccess, audit.TailscaleInstalled},
		{"remove", brokerclient.CodeSuccess, audit.TailscaleRemoved},
		{"install", brokerclient.CodePartial, audit.TailscaleFailed},
	} {
		objects := &fakeObjects{code: brokerclient.CodeAccepted, operationCode: brokerclient.CodeSuccess,
			operation: brokerclient.Operation{Name: "tailscale." + c.action, Done: true, Result: c.result, Step: 1, Steps: 1}}
		f, s := objectsFixture(t, tailscaleFake(t), objects)
		f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin), WithPlugins(tailscaleFake(t)), WithHostObjects(objects),
			func(cfg *config) { cfg.operationPoll = time.Millisecond })
		plan := ""
		if c.action == "install" {
			plan = pkgPlan
		}
		expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/package", body: packageBody(c.action, plan, pkgFacts), session: &s}), http.StatusOK, "")
		// Wait for the question that answers the end; the entry follows it at
		// once. tailscale_failed is aggregated and written when the log closes.
		asked := func() bool { objects.mu.Lock(); defer objects.mu.Unlock(); return objects.asked > 0 }
		for deadline := time.Now().Add(5 * time.Second); !asked() && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		}
		time.Sleep(200 * time.Millisecond)
		found := false
		for _, e := range f.auditLines(t) {
			found = found || e["action"] == string(c.want) && e["target"] == "plugin/probe"
		}
		if !found {
			t.Errorf("%s %s: no %s", c.action, c.result, c.want)
		}
	}
}

func TestPackageOperation(t *testing.T) {
	objects := &fakeObjects{operationCode: brokerclient.CodeSuccess,
		operation: brokerclient.Operation{Name: "tailscale.install", Phase: "installing", Step: 4, Steps: 5}}
	f, s := objectsFixture(t, tailscaleFake(t), objects)
	get := func(query string) req {
		return req{method: http.MethodGet, path: "/api/v1/plugins/operation?" + query, session: &s}
	}
	rec := f.do(get("id=probe&operation=0123456789abcdef"))
	expect(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"phase":"installing","step":4,"steps":5`) {
		t.Errorf("%s", rec.Body.String())
	}
	expect(t, f.do(get("id=probe&operation=x")), http.StatusBadRequest, "invalid_request")
	expect(t, f.do(get("id=probe")), http.StatusBadRequest, "invalid_request")
	objects.operationCode = brokerclient.CodeOperationNotFound
	expect(t, f.do(get("id=probe&operation=0123456789abcdef")), http.StatusNotFound, "operation_not_found")
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/operation?id=probe&operation=0123456789abcdef"}), http.StatusUnauthorized, "unauthenticated")
}

// TestPackageOffered: the object names the operations its state and the grant
// allow, and while one runs it names that one and offers nothing.
func TestPackageOffered(t *testing.T) {
	objects := &fakeObjects{code: brokerclient.CodeAccepted, state: host.HostAbsent, operationCode: brokerclient.CodeSuccess,
		operation: brokerclient.Operation{Name: "tailscale.install", Phase: "installing", Step: 4, Steps: 5}}
	plugins := tailscaleFake(t)
	f, s := objectsFixture(t, plugins, objects)
	get := func() string {
		rec := f.do(req{method: http.MethodGet, path: "/api/v1/plugins/object?id=probe", session: &s})
		expect(t, rec, http.StatusOK, "")
		return rec.Body.String()
	}
	if got := get(); !strings.Contains(got, `"actions":[]`) {
		t.Errorf("without the grant: %s", got)
	}
	plugins.granted = []string{"package.install:tailscale", "package.remove:tailscale"}
	if got := get(); !strings.Contains(got, `"actions":["install"]`) || strings.Contains(got, `"operation"`) {
		t.Errorf("absent: %s", got)
	}
	objects.state = host.HostManaged
	if got := get(); !strings.Contains(got, `"actions":["remove"]`) {
		t.Errorf("managed: %s", got)
	}
	objects.state = host.HostForeign
	if got := get(); !strings.Contains(got, `"actions":[]`) || !strings.Contains(got, `"confirmable":true`) {
		t.Errorf("foreign: %s", got)
	}
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/package", body: packageBody("install", pkgPlan, pkgFacts), session: &s}), http.StatusOK, "")
	got := get()
	if !strings.Contains(got, `"operation":"`+objects.started+`"`) || !strings.Contains(got, `"actions":[]`) || !strings.Contains(got, `"confirmable":false`) {
		t.Errorf("while it runs: %s", got)
	}
	// The page asks for the step and sees the end: the next object offers
	// again, whether or not the service has followed it yet.
	objects.mu.Lock()
	objects.operation.Done, objects.operation.Result = true, brokerclient.CodeSuccess
	objects.mu.Unlock()
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/operation?id=probe&operation=" + objects.started, session: &s}), http.StatusOK, "")
	if got := get(); strings.Contains(got, `"operation"`) || !strings.Contains(got, `"actions":["`) && !strings.Contains(got, `"confirmable":true`) {
		t.Errorf("after the end: %s", got)
	}
}
