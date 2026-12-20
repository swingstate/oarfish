package server

import (
	"net/http"
	"net/netip"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
	"github.com/swingstate/oarfish/backend/internal/lanset"
	"github.com/swingstate/oarfish/backend/internal/settings"
)

type tailnetStub struct {
	reason string
	grants []string
	closes int
}

func (s *tailnetStub) Available() error {
	if s.reason != "" {
		return &lanset.UnavailableError{Reason: s.reason}
	}
	return nil
}
func (s *tailnetStub) Open(grant string) error { s.grants = append(s.grants, grant); return nil }
func (s *tailnetStub) Close() error            { s.closes++; return nil }

type tailnetFixture struct {
	*settingsFixture
	tn   *tailnetStub
	tail http.Handler // the handler of a tailnet listener
}

// newTailnetFixture is the settings fixture with LAN on, the tailnet part and
// a tailnet listener.
func newTailnetFixture(t *testing.T) *tailnetFixture {
	t.Helper()
	c := clocktest.New()
	a := newTestAuth(t, c)
	l, err := audit.Open(a.stateDir, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(a.stateDir, settings.Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	st, tn := &netStub{}, &tailnetStub{}
	ctl, err := lanset.Open(lanset.Config{StateDir: a.stateDir, Clock: c, Net: st, Tailnet: tn, Audit: l.Record})
	if err != nil {
		t.Fatal(err)
	}
	adm := &fakeAdmin{}
	f := &laneFixture{t: t, clock: c, auth: a, audit: l, lanes: LANStatus{Addresses: []string{"192.0.2.7"}}}
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Oarfish</title>")}}
	f.base = NewHandler(assets, WithAuth(a.m), WithAudit(l), WithDevice(fakeDevice{id: "generic"}), WithAdmin(adm), WithSettings(ctl),
		WithLAN(func() LANStatus { return f.lanes }),
		WithTailnetInfo(func(*http.Request) TailnetInfo {
			return TailnetInfo{Reason: tn.reason, Addresses: []string{"100.64.0.7"}}
		}))
	f.lan = OnLAN(f.base, LANListener{Addr: netip.MustParseAddr("192.0.2.7"), Port: "8484", Hostname: func() string { return "oarfish-test" }})
	tail := OnLAN(f.base, LANListener{Addr: netip.MustParseAddr("100.64.0.7"), Port: "8484", Tailnet: true})
	f.setup()
	return &tailnetFixture{settingsFixture: &settingsFixture{laneFixture: f, ctl: ctl, admin: adm, net: st}, tn: tn, tail: tail}
}

// ADR 0012 A6 T-5 over HTTP: on needs the administration mode, passes the
// grant on and waits; the view shows the state, the reason and the addresses.
func TestSettingsTailnetOn(t *testing.T) {
	f := newTailnetFixture(t)
	s := f.loopbackSession()
	v := settingsView_(t, f.send(s, false, http.MethodGet, settingsPath, ""))
	if v.Tailnet == nil || v.Tailnet.State != "off" || v.Tailnet.Reason != "" || len(v.Tailnet.Addresses) != 0 || !v.Tailnet.OffAvailable {
		t.Fatalf("view %+v", v.Tailnet)
	}
	f.admin.closed = true
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_tailnet","tailnet":"on"}`), http.StatusForbidden, "admin_required")
	f.admin.closed = false
	rec := f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_tailnet","tailnet":"on"}`)
	expect(t, rec, http.StatusOK, "")
	v = settingsView_(t, rec)
	if v.Tailnet.State != "on" || v.Pending == nil || v.Pending.Kind != "tailnet_on" || len(v.Tailnet.Addresses) != 1 {
		t.Fatalf("view %+v %+v", v.Tailnet, v.Pending)
	}
	if len(f.tn.grants) != 1 || f.tn.grants[0] == "" {
		t.Errorf("grants %v", f.tn.grants)
	}
	// LAN off is refused while tailnet access is on.
	expect(t, f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`), http.StatusOK, "")
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"off"}`), http.StatusConflict, "tailnet_on")
}

// Off is refused over the tailnet and applied at once elsewhere; a reason
// refuses on.
func TestSettingsTailnetOffAndReason(t *testing.T) {
	f := newTailnetFixture(t)
	s := f.loopbackSession()
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_tailnet","tailnet":"on"}`), http.StatusOK, "")
	expect(t, f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`), http.StatusOK, "")
	// Over the tailnet listener: a session that came that way cannot switch
	// it off, and the view says so.
	ts := sessionOf(t, f.login(lr{h: f.tail, remote: "100.64.0.9", host: "100.64.0.7:8484"}, testPassword))
	tailReq := func(method, body string) lr {
		return lr{h: f.tail, remote: "100.64.0.9", host: "100.64.0.7:8484", method: method, path: settingsPath, body: body,
			cookies: []*http.Cookie{{Name: cookieNameTLS, Value: ts.token}}, header: map[string]string{csrfHeader: ts.csrf}}
	}
	if v := settingsView_(t, f.do(tailReq(http.MethodGet, ""))); !v.Tailnet.FromTailnet || v.Tailnet.OffAvailable || !v.FromLAN {
		t.Errorf("view over the tailnet %+v", v.Tailnet)
	}
	expect(t, f.do(tailReq(http.MethodPost, `{"op":"set_tailnet","tailnet":"off"}`)), http.StatusConflict, "path_required")
	rec := f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_tailnet","tailnet":"off"}`)
	expect(t, rec, http.StatusOK, "")
	if v := settingsView_(t, rec); v.Tailnet.State != "off" || v.Pending != nil || f.tn.closes != 1 {
		t.Fatalf("view %+v %+v closes %d", v.Tailnet, v.Pending, f.tn.closes)
	}
	f.tn.reason = "not_managed"
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_tailnet","tailnet":"on"}`), http.StatusConflict, "tailnet_unavailable")
	if v := settingsView_(t, f.send(s, false, http.MethodGet, settingsPath, "")); v.Tailnet.Reason != "not_managed" {
		t.Errorf("reason %q", v.Tailnet.Reason)
	}
	for _, body := range []string{`{"op":"set_tailnet"}`, `{"op":"set_tailnet","tailnet":"yes"}`, `{"op":"set_lan","tailnet":"on"}`, `{"op":"set_tailnet","tailnet":"on","lan":"on"}`} {
		expect(t, f.send(s, false, http.MethodPost, settingsPath, body), http.StatusBadRequest, "invalid_request")
	}
}

// Without the part, the view has no tailnet and the operation is unknown.
func TestSettingsWithoutTailnet(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	if v := settingsView_(t, f.send(s, false, http.MethodGet, settingsPath, "")); v.Tailnet != nil {
		t.Errorf("tailnet %+v", v.Tailnet)
	}
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_tailnet","tailnet":"on"}`), http.StatusBadRequest, "invalid_request")
}
