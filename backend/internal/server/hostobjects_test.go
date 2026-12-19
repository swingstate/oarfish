package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

type fakeObjects struct {
	mu   sync.Mutex
	code brokerclient.Code
	uses []string

	packages      []string
	started       string
	asked         int
	state         string
	operation     brokerclient.Operation
	operationCode brokerclient.Code

	controls    []string
	status      brokerclient.TailscaleStatus
	statusCode  brokerclient.Code
	statusReads int
}

func (f *fakeObjects) Control(_ context.Context, ref string, action brokerclient.TailscaleAction, grant, _ string) brokerclient.Code {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.controls = append(f.controls, strings.Join([]string{ref, string(action), grant}, " "))
	return f.code
}

func (f *fakeObjects) Status(context.Context) (brokerclient.TailscaleStatus, brokerclient.Code) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusReads++
	return f.status, f.statusCode
}

func (f *fakeObjects) Object(_ context.Context, ref string) (host.Object, bool) {
	state := f.state
	if state == "" {
		state = host.HostForeign
	}
	return host.Object{Ref: ref, State: state, Version: "1.104.6", Confirmable: state == host.HostForeign,
		Preflight: host.PreflightID("package", ref, state)}, ref == "tailscale"
}

func (f *fakeObjects) Use(_ context.Context, ref, preflight, grant, _ string) brokerclient.Code {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uses = append(f.uses, ref+" "+preflight+" "+grant)
	return f.code
}

func (f *fakeObjects) Adopt(_ context.Context, ref, preflight, grant, _ string) brokerclient.Code {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uses = append(f.uses, "adopt "+ref+" "+preflight+" "+grant)
	return f.code
}

func (f *fakeObjects) Package(_ context.Context, ref string, action brokerclient.PackageAction, plan, preflight, grant, cid string) brokerclient.Code {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.packages = append(f.packages, strings.Join([]string{ref, string(action), plan, preflight, grant}, " "))
	f.started = cid
	return f.code
}

func (f *fakeObjects) Operation(_ context.Context, ref, operation, _ string) (brokerclient.Operation, brokerclient.Code) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	return f.operation, f.operationCode
}

func objectsFixture(t *testing.T, fake *fakePluginHost, objects HostObjects) (*accessFixture, session) {
	t.Helper()
	f := newAccessFixture(t, clock.System())
	f.admin = &fakeAdmin{}
	opts := []Option{WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin), WithPlugins(fake)}
	if objects != nil {
		opts = append(opts, WithHostObjects(objects))
	}
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, opts...)
	return f, f.setupViaAPI()
}

func tailscaleFake(t *testing.T) *fakePluginHost {
	t.Helper()
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := manifest.BuiltinFiles("tailscale")
	m, err := manifest.Decode(b.Manifest, b.Texts, v, manifest.Product)
	if err != nil {
		t.Fatal(err)
	}
	return &fakePluginHost{m: m, state: pluginhost.StateActive, system: pluginhost.SystemOK}
}

// The object and the confirmation of its use: the administration mode, the
// id of the facts shown, and one audit entry host_use_confirmed with the
// target host/package/tailscale.
func TestHostObjectAndUse(t *testing.T) {
	objects := &fakeObjects{code: brokerclient.CodeSuccess}
	f, s := objectsFixture(t, tailscaleFake(t), objects)

	rec := f.do(req{method: http.MethodGet, path: "/api/v1/plugins/object?id=probe", session: &s})
	expect(t, rec, http.StatusOK, "")
	preflight := host.PreflightID("package", "tailscale", host.HostForeign)
	for _, want := range []string{`"state":"foreign"`, `"confirmable":true`, preflight, `"version":"1.104.6"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s is missing: %s", want, rec.Body.String())
		}
	}
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/object?id=probe"}), http.StatusUnauthorized, "unauthenticated")
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/object?id=nothing", session: &s}), http.StatusNotFound, "plugin_unknown")
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/object?id=probe&x=1", session: &s}), http.StatusBadRequest, "invalid_request")

	body := `{"id":"probe","preflight":"` + preflight + `"}`
	use := func(b string) req {
		return req{method: http.MethodPost, path: "/api/v1/plugins/use", body: b, session: &s}
	}
	r := use(body)
	r.noCSRF = true
	if rec := f.do(r); rec.Code != http.StatusForbidden {
		t.Errorf("without CSRF: %d", rec.Code)
	}
	for _, bad := range []string{`{"id":"probe"}`, `{"id":"probe","preflight":"XY"}`, `{"id":"probe","preflight":"` + preflight + `","x":1}`} {
		expect(t, f.do(use(bad)), http.StatusBadRequest, "invalid_request")
	}
	f.admin.closed = true
	expect(t, f.do(use(body)), http.StatusForbidden, "admin_required")
	f.admin.closed = false
	if len(objects.uses) != 0 {
		t.Fatalf("used without the mode or with a bad body: %v", objects.uses)
	}
	expect(t, f.do(use(body)), http.StatusOK, "")
	if len(objects.uses) != 1 || objects.uses[0] != "tailscale "+preflight+" "+testGrant {
		t.Fatalf("uses %v", objects.uses)
	}
	for code, want := range map[brokerclient.Code]int{
		brokerclient.CodeHostChanged: http.StatusConflict, brokerclient.CodeHostUnknown: http.StatusConflict,
		brokerclient.CodeTailscaleNotInstalled: http.StatusConflict, brokerclient.CodeAlreadyInState: http.StatusOK,
		brokerclient.CodeUnavailable: http.StatusServiceUnavailable, brokerclient.CodeRateLimited: http.StatusTooManyRequests,
		brokerclient.CodePluginsDisabled: http.StatusServiceUnavailable, brokerclient.CodeAdminRequired: http.StatusForbidden,
	} {
		objects.code = code
		if rec := f.do(use(body)); rec.Code != want {
			t.Errorf("%s: %d %s", code, rec.Code, rec.Body.String())
		}
	}
	f.audit.Flush()
	confirmed, success := 0, 0
	for _, e := range f.auditLines(t) {
		if e["action"] != "host_use_confirmed" {
			continue
		}
		confirmed++
		if e["target"] != "host/package/tailscale" || e["plugin"] != "probe" {
			t.Errorf("%v", e)
		}
		if e["result"] == "success" {
			success++
		}
	}
	// one refused for the mode, one success, eight codes
	if confirmed != 10 || success != 1 {
		t.Errorf("%d entries, %d with success", confirmed, success)
	}
}

// A plugin that does not run, one without software and a build without the
// source offer nothing.
func TestHostObjectRefused(t *testing.T) {
	objects := &fakeObjects{code: brokerclient.CodeSuccess}
	fake := tailscaleFake(t)
	f, s := objectsFixture(t, fake, objects)
	preflight := host.PreflightID("package", "tailscale", host.HostForeign)
	use := req{method: http.MethodPost, path: "/api/v1/plugins/use", body: `{"id":"probe","preflight":"` + preflight + `"}`, session: &s}
	get := req{method: http.MethodGet, path: "/api/v1/plugins/object?id=probe", session: &s}
	for _, state := range []string{pluginhost.StateInstalled, pluginhost.StateAvailable, pluginhost.StateUnavailable, pluginhost.StateFailed} {
		fake.state = state
		expect(t, f.do(get), http.StatusConflict, "plugin_inactive")
		expect(t, f.do(use), http.StatusConflict, "plugin_inactive")
	}
	fake.state = pluginhost.StateActive
	fake.m = probeManifest(t)
	expect(t, f.do(get), http.StatusNotFound, "contribution_unknown")
	expect(t, f.do(use), http.StatusNotFound, "contribution_unknown")
	if len(objects.uses) != 0 {
		t.Fatalf("uses %v", objects.uses)
	}

	f2, s2 := objectsFixture(t, tailscaleFake(t), nil)
	expect(t, f2.do(req{method: http.MethodGet, path: "/api/v1/plugins/object?id=probe", session: &s2}), http.StatusServiceUnavailable, "plugins_unavailable")
}

// The list names the software of a plugin that runs, and an unavailable
// plugin with its reason and nothing to show.
func TestPluginsListSoftwareAndReason(t *testing.T) {
	fake := tailscaleFake(t)
	f, s := objectsFixture(t, fake, &fakeObjects{})
	list := req{method: http.MethodGet, path: "/api/v1/plugins", session: &s}
	if body := f.do(list).Body.String(); !strings.Contains(body, `"host_software":["tailscale"]`) {
		t.Errorf("%s", body)
	}
	fake.state = pluginhost.StateUnavailable
	body := f.do(list).Body.String()
	for _, want := range []string{`"state":"unavailable"`, `"name_key":"plg.tailscale.name"`, `"contributions":[]`} {
		if !strings.Contains(body, want) {
			t.Errorf("%s is missing: %s", want, body)
		}
	}
	if strings.Contains(body, "host_software") || !strings.Contains(body, `"any_available":false`) {
		t.Errorf("%s", body)
	}
}
