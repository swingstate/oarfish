package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
)

const loginAddress = "https://login.tailscale.com/a/0123456789abc"

func controlState(t *testing.T, f *accessFixture, s session) controlResponse {
	t.Helper()
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/plugins/control?id=probe", session: &s})
	expect(t, rec, http.StatusOK, "")
	var res controlResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	return res
}

// The daemon is read only with the capability and for an object Oarfish set up
// or uses; a daemon only used is never signed in or out.
func TestControlState(t *testing.T) {
	objects := &fakeObjects{statusCode: brokerclient.CodeSuccess}
	fake := tailscaleFake(t)
	f, s := objectsFixture(t, fake, objects)

	objects.state = host.HostManaged
	if res := controlState(t, f, s); len(res.Actions) != 0 || res.State != "" || objects.statusReads != 0 {
		t.Fatalf("read without the capability: %+v", res)
	}
	fake.granted = []string{capControl}
	for _, state := range []string{host.HostAbsent, host.HostForeign, host.HostDrifted, host.HostUnknown} {
		objects.state = state
		if res := controlState(t, f, s); len(res.Actions) != 0 || objects.statusReads != 0 {
			t.Fatalf("%s: %+v, %d reads", state, res, objects.statusReads)
		}
	}
	for _, c := range []struct {
		object, daemon string
		want           []string
	}{
		{host.HostManaged, "NeedsLogin", []string{"login_start"}},
		{host.HostManaged, "Stopped", []string{"up", "logout"}},
		{host.HostManaged, "Running", []string{"down", "logout"}},
		{host.HostManaged, "NeedsMachineAuth", []string{"down", "logout"}},
		{host.HostManaged, "NoState", []string{}},
		{host.HostInUse, "NeedsLogin", []string{}},
		{host.HostInUse, "Stopped", []string{"up"}},
		{host.HostInUse, "Running", []string{"down"}},
	} {
		objects.state, objects.status = c.object, brokerclient.TailscaleStatus{State: c.daemon}
		if res := controlState(t, f, s); !slices.Equal(res.Actions, c.want) || res.State != c.daemon || res.Code != "success" {
			t.Errorf("%s %s: %+v", c.object, c.daemon, res)
		}
	}
	objects.statusCode = brokerclient.CodeTailscaleDaemonUnreachable
	if res := controlState(t, f, s); res.Code != "tailscale_daemon_unreachable" || res.State != "" || len(res.Actions) != 0 {
		t.Errorf("%+v", res)
	}
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/control?id=probe"}), http.StatusUnauthorized, "unauthenticated")
}

// Every action needs the capability, CSRF and the administration mode, and has
// its own audit record. The connection is recorded once, when it is first read
// as connected. The login address is in the answer and in no record.
func TestControl(t *testing.T) {
	objects := &fakeObjects{code: brokerclient.CodeSuccess, statusCode: brokerclient.CodeSuccess, state: host.HostManaged}
	fake := tailscaleFake(t)
	f, s := objectsFixture(t, fake, objects)
	post := func(action string) req {
		return req{method: http.MethodPost, path: "/api/v1/plugins/control", body: `{"id":"probe","action":"` + action + `"}`, session: &s}
	}
	expect(t, f.do(post("up")), http.StatusConflict, "capability_not_granted")
	fake.granted = []string{capControl}
	r := post("up")
	r.noCSRF = true
	if rec := f.do(r); rec.Code != http.StatusForbidden {
		t.Errorf("without CSRF: %d", rec.Code)
	}
	for _, bad := range []string{`{"id":"probe"}`, `{"id":"probe","action":"set"}`, `{"id":"probe","action":"up","grant":"x"}`} {
		p := post("up")
		p.body = bad
		expect(t, f.do(p), http.StatusBadRequest, "invalid_request")
	}
	f.admin.closed = true
	expect(t, f.do(post("up")), http.StatusForbidden, "admin_required")
	f.admin.closed = false
	if len(objects.controls) != 0 {
		t.Fatalf("reached the root side: %v", objects.controls)
	}

	expect(t, f.do(post("login_start")), http.StatusOK, "")
	objects.status = brokerclient.TailscaleStatus{State: "NeedsLogin", LoginURL: loginAddress}
	if res := controlState(t, f, s); res.LoginURL != loginAddress {
		t.Fatalf("%+v", res)
	}
	objects.status = brokerclient.TailscaleStatus{State: "Running"}
	if controlState(t, f, s).Connected { // no address of the device yet
		t.Fatal("connected without an address")
	}
	objects.status.Addresses = []string{"192.0.2.10"}
	if !controlState(t, f, s).Connected {
		t.Fatal("not connected")
	}
	controlState(t, f, s) // once
	expect(t, f.do(post("down")), http.StatusOK, "")
	controlState(t, f, s) // a disconnect awaits no connection
	expect(t, f.do(post("logout")), http.StatusOK, "")
	if want := []string{"tailscale login_start " + testGrant, "tailscale down " + testGrant, "tailscale logout " + testGrant}; !slices.Equal(objects.controls, want) {
		t.Errorf("%v", objects.controls)
	}
	for code, want := range map[brokerclient.Code]int{
		brokerclient.CodeTailscaleState: http.StatusConflict, brokerclient.CodeHostNotManaged: http.StatusConflict,
		brokerclient.CodeTailscaleLoginURLInvalid: http.StatusConflict, brokerclient.CodeRateLimited: http.StatusTooManyRequests,
		brokerclient.CodeUnavailable: http.StatusServiceUnavailable, brokerclient.CodePluginsDisabled: http.StatusServiceUnavailable,
	} {
		objects.code = code
		if rec := f.do(post("login_start")); rec.Code != want {
			t.Errorf("%s: %d %s", code, rec.Code, rec.Body.String())
		}
	}
	f.audit.Flush()
	got := map[string]int{}
	for _, e := range f.auditLines(t) {
		action, _ := e["action"].(string)
		if !strings.HasPrefix(action, "tailscale_") {
			continue
		}
		got[action]++
		if e["target"] != "plugin/probe" {
			t.Errorf("%v", e)
		}
		line, _ := json.Marshal(e)
		if strings.Contains(string(line), "login.tailscale.com") || strings.Contains(string(line), "192.0.2.10") {
			t.Errorf("an address in the record: %s", line)
		}
	}
	for _, action := range []string{"tailscale_login_started", "tailscale_connected", "tailscale_disconnected", "tailscale_logged_out"} {
		if got[action] != 1 {
			t.Errorf("%s: %d", action, got[action])
		}
	}
	if got["tailscale_failed"] == 0 {
		t.Error("no refusal recorded")
	}
}
