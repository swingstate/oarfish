package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
)

type fakeSSH struct {
	ops  []string
	code brokerclient.Code
	got  []brokerclient.SSHRequest
}

func (f *fakeSSH) Available() bool { return true }
func (f *fakeSSH) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	return brokerclient.Status{Operations: f.ops}, brokerclient.CodeSuccess
}
func (f *fakeSSH) SSH(_ context.Context, q brokerclient.SSHRequest, _, _ string) (*brokerclient.SSH, brokerclient.Code, int) {
	f.got = append(f.got, q)
	if f.code != "" {
		return nil, f.code, 0
	}
	return &brokerclient.SSH{Installed: true, Password: "off"}, brokerclient.CodeSuccess, 0
}

func allSSHOps() (ops []string) {
	for _, a := range brokerclient.SSHActions {
		ops = append(ops, a.Op())
	}
	return ops
}

// ORB-NET-010: every change needs the administration mode, and the password
// goes to the broker and into no answer.
func TestSSHAccessRoute(t *testing.T) {
	m := &fakeSSH{ops: allSSHOps()}
	f := newAccessFixture(t, clock.System())
	ad := &fakeAdmin{closed: true}
	f.admin = ad
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin),
		WithSSHAccess(&SSHAccess{Broker: m, NewID: func() string { return "0123456789abcdef" }}))
	s := f.setupViaAPI()
	post := func(body string) req {
		return req{method: http.MethodPost, path: "/api/v1/network/ssh", body: body, session: &s}
	}
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/network/ssh"}), http.StatusUnauthorized, "unauthenticated")
	expect(t, f.do(post(`{"action":"state"}`)), http.StatusForbidden, "admin_required")
	if len(m.got) != 0 {
		t.Fatal("asked the broker without the mode")
	}
	ad.closed = false
	secret := "fake-test-password-1"
	rec := f.do(post(`{"action":"enable","password":"` + secret + `"}`))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), secret) || m.got[0].Password != secret {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
	m.code = "accepted"
	if rec := f.do(post(`{"action":"install","password_login":"off","password":"` + secret + `"}`)); rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"installing":true`) {
		t.Fatalf("install: %d %s", rec.Code, rec.Body)
	}
	m.code = "ssh_no_key"
	expect(t, f.do(post(`{"action":"password_login","password_login":"off"}`)), http.StatusConflict, "ssh_no_key")
	expect(t, f.do(post(`{"action":"remove"}`)), http.StatusBadRequest, "invalid_request")
}
