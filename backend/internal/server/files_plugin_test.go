package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/files/filestest"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// ADR 0017 A4: while the plugin Files is off, every route of Files and of the
// network shares is refused before the broker is asked. The table of the routes
// is read, so that a new route cannot be forgotten.
func TestFilesRoutesNeedThePlugin(t *testing.T) {
	shares := &fakeShares{}
	asked := 0
	f := newAccessFixture(t, clock.System())
	b := &filestest.Broker{Dir: t.TempDir(), Operations: []string{"files.roots", "files.list", "files.view", "files.read"}}
	src := b.Service()
	t.Cleanup(src.Close)
	on := false
	opts := []Option{WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(&fakeAdmin{}), WithFiles(src),
		WithShares(&Shares{Broker: shares, NewID: func() string { return "0123456789abcdef" }}),
		WithFilesActive(func(context.Context) bool { asked++; return on })}
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("x")}}, opts...)
	s := f.setupViaAPI()

	routes := 0
	for path, rt := range apiRoutes(config{}, &authAPI{}) {
		if path == "/api/v1/files" || !strings.HasPrefix(path, "/api/v1/files/") && !strings.HasPrefix(path, "/api/v1/shares") {
			continue
		}
		for method, ep := range rt.endpoints {
			routes++
			q := req{method: method, path: path, session: &s}
			if strings.HasSuffix(path, "/") {
				q.path += strings.Repeat("a", 32)
			}
			if stateChanging(method) {
				q.body = "{}"
			}
			if ep.content {
				q.contentType = "application/octet-stream"
			}
			expect(t, f.do(q), http.StatusConflict, "plugin_inactive")
		}
	}
	if routes < 14 || asked < routes {
		t.Errorf("%d routes, asked %d times", routes, asked)
	}
	if len(b.Writes()) != 0 || len(shares.asked) != 0 {
		t.Error("the broker was asked")
	}
	available := func() string {
		return f.do(req{method: http.MethodGet, path: "/api/v1/files", session: &s}).Body.String()
	}
	if got := available(); !strings.Contains(got, `"available":false`) {
		t.Errorf("off: %s", got)
	}
	on = true
	if got := available(); !strings.Contains(got, `"available":true`) {
		t.Errorf("on: %s", got)
	}
	// Without the question the plugin counts as off.
	f.handler = NewHandler(fstest.MapFS{}, opts[:len(opts)-1]...)
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/shares", session: &s}), http.StatusConflict, "plugin_inactive")
}

// The broker's refusal reaches the page as the same code: the service may still
// think that the plugin is on.
func TestFilesRefusedByTheBroker(t *testing.T) {
	f := newFilesFixture(t, nil)
	for _, code := range []brokerclient.Code{brokerclient.CodePluginInactive, brokerclient.CodePluginsDisabled, brokerclient.CodeCapabilityNotGranted} {
		f.broker.Answer = func(filestest.Call) brokerclient.FilesAnswer { return brokerclient.FilesAnswer{Code: code} }
		r := f.do(f.s, http.MethodPost, "/api/v1/files/list", `{"root":"home","path":""}`)
		if got := body(t, r); r.StatusCode != http.StatusConflict || !strings.Contains(got, `"code":"plugin_inactive"`) {
			t.Errorf("%s: %d %s", code, r.StatusCode, got)
		}
	}
}

type filesPluginHost struct {
	*fakePluginHost
	shares *fakeShares
	at     int // the changes of shares when the plugin was changed
}

func (f *filesPluginHost) Plugin(id string) (pluginhost.Plugin, bool) {
	p := f.plugin()
	p.ID = "files"
	return p, id == "files"
}

func (f *filesPluginHost) Manage(ctx context.Context, id, op, grant string) brokerclient.Code {
	f.at = len(f.shares.asked)
	return f.fakePluginHost.Manage(ctx, id, op, grant)
}

// Switching Files off stops what runs and disconnects the shares first, while the
// plugin still may. A share in use stays, is named, and does not keep Files on.
func TestSwitchingFilesOff(t *testing.T) {
	for _, op := range []string{pluginhost.ManageDeactivate, pluginhost.ManageRemove, pluginhost.ManageRemoveKeep} {
		shares := &fakeShares{inUse: "busy", list: []brokerclient.Share{
			{ID: "1", Name: "nas", Mounted: true}, {ID: "2", Name: "busy", Mounted: true}, {ID: "3", Name: "off"}}}
		host := &filesPluginHost{fakePluginHost: newFakePlugins(t), shares: shares}
		f := newAccessFixture(t, clock.System())
		admin := &fakeAdmin{}
		b := &filestest.Broker{Dir: t.TempDir()}
		src := b.Service()
		t.Cleanup(src.Close)
		on := true
		f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("x")}}, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(admin), WithPlugins(host), WithFiles(src),
			WithFilesActive(func(context.Context) bool { return on }),
			WithShares(&Shares{Broker: shares, NewID: func() string { return "0123456789abcdef" }, Probe: func(context.Context, string) error { return nil }}))
		s := f.setupViaAPI()
		manage := func(op string) (int, string) {
			r := f.do(req{method: http.MethodPost, path: "/api/v1/plugins/manage", session: &s, body: `{"id":"files","op":"` + op + `"}`})
			return r.Code, r.Body.String()
		}

		admin.closed = true
		if code, _ := manage(op); code != http.StatusForbidden || len(shares.asked) != 0 {
			t.Fatalf("%s without the administration mode: %d %v", op, code, shares.asked)
		}
		admin.closed = false
		code, raw := manage(op)
		var out struct {
			Shares *sharesLeft `json:"shares"`
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil || code != http.StatusOK || out.Shares == nil || !out.Shares.Known || !slices.Equal(out.Shares.Connected, []string{"busy"}) {
			t.Fatalf("%s: %d %s", op, code, raw)
		}
		// nas, busy twice (its user may be leaving), and off, which would come
		// back at the next start.
		if len(shares.asked) != 4 || host.at != 4 || !strings.HasPrefix(shares.asked[3], "unmount 3 ") {
			t.Errorf("%s: %v, the plugin was changed after %d", op, shares.asked, host.at)
		}
		if len(host.manage) != 1 {
			t.Errorf("%s: %v", op, host.manage)
		}
		var said []string
		f.audit.Close()
		for _, l := range readLines(t, f.auth.stateDir, audit.FileName) {
			if a := l["action"].(string); strings.HasPrefix(a, "share_") {
				said = append(said, a+" "+l["result"].(string))
			}
		}
		if len(said) != 3 || strings.Contains(strings.Join(said, " "), "nas") {
			t.Errorf("%s: audit %v", op, said)
		}
	}
}

// Nothing of Files is touched when another plugin is switched off, when Files is
// off already, or when it is switched on; a list that cannot be read is said.
func TestSwitchingOffOnlyTouchesFilesWhenOn(t *testing.T) {
	shares := &fakeShares{code: brokerclient.CodeInternal}
	host := &filesPluginHost{fakePluginHost: newFakePlugins(t), shares: shares}
	f := newAccessFixture(t, clock.System())
	on := false
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("x")}}, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(&fakeAdmin{}), WithPlugins(host),
		WithFilesActive(func(context.Context) bool { return on }),
		WithShares(&Shares{Broker: shares, NewID: func() string { return "0123456789abcdef" }}))
	s := f.setupViaAPI()
	for _, c := range []struct {
		op, want string
		on       bool
	}{
		{pluginhost.ManageDeactivate, "", false},
		{pluginhost.ManageActivate, "", true},
		{pluginhost.ManageDeactivate, `"shares":{"known":false,"connected":[]}`, true},
	} {
		on = c.on
		r := f.do(req{method: http.MethodPost, path: "/api/v1/plugins/manage", session: &s, body: `{"id":"files","op":"` + c.op + `"}`})
		if got := r.Body.String(); r.Code != http.StatusOK || strings.Contains(got, `"shares"`) != (c.want != "") || !strings.Contains(got, c.want) {
			t.Errorf("%s, on %v: %d %s", c.op, c.on, r.Code, got)
		}
	}
	if len(shares.asked) != 0 {
		t.Errorf("%v", shares.asked)
	}
}
