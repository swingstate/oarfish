package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// fakePluginHost is the host behind the routes; it records what they ask.
type fakePluginHost struct {
	granted   []string
	mu        sync.Mutex
	m         *manifest.Manifest
	state     string
	system    string
	needAdmin bool
	viewErr   error
	manage    []string
	views     []pluginhost.ViewRequest
	actions   []pluginhost.ActionRequest
	refreshed int
	providers int
}

func (f *fakePluginHost) plugin() pluginhost.Plugin {
	return pluginhost.Plugin{ID: "probe", Manifest: f.m, State: f.state, Granted: append([]string{"system.read"}, f.granted...), Missing: []string{}}
}

func (f *fakePluginHost) Overview(_ context.Context, refresh bool) pluginhost.Overview {
	f.mu.Lock()
	defer f.mu.Unlock()
	if refresh {
		f.refreshed++
	}
	return pluginhost.Overview{System: f.system, AnyAvailable: f.state != pluginhost.StateUnavailable, Plugins: []pluginhost.Plugin{f.plugin()}}
}

func (f *fakePluginHost) Plugin(id string) (pluginhost.Plugin, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.plugin(), id == "probe"
}

func (f *fakePluginHost) Failures(string) int { return 0 }

func (f *fakePluginHost) View(_ context.Context, r pluginhost.ViewRequest) (pluginhost.ViewAnswer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.views = append(f.views, r)
	if f.viewErr != nil {
		return pluginhost.ViewAnswer{}, f.viewErr
	}
	return pluginhost.ViewAnswer{Elements: []contract.Elem{{Type: "text", TextKey: "plg.probe.status.ready"}}, At: readAt}, nil
}

func (f *fakePluginHost) Action(_ context.Context, r pluginhost.ActionRequest) ([]contract.Elem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actions = append(f.actions, r)
	return []contract.Elem{{Type: "notice", Tone: "success", TextKey: "plg.probe.notice.pong"}}, nil
}

func (f *fakePluginHost) Provider(context.Context, string, string, string) (pluginhost.ProviderAnswer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.providers++
	return pluginhost.ProviderAnswer{Data: pluginhost.DiagnosticState{State: "ready", Version: "0.2.0"}}, nil
}

func (f *fakePluginHost) Manage(_ context.Context, id, op, grant string) brokerclient.Code {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.manage = append(f.manage, op+" "+grant)
	return brokerclient.CodeSuccess
}

func (f *fakePluginHost) ActionNeedsGrant(string) bool { return f.needAdmin }

func probeManifest(t *testing.T) *manifest.Manifest {
	t.Helper()
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := manifest.BuiltinFiles("probe")
	m, err := manifest.Decode(b.Manifest, b.Texts, v, manifest.Product)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func pluginsFixture(t *testing.T, h PluginHost) (*accessFixture, session) {
	t.Helper()
	f := newAccessFixture(t, clock.System())
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	f.admin = &fakeAdmin{}
	opts := []Option{WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin)}
	if h != nil {
		opts = append(opts, WithPlugins(h))
	}
	f.handler = NewHandler(assets, opts...)
	return f, f.setupViaAPI()
}

func newFakePlugins(t *testing.T) *fakePluginHost {
	return &fakePluginHost{m: probeManifest(t), state: pluginhost.StateActive, system: pluginhost.SystemOK}
}

// The list: from memory unless fresh=1; active plugins carry their
// contributions without the provider, and the texts.
func TestPluginsList(t *testing.T) {
	fake := newFakePlugins(t)
	f, s := pluginsFixture(t, fake)
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/plugins", session: &s})
	expect(t, rec, http.StatusOK, "")
	if rec.Header().Get("Cache-Control") != "no-store" || fake.refreshed != 0 {
		t.Fatal("no-store or refreshed")
	}
	var resp pluginsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.System != "ok" || !resp.AnyAvailable || len(resp.Plugins) != 1 {
		t.Fatalf("%+v", resp)
	}
	p := resp.Plugins[0]
	if p.ID != "probe" || p.State != "active" || p.Texts["de"]["plg.probe.name"] == "" || len(p.Contributions) != 6 {
		t.Fatalf("%+v", p)
	}
	for _, c := range p.Contributions {
		if c.Point == "provider" {
			t.Fatal("the provider is listed as a contribution")
		}
	}
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins?fresh=1", session: &s}), http.StatusOK, "")
	if fake.refreshed != 1 {
		t.Fatal("fresh=1 did not read the registry")
	}
	// an inactive plugin has no contributions
	fake.state = pluginhost.StateInstalled
	var r2 pluginsResponse
	_ = json.Unmarshal(f.do(req{method: http.MethodGet, path: "/api/v1/plugins", session: &s}).Body.Bytes(), &r2)
	if len(r2.Plugins[0].Contributions) != 0 {
		t.Fatal("contributions of an inactive plugin")
	}
	// a failed plugin keeps its contributions: its parts show the error
	// state with a link to the page "Erweiterungen" (contract 6)
	fake.state = pluginhost.StateFailed
	var r3 pluginsResponse
	_ = json.Unmarshal(f.do(req{method: http.MethodGet, path: "/api/v1/plugins", session: &s}).Body.Bytes(), &r3)
	if r3.Plugins[0].State != "failed" || len(r3.Plugins[0].Contributions) != 6 {
		t.Fatalf("failed plugin: state %q, %d contributions", r3.Plugins[0].State, len(r3.Plugins[0].Contributions))
	}
	// unknown query members and repeats are refused
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins?x=1", session: &s}), http.StatusBadRequest, "invalid_request")
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins?fresh=1&fresh=1", session: &s}), http.StatusBadRequest, "invalid_request")
	// without a session
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins"}), http.StatusUnauthorized, "unauthenticated")
}

// Without the host the routes answer 503.
func TestPluginsUnavailable(t *testing.T) {
	f, s := pluginsFixture(t, nil)
	for _, p := range []string{"/api/v1/plugins", "/api/v1/plugins/detail?id=probe", "/api/v1/plugins/view?id=probe&point=page&view=start"} {
		expect(t, f.do(req{method: http.MethodGet, path: p, session: &s}), http.StatusServiceUnavailable, "plugins_unavailable")
	}
}

// The detail: the dialog's facts and the diagnostic line for an active
// plugin only.
func TestPluginDetail(t *testing.T) {
	fake := newFakePlugins(t)
	f, s := pluginsFixture(t, fake)
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/plugins/detail?id=probe", session: &s})
	expect(t, rec, http.StatusOK, "")
	var d pluginDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Capabilities) != 1 || !d.Capabilities[0].Granted || d.Capabilities[0].ReasonKey == "" || d.Diagnostic == nil || d.Diagnostic.State != "ready" || !d.DiagnosticProvided || d.HostRead != "unavailable" {
		t.Fatalf("%+v", d)
	}
	fake.state = pluginhost.StateAvailable
	before := fake.providers
	_ = json.Unmarshal(f.do(req{method: http.MethodGet, path: "/api/v1/plugins/detail?id=probe", session: &s}).Body.Bytes(), &d)
	if fake.providers != before {
		t.Fatal("an inactive plugin was asked")
	}
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/detail?id=other", session: &s}), http.StatusNotFound, "plugin_unknown")
}

// Manage: the administration mode for every broker operation, audited with
// plugin/<id>; retry needs none; removing with data adds plugin_data_deleted.
func TestPluginManage(t *testing.T) {
	fake := newFakePlugins(t)
	f, s := pluginsFixture(t, fake)
	body := func(op string) string { return `{"id":"probe","op":"` + op + `"}` }
	f.admin.closed = true
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/manage", session: &s, body: body("install")}), http.StatusForbidden, "admin_required")
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/manage", session: &s, body: body("retry")}), http.StatusOK, "")
	if len(fake.manage) != 1 || fake.manage[0] != "retry " {
		t.Fatalf("%v", fake.manage)
	}
	f.admin.closed = false
	for _, op := range []string{"install", "approve", "activate", "deactivate", "remove", "remove_keep"} {
		expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/manage", session: &s, body: body(op)}), http.StatusOK, "")
	}
	if fake.manage[1] != "install "+testGrant {
		t.Fatalf("grant not passed: %v", fake.manage)
	}
	for _, bad := range []string{body("explode"), `{"id":"other","op":"install"}`, `{"id":"probe","op":"install","x":1}`, `{"id":"probe"}{}`} {
		expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/manage", session: &s, body: bad}), http.StatusBadRequest, "invalid_request")
	}
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/manage", session: &s, noCSRF: true, body: body("install")}), http.StatusForbidden, "csrf_failed")
	got := map[string]int{}
	for _, l := range f.auditLines(t) {
		if l["target"] == "plugin/probe" {
			got[l["action"].(string)+"/"+l["result"].(string)]++
			if l["plugin"] != "probe" {
				t.Errorf("entry without plugin member: %v", l)
			}
		}
	}
	want := map[string]int{"plugin_installed/admin_required": 1, "plugin_installed/success": 1, "plugin_approved/success": 1,
		"plugin_activated/success": 1, "plugin_deactivated/success": 1, "plugin_removed/success": 2, "plugin_data_deleted/success": 1}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%s: %d, want %d (all %v)", k, got[k], n, got)
		}
	}
}

// View: the query goes to the host as typed fields; errors are mapped
// without anything of the plugin.
func TestPluginView(t *testing.T) {
	fake := newFakePlugins(t)
	f, s := pluginsFixture(t, fake)
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/plugins/view?id=probe&point=object.action&view=service&object=service&ref=ssh.service", session: &s})
	expect(t, rec, http.StatusOK, "")
	if r := fake.views[0]; r.Point != "object.action" || r.Object != "service" || r.Ref != "ssh.service" {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(rec.Body.String(), `"read_at":"2026-11-25T09:30:00Z"`) {
		t.Fatal(rec.Body.String())
	}
	for err, code := range map[error]string{
		pluginhost.ErrUnknown: "plugin_unknown", pluginhost.ErrSystem: "plugins_unavailable", pluginhost.ErrNotRunnable: "plugin_inactive",
		pluginhost.ErrContribution: "contribution_unknown", pluginhost.ErrBusy: "plugins_busy", pluginhost.ErrRateLimited: "rate_limited",
		pluginhost.ErrPlugin: "plugin_failed", pluginhost.ErrRefused: "plugin_error", pluginhost.ErrBadRequest: "invalid_request",
	} {
		fake.viewErr = err
		rec := f.do(req{method: http.MethodGet, path: "/api/v1/plugins/view?id=probe&point=page&view=start", session: &s})
		if errorCode(t, rec) != code {
			t.Errorf("%v: %s", err, rec.Body.String())
		}
	}
	long := strings.Repeat("a", maxQueryValue+1)
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/view?id=probe&point=page&view=" + long, session: &s}), http.StatusBadRequest, "invalid_request")
}

// Action: the admin mode only when the plugin can reach a changing call;
// its grant goes with it.
func TestPluginAction(t *testing.T) {
	fake := newFakePlugins(t)
	f, s := pluginsFixture(t, fake)
	b := `{"id":"probe","point":"page","name":"ping","object":"","ref":"","args":{}}`
	f.admin.closed = true
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/action", session: &s, body: b}), http.StatusOK, "")
	if fake.actions[0].Grant != "" {
		t.Fatal("a grant without the need")
	}
	fake.needAdmin = true
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/action", session: &s, body: b}), http.StatusForbidden, "admin_required")
	f.admin.closed = false
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/action", session: &s, body: b}), http.StatusOK, "")
	if fake.actions[1].Grant != testGrant {
		t.Fatal("the grant did not go with the action")
	}
	big := `{"id":"probe","point":"page","name":"ping","args":{"a":"` + strings.Repeat("x", maxActionBody) + `"}}`
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/plugins/action", session: &s, body: big}), http.StatusRequestEntityTooLarge, "request_too_large")
}
