package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/ownsvc"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"

	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/clock"
)

// containerCalls has another name than its method Containers, which an
// embedded field of that name would hide.
type containerCalls interface{ Containers }

// podmanObjects adds the containers to the fake objects.
type podmanObjects struct {
	fakeObjects
	containerCalls
}

func (*podmanObjects) Object(_ context.Context, ref string) (host.Object, bool) {
	return host.Object{Ref: ref, State: host.HostManaged}, ref == host.RefPodman
}

type fakeOwn struct {
	answer  ownsvc.Answer
	code    brokerclient.Code
	asked   []string
	created []string
	removed []string
}

func (f *fakeOwn) Ask(_ context.Context, op string, in []byte, grant, _ string) ownsvc.Answer {
	f.asked = append(f.asked, op+" "+string(in))
	return f.answer
}
func (f *fakeOwn) OwnStart(context.Context, string, string, string) brokerclient.Code { return f.code }
func (f *fakeOwn) OwnCreate(_ context.Context, plan, _, _ string) brokerclient.Code {
	f.created = append(f.created, plan)
	return f.code
}
func (f *fakeOwn) RegistryList(context.Context, string) ([]brokerclient.Registry, brokerclient.Code) {
	return []brokerclient.Registry{{ID: strings.Repeat("a", 32), Registry: "ghcr.io", User: "someone"}}, brokerclient.CodeSuccess
}
func (f *fakeOwn) RegistryRemove(_ context.Context, id, _, _ string) brokerclient.Code {
	f.removed = append(f.removed, id)
	return f.code
}

func ownFixture(t *testing.T, granted ...string) (*accessFixture, session, *fakeOwn, *podmanObjects) {
	t.Helper()
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := manifest.BuiltinFiles("containers")
	m, err := manifest.Decode(b.Manifest, b.Texts, v, manifest.Product)
	if err != nil {
		t.Fatal(err)
	}
	own, objects := &fakeOwn{}, &podmanObjects{}
	f := newAccessFixture(t, clock.System())
	f.admin = &fakeAdmin{}
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin),
		WithPlugins(&containersHost{fakePluginHost{m: m, state: pluginhost.StateActive, system: pluginhost.SystemOK}, granted}),
		WithHostObjects(objects), WithOwn(&Own{Asker: own, Broker: own}), func(c *config) { c.operationPoll = 5 * time.Millisecond })
	return f, f.setupViaAPI(), own, objects
}

// containersHost answers the one plugin under its own id.
type containersHost struct {
	fakePluginHost
	granted []string
}

func (h *containersHost) Plugin(id string) (pluginhost.Plugin, bool) {
	return pluginhost.Plugin{ID: id, State: h.state, Manifest: h.m, Granted: h.granted}, id == "containers"
}

const (
	ownSecret = "s3cret-Value-42"
	ownBody   = `{"name":"web","image":"nginx","memory_mb":128,"log_mb":0,"min_free_gb":0,"ports":[{"host":8090,"inside":80,"proto":"tcp"}],"env":[{"name":"P","value":"` + ownSecret + `"}]}`
)

func TestOwnRoutes(t *testing.T) {
	f, s, own, objects := ownFixture(t, "container.read", "container.create", "registry.credentials")
	post := func(path, body string) req {
		return req{method: http.MethodPost, path: "/api/v1/apps/" + path, body: body, session: &s}
	}
	id := strings.Repeat("b", 64)
	own.answer = ownsvc.Answer{Code: brokerclient.CodeSuccess, Plan: &ownsvc.Plan{ID: id, Registry: "docker.io", Image: "docker.io/library/nginx:latest"}}
	rec := f.do(post("own/plan", ownBody))
	expect(t, rec, http.StatusOK, "")
	if strings.Contains(rec.Body.String(), ownSecret) || !strings.Contains(rec.Body.String(), id) {
		t.Errorf("answer %s", rec.Body.String())
	}
	if len(own.asked) != 1 || !strings.Contains(own.asked[0], `"image":"docker.io/library/nginx:latest"`) || !strings.Contains(own.asked[0], `"log_mb":5,"min_free_gb":2`) {
		t.Fatalf("asked %v", own.asked)
	}
	for _, bad := range []string{
		strings.Replace(ownBody, `"name":"web"`, `"name":"web","privileged":true`, 1),
		strings.Replace(ownBody, "8090", "443", 1),
		strings.Replace(ownBody, "8090", "8484", 1),
		`{}`, `[]`,
	} {
		expect(t, f.do(post("own/plan", bad)), http.StatusBadRequest, "")
	}
	expect(t, f.do(post("own/plan", strings.Replace(ownBody, `"nginx"`, `"--privileged"`, 1))), http.StatusBadRequest, "image_name_invalid")
	if len(own.asked) != 1 {
		t.Errorf("a bad description was passed on: %v", own.asked)
	}
	own.answer = ownsvc.Answer{Code: "image_not_found"}
	expect(t, f.do(post("own/plan", ownBody)), http.StatusConflict, "image_not_found")

	own.code, objects.operationCode = brokerclient.CodeAccepted, brokerclient.CodeSuccess
	objects.operation = brokerclient.Operation{Name: "containers.own_create", Done: true, Result: brokerclient.CodeSuccess}
	expect(t, f.do(post("own/create", `{"plan":"../x"}`)), http.StatusBadRequest, "invalid_request")
	expect(t, f.do(post("own/create", `{"plan":"`+id+`"}`)), http.StatusOK, "")

	own.answer = ownsvc.Answer{Code: brokerclient.CodeSuccess}
	expect(t, f.do(post("registries", `{"registry":"ghcr.io","user":"someone","token":"`+ownSecret+`"}`)), http.StatusOK, "")
	expect(t, f.do(post("registries", `{"registry":"127.0.0.1","user":"someone","token":"x"}`)), http.StatusBadRequest, "")
	own.code = brokerclient.CodeSuccess
	expect(t, f.do(post("registries/remove", `{"id":"`+strings.Repeat("a", 32)+`"}`)), http.StatusOK, "")
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/apps/registries", session: &s}), http.StatusOK, "")

	f.admin.closed = true
	asked := len(own.asked)
	for _, r := range []req{post("own/plan", ownBody), post("own/folders", `{}`), post("own/create", `{"plan":"`+id+`"}`),
		post("registries", `{"registry":"ghcr.io","user":"a","token":"b"}`), post("registries/remove", `{"id":"`+strings.Repeat("a", 32)+`"}`)} {
		expect(t, f.do(r), http.StatusForbidden, "admin_required")
		r.noCSRF = true
		if rec := f.do(r); rec.Code != http.StatusForbidden {
			t.Errorf("without CSRF: %d", rec.Code)
		}
	}
	if len(own.asked) != asked || len(own.created) != 1 || len(own.removed) != 1 {
		t.Error("something ran without the administration mode")
	}

	// The end of the operation is recorded by the follower, just after it asked.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		objects.mu.Lock()
		followed := objects.asked > 0
		objects.mu.Unlock()
		if followed || time.Now().After(end) {
			break
		}
	}
	time.Sleep(200 * time.Millisecond)
	seen := map[string]bool{}
	for _, e := range f.auditLines(t) { // closes the record
		seen[e["action"].(string)] = true
		for _, v := range e {
			if text, ok := v.(string); ok && (strings.Contains(text, ownSecret) || strings.Contains(text, "ghcr")) {
				t.Errorf("the record holds %q", text)
			}
		}
	}
	if !seen["container_deployed"] || !seen["registry_added"] || !seen["registry_removed"] {
		t.Errorf("record %v", seen)
	}
}

// The right to set up apps of the list is not the right for own containers.
func TestOwnNeedsItsCapability(t *testing.T) {
	f, s, own, _ := ownFixture(t, "container.read", "container.deploy")
	for path, body := range map[string]string{"own/plan": ownBody, "own/folders": `{}`, "registries": `{"registry":"ghcr.io","user":"a","token":"b"}`} {
		expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/apps/" + path, body: body, session: &s}), http.StatusConflict, "capability_not_granted")
	}
	if len(own.asked) != 0 {
		t.Errorf("asked %v", own.asked)
	}
}
