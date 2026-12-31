package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// The routes of publishing apps (PUB2): the state, one operation, the followed
// operation and its one-time URI, the administration mode and the granted
// capability, and every refusal with its code.

// fakePublishHost is the plugin host behind the routes; it answers the plugin
// "publish" with a programmable state and granted capabilities.
type fakePublishHost struct {
	mu      sync.Mutex
	m       *manifest.Manifest
	state   string
	granted []string
}

func (f *fakePublishHost) plugin() pluginhost.Plugin {
	return pluginhost.Plugin{ID: "publish", Manifest: f.m, State: f.state, Granted: append([]string{}, f.granted...), Missing: []string{}}
}

func (f *fakePublishHost) Overview(_ context.Context, _ bool) pluginhost.Overview {
	f.mu.Lock()
	defer f.mu.Unlock()
	return pluginhost.Overview{System: pluginhost.SystemOK, AnyAvailable: true, Plugins: []pluginhost.Plugin{f.plugin()}}
}

func (f *fakePublishHost) Plugin(id string) (pluginhost.Plugin, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.plugin(), id == "publish"
}

func (f *fakePublishHost) Failures(string) int { return 0 }

func (f *fakePublishHost) View(context.Context, pluginhost.ViewRequest) (pluginhost.ViewAnswer, error) {
	return pluginhost.ViewAnswer{}, nil
}

func (f *fakePublishHost) Action(context.Context, pluginhost.ActionRequest) ([]contract.Elem, error) {
	return nil, nil
}

func (f *fakePublishHost) Provider(context.Context, string, string, string) (pluginhost.ProviderAnswer, error) {
	return pluginhost.ProviderAnswer{}, nil
}

func (f *fakePublishHost) Manage(_ context.Context, _, _, _ string) brokerclient.Code {
	return brokerclient.CodeSuccess
}

func (f *fakePublishHost) ActionNeedsGrant(string) bool { return false }

func publishFake(t *testing.T, granted ...string) *fakePublishHost {
	t.Helper()
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	b, ok := manifest.BuiltinFiles("publish")
	if !ok {
		t.Fatal("no manifest of publish")
	}
	m, err := manifest.Decode(b.Manifest, b.Texts, v, manifest.Product)
	if err != nil {
		t.Fatal(err)
	}
	return &fakePublishHost{m: m, state: pluginhost.StateActive, granted: granted}
}

// fakePublish is the broker source behind the routes; it records what they
// ask and answers what the test programs.
type fakePublish struct {
	mu            sync.Mutex
	available     bool
	state         brokerclient.PublishState
	stateCode     brokerclient.Code
	opCode        brokerclient.Code
	ops           []string
	operation     brokerclient.Operation
	operationCode brokerclient.Code
	asked         int
}

func (f *fakePublish) Available() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.available
}

func (f *fakePublish) PublishStatus(_ context.Context, _ string) (brokerclient.PublishState, brokerclient.Code) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, f.stateCode
}

func (f *fakePublish) Publish(_ context.Context, op string, _ brokerclient.PublishArgs, _, _ string) brokerclient.Code {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops = append(f.ops, op)
	return f.opCode
}

func (f *fakePublish) OperationStatus(_ context.Context, _, _ string) (brokerclient.Operation, brokerclient.Code) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	return f.operation, f.operationCode
}

func (f *fakePublish) askedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked
}

func publishFixture(t *testing.T, host *fakePublishHost, src *fakePublish) (*accessFixture, session) {
	t.Helper()
	f := newAccessFixture(t, clock.System())
	f.admin = &fakeAdmin{}
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}},
		WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin), WithPlugins(host), WithPublish(src),
		func(cfg *config) { cfg.operationPoll = time.Millisecond })
	return f, f.setupViaAPI()
}

func publishBody(action string, extra string) string {
	b := `{"id":"publish","action":"` + action + `"` + extra + `}`
	return b
}

// TestPublishGet: the state, the followed operation and the one-time URI;
// the URI is answered once.
func TestPublishGet(t *testing.T) {
	src := &fakePublish{available: true, stateCode: brokerclient.CodeSuccess, state: brokerclient.PublishState{
		Setup: true, Base: "home.example.org", User: "name", Second: true,
		Proxy:   brokerclient.PublishComponent{Running: true, Pinned: true},
		Login:   brokerclient.PublishComponent{Running: true, Pinned: false},
		Apps:    []brokerclient.PublishApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Class: "own", Up: true}},
		Classes: map[string]string{"jellyfin": "own", "adguard": "never"},
	}}
	f, s := publishFixture(t, publishFake(t, "publish.manage"), src)
	get := func() req {
		return req{method: http.MethodGet, path: "/api/v1/plugins/publish?id=publish", session: &s}
	}

	rec := f.do(get())
	expect(t, rec, http.StatusOK, "")
	for _, want := range []string{`"setup":true`, `"base":"home.example.org"`, `"pinned":false`, `"classes":{"adguard":"never","jellyfin":"own"}`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing %s in %s", want, rec.Body.String())
		}
	}
	// No work, no URI.
	if strings.Contains(rec.Body.String(), `"work"`) || strings.Contains(rec.Body.String(), `"provisioning"`) {
		t.Errorf("unexpected work or URI: %s", rec.Body.String())
	}

	// A followed operation that ended with a one-time URI: the plain read (the
	// dashboard card asks it) never carries the URI and does not consume it;
	// the explicit ask of the page answers it to the session that started the
	// operation, while the administration mode is open, and keeps it.
	src.opCode = brokerclient.CodeAccepted
	src.operationCode = brokerclient.CodeSuccess
	src.operation = brokerclient.Operation{Name: brokerclient.OpPublishSetup, Done: true, Result: brokerclient.CodeSuccess,
		Publish: &brokerclient.PublishState{Setup: true, Base: "home.example.org", User: "name", Classes: map[string]string{},
			Provisioning: "otpauth://totp/name?secret=FAKE&issuer=Oarfish"}}
	rec = f.do(req{method: http.MethodPost, path: "/api/v1/plugins/publish",
		body: publishBody("setup", `,"base":"home.example.org","user":"name","password":"fake-password-123","second":true`), session: &s})
	expect(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"code":"accepted"`) {
		t.Errorf("not accepted: %s", rec.Body.String())
	}
	for deadline := time.Now().Add(5 * time.Second); src.askedCount() == 0 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
	}
	time.Sleep(200 * time.Millisecond)
	src.opCode = brokerclient.CodeSuccess
	ask := func(sess *session, extra string) *httptest.ResponseRecorder {
		return f.do(req{method: http.MethodGet, path: "/api/v1/plugins/publish?id=publish" + extra, session: sess})
	}
	// The plain read: no URI, and it consumes nothing.
	rec = f.do(get())
	expect(t, rec, http.StatusOK, "")
	if strings.Contains(rec.Body.String(), `"provisioning"`) || !strings.Contains(rec.Body.String(), `"done":true`) {
		t.Errorf("plain read carries the URI or no work: %s", rec.Body.String())
	}
	// The explicit ask of the starting session, admin mode open: the URI, kept.
	rec = ask(&s, "&provisioning=1")
	if !strings.Contains(rec.Body.String(), `"provisioning":"otpauth://totp/`) {
		t.Errorf("no URI on the explicit ask: %s", rec.Body.String())
	}
	rec = ask(&s, "&provisioning=1")
	if !strings.Contains(rec.Body.String(), `"provisioning":"otpauth://totp/`) {
		t.Errorf("the URI was not kept: %s", rec.Body.String())
	}
	// Another session of the same account: no URI.
	s2 := f.loginViaAPI()
	rec = ask(&s2, "&provisioning=1")
	if strings.Contains(rec.Body.String(), `"provisioning"`) {
		t.Errorf("another session got the URI: %s", rec.Body.String())
	}
	// Administration mode closed: no URI, and the plain read still none.
	f.admin.closed = true
	rec = ask(&s, "&provisioning=1")
	if strings.Contains(rec.Body.String(), `"provisioning"`) {
		t.Errorf("closed admin mode got the URI: %s", rec.Body.String())
	}
	f.admin.closed = false
	rec = ask(&s, "&provisioning=1")
	if !strings.Contains(rec.Body.String(), `"provisioning":"otpauth://totp/`) {
		t.Errorf("the URI was lost by the closed mode: %s", rec.Body.String())
	}

	// The read failed: the code, no state (a fresh fixture, no work).
	src2 := &fakePublish{available: true, stateCode: brokerclient.CodePublishEngineMissing}
	f5, s5 := publishFixture(t, publishFake(t, "publish.manage"), src2)
	rec = f5.do(req{method: http.MethodGet, path: "/api/v1/plugins/publish?id=publish", session: &s5})
	expect(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"code":"publish_engine_missing"`) {
		t.Errorf("no code: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"state"`) {
		t.Errorf("state despite the failure: %s", rec.Body.String())
	}

	// Without the plugin, without the capability, without the source.
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/publish?id=publish"}), http.StatusUnauthorized, "unauthenticated")
	f3, s3 := publishFixture(t, publishFake(t), src) // no capability granted
	expect(t, f3.do(req{method: http.MethodGet, path: "/api/v1/plugins/publish?id=publish", session: &s3}), http.StatusNotFound, "contribution_unknown")
	f4, s4 := publishFixture(t, publishFake(t, "publish.manage"), &fakePublish{available: false})
	expect(t, f4.do(req{method: http.MethodGet, path: "/api/v1/plugins/publish?id=publish", session: &s4}), http.StatusServiceUnavailable, "plugins_unavailable")
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/publish?id=other", session: &s}), http.StatusNotFound, "plugin_unknown")
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/publish", session: &s}), http.StatusNotFound, "plugin_unknown")
}

// TestPublishPost: the administration mode, the capability, the forms, the
// synchronous operations and their refusals.
func TestPublishPost(t *testing.T) {
	src := &fakePublish{available: true, stateCode: brokerclient.CodeSuccess, opCode: brokerclient.CodeSuccess}
	f, s := publishFixture(t, publishFake(t, "publish.manage"), src)
	post := func(body string) req {
		return req{method: http.MethodPost, path: "/api/v1/plugins/publish", body: body, session: &s}
	}

	// No administration mode: 403; the fake admin starts closed.
	f.admin.closed = true
	expect(t, f.do(post(publishBody("off", ""))), http.StatusForbidden, "admin_required")
	f.admin.closed = false

	// Without the capability: the source answers 404, as the GET does.
	f2, s2 := publishFixture(t, publishFake(t), src)
	f2.admin.closed = false
	expect(t, f2.do(req{method: http.MethodPost, path: "/api/v1/plugins/publish", body: publishBody("off", ""), session: &s2}), http.StatusNotFound, "contribution_unknown")

	// Forms: unknown action, members of another action, no id.
	expect(t, f.do(post(`{"id":"publish","action":"fly"}`)), http.StatusBadRequest, "invalid_request")
	expect(t, f.do(post(publishBody("off", `,"app":"jellyfin"`))), http.StatusBadRequest, "invalid_request")
	expect(t, f.do(post(publishBody("add", `,"base":"home.example.org"`))), http.StatusBadRequest, "invalid_request")
	expect(t, f.do(post(publishBody("remove", `,"sub":"fotos"`))), http.StatusBadRequest, "invalid_request")
	expect(t, f.do(post(`{"action":"off"}`)), http.StatusNotFound, "plugin_unknown")

	// A missing member goes to the broker, which names what is wrong.
	src.opCode = brokerclient.CodePublishAppNever
	rec := f.do(post(publishBody("add", `,"sub":"fotos"`)))
	expect(t, rec, http.StatusConflict, "publish_app_never")

	// remove takes the app id and reaches the broker with it.
	src.opCode = brokerclient.CodeSuccess
	expect(t, f.do(post(publishBody("remove", `,"app":"jellyfin"`))), http.StatusOK, "")

	// A synchronous operation: success, then a refusal with its code.
	src.opCode = brokerclient.CodeSuccess
	expect(t, f.do(post(publishBody("off", ""))), http.StatusOK, "")
	src.opCode = brokerclient.CodePublishOff
	rec = f.do(post(publishBody("add", `,"app":"jellyfin","sub":"fotos","login":"extra"`)))
	expect(t, rec, http.StatusConflict, "publish_off")
	if got := src.ops; len(got) != 4 || got[0] != brokerclient.OpPublishAdd || got[1] != brokerclient.OpPublishRemove || got[2] != brokerclient.OpPublishOff || got[3] != brokerclient.OpPublishAdd {
		t.Errorf("ops %v", got)
	}
}

// TestPublishFollowed: a followed operation answers accepted with its id, the
// service follows it until it ends, the end is audited also when no page asks,
// and the one-time URI reaches the page once.
func TestPublishFollowed(t *testing.T) {
	for _, c := range []struct {
		action string
		op     string
		result brokerclient.Code
		want   audit.Action
	}{
		{"setup", brokerclient.OpPublishSetup, brokerclient.CodeSuccess, audit.PublishSetUp},
		{"on", brokerclient.OpPublishOn, brokerclient.CodePublishFailed, audit.PublishFailed},
	} {
		src := &fakePublish{available: true, stateCode: brokerclient.CodeSuccess, opCode: brokerclient.CodeAccepted,
			operationCode: brokerclient.CodeSuccess,
			operation: brokerclient.Operation{Name: c.op, Done: true, Result: c.result,
				Publish: &brokerclient.PublishState{Setup: true, Base: "home.example.org", User: "name", Classes: map[string]string{}},
			}}
		if c.action == "setup" {
			src.operation.Publish.Provisioning = "otpauth://totp/name?secret=FAKE&issuer=Oarfish"
		}
		f, s := publishFixture(t, publishFake(t, "publish.manage"), src)
		body := publishBody(c.action, "")
		if c.action == "setup" {
			body = publishBody(c.action, `,"base":"home.example.org","user":"name","password":"fake-password-123","second":true`)
		}
		rec := f.do(req{method: http.MethodPost, path: "/api/v1/plugins/publish", body: body, session: &s})
		expect(t, rec, http.StatusOK, "")
		if !strings.Contains(rec.Body.String(), `"code":"accepted"`) || !strings.Contains(rec.Body.String(), `"operation":"`) {
			t.Errorf("not accepted with an id: %s", rec.Body.String())
		}
		// Wait for the question that answers the end.
		for deadline := time.Now().Add(5 * time.Second); src.askedCount() == 0 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		}
		time.Sleep(200 * time.Millisecond)
		found := false
		for _, e := range f.auditLines(t) {
			found = found || e["action"] == string(c.want) && e["target"] == "plugin/publish"
		}
		if !found {
			t.Errorf("%s %s: no %s", c.action, c.result, c.want)
		}
		// The work record and the one-time URI (the explicit ask of the page).
		rec = f.do(req{method: http.MethodGet, path: "/api/v1/plugins/publish?id=publish&provisioning=1", session: &s})
		if !strings.Contains(rec.Body.String(), `"done":true`) {
			t.Errorf("no ended work: %s", rec.Body.String())
		}
		if c.action == "setup" && !strings.Contains(rec.Body.String(), `"provisioning":"otpauth://`) {
			t.Errorf("no URI: %s", rec.Body.String())
		}
		if c.action == "on" && strings.Contains(rec.Body.String(), `"provisioning"`) {
			t.Errorf("a switch on without a URI answers one: %s", rec.Body.String())
		}
	}
}

// TestPublishFollowedRefused: a followed operation that the broker refuses
// inside the request answers the refusal and starts no follow.
func TestPublishFollowedRefused(t *testing.T) {
	src := &fakePublish{available: true, stateCode: brokerclient.CodeSuccess, opCode: brokerclient.CodePublishAlreadySetup}
	f, s := publishFixture(t, publishFake(t, "publish.manage"), src)
	rec := f.do(req{method: http.MethodPost, path: "/api/v1/plugins/publish",
		body: publishBody("setup", `,"base":"home.example.org","user":"name","password":"fake-password-123","second":false`), session: &s})
	expect(t, rec, http.StatusConflict, "publish_already_setup")
	time.Sleep(50 * time.Millisecond)
	if src.askedCount() != 0 {
		t.Errorf("followed a refused operation")
	}
	// No work was begun: the next GET shows none.
	rec = f.do(req{method: http.MethodGet, path: "/api/v1/plugins/publish?id=publish", session: &s})
	if strings.Contains(rec.Body.String(), `"work"`) {
		t.Errorf("work begun for a refused operation: %s", rec.Body.String())
	}
}
