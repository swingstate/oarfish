package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
	"github.com/swingstate/oarfish/backend/internal/lanset"
)

// TR1c-3 over HTTP: the settings routes, the probe path of ADR 0012 N9 and
// /readyz. Documentation addresses and fake names only.

type netStub struct {
	mu    sync.Mutex
	calls []string
}

func (n *netStub) add(s string) { n.mu.Lock(); n.calls = append(n.calls, s); n.mu.Unlock() }
func (n *netStub) Enable() error {
	n.add("enable")
	return nil
}
func (n *netStub) Disable()            { n.add("disable") }
func (n *netStub) OwnCA() bool         { return false }
func (n *netStub) SetOwnCA(bool) error { n.add("ownca"); return nil }
func (n *netStub) NewKey() error       { n.add("newkey"); return nil }
func (n *netStub) KeepKey() error      { n.add("keepkey"); return nil }
func (n *netStub) RestoreKey() error   { n.add("restorekey"); return nil }

type settingsFixture struct {
	*laneFixture
	ctl   *lanset.Controller
	admin *fakeAdmin
	net   *netStub
}

func newSettingsFixture(t *testing.T) *settingsFixture {
	t.Helper()
	c := clocktest.New()
	a := newTestAuth(t, c)
	l, err := audit.Open(a.stateDir, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := &netStub{}
	ctl, err := lanset.Open(lanset.Config{StateDir: a.stateDir, Clock: c, Net: st, Audit: l.Record})
	if err != nil {
		t.Fatal(err)
	}
	adm := &fakeAdmin{}
	f := &laneFixture{t: t, clock: c, auth: a, audit: l, lanes: LANStatus{Addresses: []string{"192.0.2.7"}}}
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Oarfish</title>")}}
	f.base = NewHandler(assets, WithAuth(a.m), WithAudit(l), WithDevice(fakeDevice{id: "generic"}), WithAdmin(adm), WithSettings(ctl), WithLAN(func() LANStatus { return f.lanes }))
	f.lan = OnLAN(f.base, LANListener{Addr: netip.MustParseAddr("192.0.2.7"), Port: "8484", Hostname: func() string { return "oarfish-test" }})
	f.setup()
	return &settingsFixture{laneFixture: f, ctl: ctl, admin: adm, net: st}
}

// loopbackSession and lanSession sign in once over each kind of listener.
func (f *settingsFixture) loopbackSession() session {
	f.t.Helper()
	rec := f.do(lr{h: f.base, method: http.MethodPost, path: "/api/v1/session", body: loginBody(testUser, testPassword)})
	var s session
	if c := cookieNamed(rec, cookieName); c != nil {
		s.token = c.Value
	}
	var b sessionResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	s.csrf = b.CSRFToken
	if s.token == "" || s.csrf == "" {
		f.t.Fatalf("no loopback session: %d %s", rec.Code, rec.Body)
	}
	return s
}

func (f *settingsFixture) lanSession() session {
	f.t.Helper()
	return sessionOf(f.t, f.login(lr{}, testPassword))
}

// send calls a settings route with a session over the loopback or LAN listener.
func (f *settingsFixture) send(s session, overLAN bool, method, path, body string) *httptest.ResponseRecorder {
	r := lr{method: method, path: path, body: body, header: map[string]string{csrfHeader: s.csrf}}
	if overLAN {
		r.cookies = []*http.Cookie{{Name: cookieNameTLS, Value: s.token}}
	} else {
		r.h = f.base
		r.cookies = []*http.Cookie{{Name: cookieName, Value: s.token}}
	}
	return f.do(r)
}

func settingsView_(t *testing.T, rec *httptest.ResponseRecorder) settingsView {
	t.Helper()
	var v settingsView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return v
}

const settingsPath = "/api/v1/settings"

func TestSettingsRoutesNeedASessionAndTheCSRFLayers(t *testing.T) {
	f := newSettingsFixture(t)
	body := `{"op":"set_lan","lan":"on"}`
	expect(t, f.do(lr{h: f.base, method: http.MethodGet, path: settingsPath}), http.StatusUnauthorized, "unauthenticated")
	expect(t, f.do(lr{h: f.base, method: http.MethodPost, path: settingsPath, body: body}), http.StatusUnauthorized, "unauthenticated")
	s := f.loopbackSession()
	// No CSRF header.
	rec := f.do(lr{h: f.base, method: http.MethodPost, path: settingsPath, body: body, cookies: []*http.Cookie{{Name: cookieName, Value: s.token}}})
	expect(t, rec, http.StatusForbidden, "csrf_failed")
	// A wrong Origin.
	rec = f.do(lr{h: f.base, method: http.MethodPost, path: settingsPath, body: body,
		cookies: []*http.Cookie{{Name: cookieName, Value: s.token}}, header: map[string]string{csrfHeader: s.csrf, "Origin": "http://evil.example"}})
	expect(t, rec, http.StatusForbidden, "origin_rejected")
	// A form content type.
	rec = f.do(lr{h: f.base, method: http.MethodPost, path: settingsPath, body: body,
		cookies: []*http.Cookie{{Name: cookieName, Value: s.token}}, header: map[string]string{csrfHeader: s.csrf, "Content-Type": "text/plain"}})
	expect(t, rec, http.StatusUnsupportedMediaType, "unsupported_media_type")
	if len(f.net.calls) != 0 {
		t.Fatalf("a refused request reached the network: %v", f.net.calls)
	}
}

func TestSettingsChangeNeedsTheAdministrationMode(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	f.admin.closed = true
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"on"}`), http.StatusForbidden, "admin_required")
	expect(t, f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`), http.StatusForbidden, "admin_required")
	if len(f.net.calls) != 0 || f.ctl.State().LAN {
		t.Fatal("nothing may change without the mode")
	}
	// Reading needs no mode.
	expect(t, f.send(s, false, http.MethodGet, settingsPath, ""), http.StatusOK, "")
}

func TestSettingsBodiesAreStrict(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	for name, body := range map[string]string{
		"empty object":      `{}`,
		"unknown op":        `{"op":"reset"}`,
		"lan without op":    `{"lan":"on"}`,
		"set_lan no value":  `{"op":"set_lan"}`,
		"bad value":         `{"op":"set_lan","lan":"yes"}`,
		"upper case":        `{"op":"set_lan","lan":"ON"}`,
		"null value":        `{"op":"set_lan","lan":null}`,
		"bool value":        `{"op":"set_lan","lan":true}`,
		"extra member":      `{"op":"set_lan","lan":"on","x":1}`,
		"cert with lan":     `{"op":"new_certificate","lan":"on"}`,
		"trailing":          `{"op":"set_lan","lan":"on"} {}`,
		"not json":          `lan=on`,
		"array":             `[]`,
		"no body":           ``,
		"too large":         `{"op":"set_lan","lan":"` + strings.Repeat("a", 2<<10) + `"}`,
		"duplicate op kind": `{"op":["set_lan"],"lan":"on"}`,
	} {
		rec := f.send(s, false, http.MethodPost, settingsPath, body)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	expect(t, f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{"x":1}`), http.StatusBadRequest, "invalid_request")
	if len(f.net.calls) != 0 {
		t.Fatalf("a bad body reached the network: %v", f.net.calls)
	}
	// Methods the routes do not have.
	expect(t, f.send(s, false, http.MethodPut, settingsPath, `{}`), http.StatusMethodNotAllowed, "method_not_allowed")
	expect(t, f.send(s, false, http.MethodGet, settingsPath+"/confirm", ``), http.StatusMethodNotAllowed, "method_not_allowed")
}

func TestLANOnThenConfirmOverTheLAN(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	rec := f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"on"}`)
	expect(t, rec, http.StatusOK, "")
	v := settingsView_(t, rec)
	if v.LAN != "on" || v.Pending == nil || v.Pending.Kind != "lan_on" || v.Pending.WindowSeconds != 180 || v.Pending.RemainingSeconds != 180 {
		t.Fatalf("view = %+v %+v", v, v.Pending)
	}
	// A second change while one waits.
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"new_certificate"}`), http.StatusConflict, "change_pending")
	f.clock.Advance(time.Minute)
	if v := settingsView_(t, f.send(s, false, http.MethodGet, settingsPath, "")); v.Pending == nil || v.Pending.RemainingSeconds != 120 {
		t.Fatalf("pending after a minute = %+v", v.Pending)
	}
	// The confirmation arrives over the new path: the LAN listener.
	ls := f.lanSession()
	rec = f.send(ls, true, http.MethodPost, settingsPath+"/confirm", `{}`)
	expect(t, rec, http.StatusOK, "")
	if v := settingsView_(t, rec); v.Pending != nil || v.LAN != "on" || !v.FromLAN || v.LANOffAvailable {
		t.Fatalf("view after confirm = %+v", v)
	}
	f.clock.Advance(5 * time.Minute) // far past the window, inside the idle time of a session
	if !f.ctl.State().LAN {
		t.Fatal("a confirmed change must stay")
	}
	expect(t, f.send(ls, true, http.MethodPost, settingsPath+"/confirm", `{}`), http.StatusConflict, "nothing_pending")
}

func TestUnconfirmedChangeIsTakenBackAndShownAsANotice(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"on"}`), http.StatusOK, "")
	f.clock.Advance(lanset.Window)
	v := settingsView_(t, f.send(s, false, http.MethodGet, settingsPath, ""))
	if v.LAN != "off" || v.Pending != nil || v.Notice == nil || v.Notice.Kind != "lan_on" {
		t.Fatalf("view = %+v %+v", v, v.Notice)
	}
	rec := f.send(s, false, http.MethodDelete, settingsPath+"/notice", ``)
	expect(t, rec, http.StatusOK, "")
	if v := settingsView_(t, rec); v.Notice != nil {
		t.Fatal("the notice must be gone")
	}
}

func TestLANOffIsRefusedFromALANSessionAndAllowedFromLoopback(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"on"}`), http.StatusOK, "")
	expect(t, f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`), http.StatusOK, "")
	f.net.calls = nil
	ls := f.lanSession()
	if v := settingsView_(t, f.send(ls, true, http.MethodGet, settingsPath, "")); v.LANOffAvailable || !v.FromLAN {
		t.Fatalf("a LAN session must be told that LAN off is not offered: %+v", v)
	}
	expect(t, f.send(ls, true, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"off"}`), http.StatusConflict, "path_required")
	if len(f.net.calls) != 0 || !f.ctl.State().LAN {
		t.Fatalf("a refused LAN off must change nothing: %v", f.net.calls)
	}
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"off"}`), http.StatusOK, "")
	expect(t, f.send(ls, true, http.MethodPost, settingsPath+"/confirm", `{}`), http.StatusConflict, "path_required")
	expect(t, f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`), http.StatusOK, "")
}

func TestNewCertificateRoute(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"new_certificate"}`), http.StatusConflict, "lan_off")
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"on"}`), http.StatusOK, "")
	expect(t, f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`), http.StatusOK, "")
	f.net.calls = nil
	rec := f.send(s, false, http.MethodPost, settingsPath, `{"op":"new_certificate"}`)
	expect(t, rec, http.StatusOK, "")
	if v := settingsView_(t, rec); v.Pending == nil || v.Pending.Kind != "certificate" {
		t.Fatalf("view = %+v", v)
	}
	f.clock.Advance(lanset.Window)
	if strings.Join(f.net.calls, ",") != "newkey,restorekey" {
		t.Fatalf("calls = %v", f.net.calls)
	}
}

func TestSettingsAuditNamesTheSetting(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	f.admin.closed = true
	f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`) // nothing waits
	f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"on"}`)
	f.send(s, false, http.MethodPost, settingsPath, `{"op":"new_certificate"}`)
	f.admin.closed = false
	f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"on"}`)
	f.admin.closed = true
	f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`)
	f.admin.closed = false
	f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`)
	f.send(s, false, http.MethodPost, settingsPath, `{"op":"new_certificate"}`)
	f.clock.Advance(lanset.Window)
	f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_update_notice","update_notice":"off"}`)
	f.send(s, false, http.MethodDelete, settingsPath+"/notice", "") // no entry
	f.audit.Flush()
	var got []string
	for _, m := range readLines(t, f.auth.stateDir, audit.FileName) {
		if target := m["target"].(string); strings.HasPrefix(target, "settings") {
			got = append(got, m["action"].(string)+" "+target+" "+m["result"].(string))
		}
	}
	want := []string{
		"setting_confirmed settings admin_required",
		"setting_changed settings/lan admin_required",
		"setting_changed settings/certificate admin_required",
		"setting_changed settings/lan success",
		"setting_confirmed settings/lan admin_required",
		"setting_confirmed settings/lan success",
		"setting_changed settings/certificate success",
		"setting_rolled_back settings/certificate rolled_back",
		"setting_changed settings/update_notice success",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("audit:\n%q\nwant:\n%q", got, want)
	}
}

func TestSettingsWithoutAControllerAreUnavailable(t *testing.T) {
	f := newLaneFixture(t)
	f.setup()
	rec := f.login(lr{h: f.base}, testPassword)
	var b sessionResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	c := cookieNamed(rec, cookieName)
	rec = f.do(lr{h: f.base, path: settingsPath, cookies: []*http.Cookie{c}})
	expect(t, rec, http.StatusServiceUnavailable, "settings_unavailable")
}

// ---- the probe path (D-C115 item 2) -----------------------------------------

func TestEmptyObjectProbeHasNoSideEffects(t *testing.T) {
	f := newSettingsFixture(t)
	f.audit.Flush()
	mainBefore := len(readLines(t, f.auth.stateDir, audit.FileName))
	hashesBefore := f.auth.m.HashRuns()
	for i := 0; i < 60; i++ { // far more than any lane lets through
		rec := f.do(lr{method: http.MethodPost, path: "/api/v1/session", body: `{}`})
		expect(t, rec, http.StatusBadRequest, "invalid_request")
		if len(rec.Result().Cookies()) != 0 {
			t.Fatalf("the probe set a cookie: %v", rec.Result().Cookies())
		}
	}
	rec := f.do(lr{h: f.base, method: http.MethodPost, path: "/api/v1/session", body: `{}`})
	expect(t, rec, http.StatusBadRequest, "invalid_request")
	if n := f.auth.m.HashRuns() - hashesBefore; n != 0 {
		t.Fatalf("the probe made %d hashes", n)
	}
	f.audit.Flush()
	if n := len(readLines(t, f.auth.stateDir, audit.FileName)); n != mainBefore {
		t.Fatalf("the probe wrote %d entries to the main ring", n-mainBefore)
	}
	if n := len(readLines(t, f.auth.stateDir, audit.RejectedFileName)); n != 0 {
		t.Fatalf("the probe wrote %d entries to the second ring", n)
	}
	// It used no limiter slot: the same source signs in at once afterwards, and
	// so does a source that sent no probe.
	expect(t, f.login(lr{}, testPassword), http.StatusOK, "")
}

func TestOnlyTheEmptyObjectIsTheProbe(t *testing.T) {
	f := newSettingsFixture(t)
	before := f.auth.m.HashRuns()
	for name, body := range map[string]string{
		"user only":      `{"username":"nobody"}`,
		"password only":  `{"password":"x"}`,
		"both empty":     `{"username":"","password":""}`,
		"wrong password": loginBody(testUser, "wrong-sentinel-pw"),
	} {
		rec := f.do(lr{remote: "192.0.2.61", method: http.MethodPost, path: "/api/v1/session", body: body})
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d %s; want a sign-in failure", name, rec.Code, rec.Body)
		}
	}
	if f.auth.m.HashRuns() == before {
		t.Fatal("a real sign-in attempt must still cost a hash")
	}
}

func TestProbeStillNeedsTheLayersBelowIt(t *testing.T) {
	f := newSettingsFixture(t)
	// Wrong Origin, wrong content type and a wrong Host are refused before the
	// body is looked at, so the probe shows that those layers work.
	expect(t, f.do(lr{method: http.MethodPost, path: "/api/v1/session", body: `{}`, header: map[string]string{"Origin": "https://192.0.2.99:8484"}}), http.StatusForbidden, "origin_rejected")
	expect(t, f.do(lr{method: http.MethodPost, path: "/api/v1/session", body: `{}`, header: map[string]string{"Content-Type": "text/plain"}}), http.StatusUnsupportedMediaType, "unsupported_media_type")
	rec := f.do(lr{method: http.MethodPost, path: "/api/v1/session", body: `{}`, host: "evil.example:8484"})
	if rec.Code != http.StatusMisdirectedRequest && rec.Code != http.StatusForbidden && rec.Code != http.StatusBadRequest {
		t.Fatalf("a wrong Host: %d %s", rec.Code, rec.Body)
	}
	if errorCode(t, rec) == "invalid_request" {
		t.Fatal("a wrong Host must be refused as a Host, not answered as the probe")
	}
}

// ---- /readyz (N9 criterion 4) -----------------------------------------------

func TestReadyzReportsTheAccountFileAndTheHash(t *testing.T) {
	f := newSettingsFixture(t)
	type ready struct {
		Status      string `json:"status"`
		AccountFile bool   `json:"account_file"`
		Argon2      bool   `json:"argon2"`
	}
	get := func() ready {
		rec := f.do(lr{h: f.base, path: "/readyz", host: "127.0.0.1:8484"})
		var r ready
		_ = json.Unmarshal(rec.Body.Bytes(), &r)
		return r
	}
	// Not ready for the hash until the self-test ran; no hash on a request.
	hashes := f.auth.m.HashRuns()
	if r := get(); r.AccountFile != true || r.Argon2 {
		t.Fatalf("before the self-test: %+v", r)
	}
	if f.auth.m.HashRuns() != hashes {
		t.Fatal("/readyz must not hash")
	}
	f.auth.m.SelfTest(context.Background())
	if r := get(); !r.AccountFile || !r.Argon2 || r.Status != "ok" {
		t.Fatalf("after the self-test: %+v", r)
	}
	// A broken account file is reported, not hidden.
	if err := os.WriteFile(auth.AccountPath(f.auth.stateDir), []byte(`{"broken`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := get(); r.AccountFile {
		t.Fatalf("a corrupt account file must be reported: %+v", r)
	}
}

func TestReadyzOnALANListenerIsNotFound(t *testing.T) {
	f := newSettingsFixture(t)
	expect(t, f.do(lr{path: "/readyz"}), http.StatusNotFound, "not_found")
}

// ---- GET / names a script, the script is JavaScript --------------------------

func TestIndexNamesAScriptServedWithAJavaScriptType(t *testing.T) {
	assets := fstest.MapFS{
		"index.html":                {Data: []byte(`<!doctype html><script type="module" crossorigin src="/assets/index-AbCd1234.js"></script>`)},
		"assets/index-AbCd1234.js":  {Data: []byte(`console.log(1)`)},
		"assets/index-AbCd1234.css": {Data: []byte(`a{}`)},
	}
	h := OnLAN(NewHandler(assets), LANListener{Addr: netip.MustParseAddr("192.0.2.7"), Port: "8484", Hostname: func() string { return "oarfish-test" }})
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Host = "192.0.2.7:8484"
		r.RemoteAddr = "192.0.2.50:4000"
		r.TLS = &tls.ConnectionState{}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	idx := get("/")
	if idx.Code != 200 || !strings.Contains(idx.Body.String(), `src="/assets/index-AbCd1234.js"`) {
		t.Fatalf("GET /: %d %s", idx.Code, idx.Body)
	}
	js := get("/assets/index-AbCd1234.js")
	ct := js.Header().Get("Content-Type")
	if js.Code != 200 || !(strings.HasPrefix(ct, "text/javascript") || strings.HasPrefix(ct, "application/javascript")) {
		t.Fatalf("script: %d %q", js.Code, ct)
	}
}

// SET1: the switch of the update notice is no root action; the body is strict.
func TestUpdateNoticeSwitchRoute(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.lanSession()
	get := func() settingsView {
		return settingsView_(t, f.send(s, true, http.MethodGet, "/api/v1/settings", ""))
	}
	if v := get(); v.UpdateNotice != "on" {
		t.Fatalf("default %+v", v)
	}
	// No administration mode is open here.
	rec := f.send(s, true, http.MethodPost, "/api/v1/settings", `{"op":"set_update_notice","update_notice":"off"}`)
	if rec.Code != http.StatusOK || settingsView_(t, rec).UpdateNotice != "off" || get().UpdateNotice != "off" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, body := range []string{
		`{"op":"set_update_notice"}`,
		`{"op":"set_update_notice","update_notice":"maybe"}`,
		`{"op":"set_update_notice","update_notice":"on","lan":"on"}`,
		`{"op":"set_lan","lan":"on","update_notice":"on"}`,
		`{"op":"new_certificate","update_notice":"on"}`,
	} {
		expect(t, f.send(s, true, http.MethodPost, "/api/v1/settings", body), http.StatusBadRequest, "invalid_request")
	}
	expect(t, f.send(session{token: s.token, csrf: "wrong"}, true, http.MethodPost, "/api/v1/settings", `{"op":"set_update_notice","update_notice":"on"}`), http.StatusForbidden, "csrf_failed")
}

func TestSettingsViewShowsAddressesAndFingerprintsOnlyWithLANOn(t *testing.T) {
	c := clocktest.New()
	a := newTestAuth(t, c)
	ctl, err := lanset.Open(lanset.Config{StateDir: a.stateDir, Clock: c, Net: &netStub{}})
	if err != nil {
		t.Fatal(err)
	}
	api := &settingsAPI{authAPI: authAPI{cfg: config{lanInfo: func() LANInfo {
		return LANInfo{Addresses: []string{"192.0.2.7"}, CertSHA256: "aa", KeySHA256: "bb"}
	}}}, c: ctl}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	if v := api.view(r); v.Addresses == nil || len(v.Addresses) != 0 || v.CertSHA256 != "" || v.KeySHA256 != "" {
		t.Errorf("off: %+v", v)
	}
	if err := ctl.SetLAN(lanset.Who{User: "admin", CID: "0011223344556677"}, true); err != nil {
		t.Fatal(err)
	}
	if v := api.view(r); len(v.Addresses) != 1 || v.CertSHA256 != "aa" || v.KeySHA256 != "bb" {
		t.Errorf("on: %+v", v)
	}
}
