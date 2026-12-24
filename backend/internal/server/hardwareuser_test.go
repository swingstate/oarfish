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

type fakeAccounts struct {
	old  bool
	code brokerclient.Code
	got  []brokerclient.AccountRequest
}

func (f *fakeAccounts) Available() bool { return true }
func (f *fakeAccounts) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	st := brokerclient.Status{Operations: []string{"status"}}
	if !f.old {
		for _, a := range brokerclient.AccountActions {
			st.Operations = append(st.Operations, a.Op())
		}
	}
	return st, brokerclient.CodeSuccess
}
func (f *fakeAccounts) Account(_ context.Context, q brokerclient.AccountRequest, grant, _ string) (*brokerclient.Account, brokerclient.Code, int) {
	if (q.Action == brokerclient.AccountLinked) != (grant == "") {
		return nil, brokerclient.CodeBadRequest, 0
	}
	f.got = append(f.got, q)
	if f.code == brokerclient.CodeRateLimited {
		return nil, f.code, 90
	}
	if f.code != "" {
		return nil, f.code, 0
	}
	return &brokerclient.Account{Name: "anna"}, brokerclient.CodeSuccess, 0
}

func accountsFixture(t *testing.T, fake *fakeAccounts) (*accessFixture, session) {
	t.Helper()
	f := newAccessFixture(t, clock.System())
	f.admin = &fakeAdmin{}
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin),
		WithHardwareUser(&HardwareUser{Broker: fake, NewID: func() string { return "0123456789abcdef" }}))
	return f, f.setupViaAPI()
}

// ORB-ONB-007, ORB-AUTH-006: a look needs the session, everything else the
// administration mode; the record has no name, no key and no password.
func TestHardwareUserRoutes(t *testing.T) {
	const key, secret = "ssh-ed25519 AAAA sentinel-comment", "Sentinel-Password-77"
	fake := &fakeAccounts{}
	f, s := accountsFixture(t, fake)
	post := func(path, body string) req {
		return req{method: http.MethodPost, path: path, body: body, session: &s}
	}
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/account/user", session: &s})
	expect(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"reason":"","name":"anna","made":false`) {
		t.Error(rec.Body.String())
	}
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/account/user"}), http.StatusUnauthorized, "unauthenticated")

	add := post("/api/v1/account/keys", `{"action":"add","key":"`+key+`","password":"`+secret+`"}`)
	for _, q := range []req{post("/api/v1/account/user", `{"action":"users"}`), post("/api/v1/account/user", `{"action":"link","name":"anna"}`),
		post("/api/v1/account/user", `{"action":"create","name":"anna"}`), post("/api/v1/account/user", `{"action":"unlink"}`),
		post("/api/v1/account/keys", `{"action":"list"}`), add} {
		expect(t, f.do(q), http.StatusOK, "")
	}
	if last := fake.got[len(fake.got)-1]; last.Key != key || last.Password != secret {
		t.Errorf("%+v", last)
	}
	for _, q := range []req{post("/api/v1/account/user", `{"action":"keys"}`), post("/api/v1/account/user", `{"action":"linked"}`),
		post("/api/v1/account/keys", `{"action":"key_add"}`), post("/api/v1/account/keys", `{"action":"list","x":1}`)} {
		expect(t, f.do(q), http.StatusBadRequest, "invalid_request")
	}
	fake.code = "account_key_weak"
	expect(t, f.do(add), http.StatusConflict, "account_key_weak")
	fake.code = brokerclient.CodeRateLimited
	expect(t, f.do(add), http.StatusTooManyRequests, "rate_limited")
	fake.code = brokerclient.CodeUnavailable
	expect(t, f.do(add), http.StatusServiceUnavailable, "account_unavailable")
	fake.code = ""
	n := len(fake.got)
	f.admin.closed = true
	expect(t, f.do(add), http.StatusForbidden, "admin_required")
	if len(fake.got) != n {
		t.Error("the broker was asked without the mode")
	}
}

func TestHardwareUserNeedsTheOperations(t *testing.T) {
	f, s := accountsFixture(t, &fakeAccounts{old: true})
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/account/user", session: &s})
	if !strings.Contains(rec.Body.String(), `"reason":"needs_component_set"`) {
		t.Error(rec.Body.String())
	}
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/account/user", body: `{"action":"users"}`, session: &s}), http.StatusServiceUnavailable, "account_unavailable")
}
