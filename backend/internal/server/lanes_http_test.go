package server

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
)

// Tests of TR1c-2 over HTTP: the source of a request, the device cookie, the
// lanes, the second audit ring and the fixed targets. Documentation addresses
// and fake names only.

type laneFixture struct {
	t     *testing.T
	clock *clocktest.Fake
	auth  *testAuth
	audit *audit.Log
	base  http.Handler
	lan   http.Handler
	lanes LANStatus
}

func newLaneFixture(t *testing.T) *laneFixture {
	t.Helper()
	c := clocktest.New()
	a := newTestAuth(t, c)
	l, err := audit.Open(a.stateDir, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &laneFixture{t: t, clock: c, auth: a, audit: l, lanes: LANStatus{Addresses: []string{"192.0.2.7"}}}
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Oarfish</title>")}}
	f.base = NewHandler(assets, WithAuth(a.m), WithAudit(l), WithLAN(func() LANStatus { return f.lanes }))
	f.lan = OnLAN(f.base, LANListener{Addr: netip.MustParseAddr("192.0.2.7"), Port: "8484", Hostname: func() string { return "oarfish-test" }})
	return f
}

type lr struct {
	h       http.Handler // default: the LAN listener
	remote  string       // default 192.0.2.50
	method  string
	path    string
	body    string
	cookies []*http.Cookie
	header  map[string]string
	host    string
}

func (f *laneFixture) do(r lr) *httptest.ResponseRecorder {
	f.t.Helper()
	if r.h == nil {
		r.h = f.lan
	}
	loop := r.h == f.base
	if r.remote == "" {
		r.remote = "192.0.2.50"
		if loop {
			r.remote = "127.0.0.1"
		}
	}
	if r.method == "" {
		r.method = http.MethodGet
	}
	if r.host == "" {
		r.host = "192.0.2.7:8484"
		if loop {
			r.host = "127.0.0.1:8484"
		}
	}
	hr := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
	hr.Host, hr.RemoteAddr = r.host, r.remote+":40000"
	scheme := "http://"
	if !loop {
		hr.TLS = &tls.ConnectionState{Version: tls.VersionTLS13}
		scheme = "https://"
	}
	if stateChanging(r.method) {
		hr.Header.Set("Origin", scheme+r.host)
		hr.Header.Set("Sec-Fetch-Site", "same-origin")
		hr.Header.Set("Content-Type", "application/json")
	}
	for _, c := range r.cookies {
		hr.AddCookie(c)
	}
	for k, v := range r.header {
		hr.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, hr)
	return rec
}

func (f *laneFixture) setup() {
	f.t.Helper()
	rec := f.do(lr{h: f.base, method: http.MethodPost, path: "/api/v1/setup", body: setupBody(f.auth.setupToken(f.t), testUser, testPassword)})
	expect(f.t, rec, http.StatusOK, "")
}

func (f *laneFixture) login(r lr, password string) *httptest.ResponseRecorder {
	r.method, r.path, r.body = http.MethodPost, "/api/v1/session", loginBody(testUser, password)
	return f.do(r)
}

// ADR 0012 N6: the source of a request is the connection, never a header.
func TestSourceIsTheConnectionNotAHeader(t *testing.T) {
	f := newLaneFixture(t)
	f.setup()
	forged := func(i int) map[string]string {
		return map[string]string{
			"X-Forwarded-For": "198.51.100." + string(rune('1'+i)), "Forwarded": "for=198.51.100.9", "X-Real-IP": "198.51.100.10",
			"X-Client-IP": "127.0.0.1", "True-Client-IP": "127.0.0.1", "X-Forwarded-Host": "127.0.0.1",
		}
	}
	for i := 0; i < 5; i++ {
		f.clock.Advance(7 * time.Second) // under the 10 attempts per minute of all of L2
		expect(t, f.login(lr{header: forged(i)}, "wrong-password-123"), http.StatusUnauthorized, "invalid_credentials")
	}
	// The same connection, other headers: still the same source, still waiting.
	expect(t, f.login(lr{header: forged(6)}, testPassword), http.StatusTooManyRequests, "rate_limited")
	// Another connection is another source, whatever it claims.
	expect(t, f.login(lr{remote: "192.0.2.51", header: map[string]string{"X-Forwarded-For": "192.0.2.50"}}, testPassword), http.StatusOK, "")
	// A claim of loopback does not make a LAN request lane L3, and the other way round.
	expect(t, f.login(lr{h: f.base, header: map[string]string{"X-Forwarded-For": "192.0.2.50"}}, testPassword), http.StatusOK, "")
}

// N6: the device cookie after a sign-in and after the setup, with its attributes;
// renewed at the next sign-in with the same id.
func TestDeviceCookieIssuedAtSetupAndLogin(t *testing.T) {
	f := newLaneFixture(t)
	rec := f.do(lr{h: f.base, method: http.MethodPost, path: "/api/v1/setup", body: setupBody(f.auth.setupToken(t), testUser, testPassword)})
	expect(t, rec, http.StatusOK, "")
	c := cookieNamed(rec, deviceCookie)
	if c == nil || c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.MaxAge != 180*24*3600 || c.Domain != "" {
		t.Fatalf("loopback device cookie after the setup: %+v", c)
	}
	rec = f.login(lr{}, testPassword)
	l := cookieNamed(rec, deviceCookieTLS)
	if l == nil || !l.Secure || !l.HttpOnly || l.SameSite != http.SameSiteStrictMode || l.Path != "/" || l.MaxAge != 15552000 || l.Domain != "" {
		t.Fatalf("LAN device cookie: %+v", l)
	}
	if cookieNamed(rec, deviceCookie) != nil {
		t.Error("the unprefixed name on a LAN listener")
	}
	// Renewal keeps the id; a forged value is replaced.
	again := cookieNamed(f.login(lr{cookies: []*http.Cookie{l}}, testPassword), deviceCookieTLS)
	if again == nil || again.Value != l.Value {
		t.Fatalf("renewal changed the cookie: %+v", again)
	}
	forged := &http.Cookie{Name: deviceCookieTLS, Value: strings.Repeat("a", 32) + "." + strings.Repeat("b", 64)}
	if fresh := cookieNamed(f.login(lr{cookies: []*http.Cookie{forged}}, testPassword), deviceCookieTLS); fresh == nil || fresh.Value == forged.Value {
		t.Fatalf("a forged cookie was renewed: %+v", fresh)
	}
	// A failed sign-in sets no device cookie.
	if cookieNamed(f.login(lr{}, "wrong-password-123"), deviceCookieTLS) != nil {
		t.Error("a failed sign-in got a device cookie")
	}
}

// N6: a known browser is not delayed by what an unknown source did; a forged
// cookie is no cookie; a password change voids the cookie.
func TestKnownBrowserAgainstTheFlood(t *testing.T) {
	f := newLaneFixture(t)
	f.setup()
	known := cookieNamed(f.login(lr{remote: "192.0.2.60"}, testPassword), deviceCookieTLS)
	f.clock.Advance(time.Minute)
	for i := 0; i < 5; i++ {
		f.clock.Advance(7 * time.Second)
		expect(t, f.login(lr{remote: "192.0.2.61"}, "wrong-password-123"), http.StatusUnauthorized, "invalid_credentials")
	}
	expect(t, f.login(lr{remote: "192.0.2.61"}, testPassword), http.StatusTooManyRequests, "rate_limited")
	// The same source, with the cookie of a browser that signed in before.
	expect(t, f.login(lr{remote: "192.0.2.61", cookies: []*http.Cookie{known}}, testPassword), http.StatusOK, "")
	// With a forged cookie it is still the blocked source.
	forged := &http.Cookie{Name: deviceCookieTLS, Value: known.Value[:len(known.Value)-1] + "0"}
	if forged.Value == known.Value {
		forged.Value = known.Value[:len(known.Value)-1] + "1"
	}
	expect(t, f.login(lr{remote: "192.0.2.61", cookies: []*http.Cookie{forged}}, testPassword), http.StatusTooManyRequests, "rate_limited")

	// A password change replaces the key: the cookie is void.
	f.clock.Advance(time.Hour)
	s := sessionOf(t, f.login(lr{remote: "192.0.2.62"}, testPassword))
	rec := f.do(lr{method: http.MethodPost, path: "/api/v1/account/password", body: passwordBody(testPassword, "Another-Sentinel-55"),
		cookies: []*http.Cookie{{Name: cookieNameTLS, Value: s.token}}, header: map[string]string{csrfHeader: s.csrf}})
	expect(t, rec, http.StatusOK, "")
	for i := 0; i < 5; i++ {
		f.clock.Advance(7 * time.Second)
		expect(t, f.login(lr{remote: "192.0.2.63", cookies: []*http.Cookie{known}}, "wrong-password-123"), http.StatusUnauthorized, "invalid_credentials")
	}
	// Void cookie: the five failures were booked in L2 of that source, so it waits.
	expect(t, f.login(lr{remote: "192.0.2.63", cookies: []*http.Cookie{known}}, "Another-Sentinel-55"), http.StatusTooManyRequests, "rate_limited")
}

func sessionOf(t *testing.T, rec *httptest.ResponseRecorder) session {
	t.Helper()
	var s session
	if c := cookieNamed(rec, cookieNameTLS); c != nil {
		s.token = c.Value
	}
	var body sessionResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	s.csrf = body.CSRFToken
	if s.token == "" || s.csrf == "" {
		t.Fatalf("no session: %d %s", rec.Code, rec.Body)
	}
	return s
}

// N6 L4: the 10th wrong password of a signed-in session ends it; no other lane
// is involved, and the wait grows from the 5th.
func TestSignedInLaneEndsTheSession(t *testing.T) {
	f := newLaneFixture(t)
	f.setup()
	s := sessionOf(t, f.login(lr{}, testPassword))
	change := func(pw string) *httptest.ResponseRecorder {
		return f.do(lr{method: http.MethodPost, path: "/api/v1/account/password", body: passwordBody(pw, "Another-Sentinel-55"),
			cookies: []*http.Cookie{{Name: cookieNameTLS, Value: s.token}}, header: map[string]string{csrfHeader: s.csrf}})
	}
	for i := 1; i <= 4; i++ {
		expect(t, change("wrong-password-123"), http.StatusForbidden, "wrong_password")
	}
	expect(t, change("wrong-password-123"), http.StatusForbidden, "wrong_password") // the 5th
	expect(t, change(testPassword), http.StatusTooManyRequests, "rate_limited")
	// L1 to L3 are not delayed by the session's wait.
	expect(t, f.login(lr{remote: "192.0.2.70"}, testPassword), http.StatusOK, "")
	for i := 6; i <= 9; i++ {
		f.clock.Advance(time.Minute)
		expect(t, change("wrong-password-123"), http.StatusForbidden, "wrong_password")
	}
	f.clock.Advance(time.Minute)
	rec := change("wrong-password-123")
	expect(t, rec, http.StatusUnauthorized, "unauthenticated")
	if c := cookieNamed(rec, cookieNameTLS); c == nil || c.MaxAge >= 0 {
		t.Errorf("the session cookie was not cleared: %+v", c)
	}
	f.clock.Advance(time.Minute)
	expect(t, change(testPassword), http.StatusUnauthorized, "unauthenticated")
}

// N7 item 10, ADR 0009 E7 as amended: a refused Host is recorded for every API
// route with its fixed target, an unknown path as "-", and the name that was
// sent is stored nowhere.
func TestRefusedHostIsRecordedWithTheFixedTarget(t *testing.T) {
	f := newLaneFixture(t)
	f.setup()
	want := map[string]string{
		"/api/v1/session": "session", "/api/v1/setup": "setup", "/api/v1/account/password": "account/password",
		"/api/v1/admin": "admin", "/api/v1/device": "device", "/api/v1/metrics": "metrics", "/api/v1/events": "events",
		"/api/v1/apps/check": "plugins", "/api/v1/update": "update", "/api/v1/update/notice": "update", "/api/v1/update/check": "update",
		"/api/v1/update/apply": "update", "/api/v1/update/discard": "update",
		"/api/v1/about":    "about",
		"/api/v1/services": "services", "/api/v1/services/usage": "services", "/api/v1/services/action": "services", "/api/v1/power": "power",
		"/api/v1/nothing": "-", "/nothing": "-", "/": "-",
	}
	for path := range want {
		for _, h := range []http.Handler{f.base, f.lan} {
			rec := f.do(lr{h: h, path: path, host: "evil.example:8484"})
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s: %d", path, rec.Code)
			}
		}
	}
	f.audit.Close()
	got := map[string]bool{}
	for _, l := range readLines(t, f.auth.stateDir, audit.RejectedFileName) {
		if l["action"] == "request_rejected" && l["result"] == "host_rejected" {
			got[l["target"].(string)] = true
		}
	}
	for path, target := range want {
		if !got[target] {
			t.Errorf("%s: no host_rejected entry with target %q (have %v)", path, target, got)
		}
	}
	for _, name := range []string{audit.FileName, audit.RejectedFileName} {
		data, _ := os.ReadFile(filepath.Join(f.auth.stateDir, audit.DirName, name))
		for _, secret := range []string{"evil.example", "192.0.2.50", "192.0.2.7", "127.0.0.1"} {
			if strings.Contains(string(data), secret) {
				t.Errorf("%s stores %q", name, secret)
			}
		}
	}
}

func readLines(t *testing.T, stateDir, name string) []map[string]any {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(stateDir, audit.DirName, name))
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// The table of apiTarget is the table of the routes.
func TestRouteTargetsMatchApiTarget(t *testing.T) {
	routes := apiRoutes(config{}, &authAPI{})
	if len(routes) < 15 {
		t.Fatalf("%d routes", len(routes))
	}
	for path, rt := range routes {
		if got := apiTarget(path); got != rt.target {
			t.Errorf("%s: apiTarget %q, route %q", path, got, rt.target)
		}
	}
}

// Failed sign-ins and the rejections go to the second ring; the main ring keeps
// the actions of a session.
func TestFailedSignInsGoToTheSecondRing(t *testing.T) {
	f := newLaneFixture(t)
	f.setup()
	f.login(lr{}, "wrong-password-123")
	f.login(lr{}, testPassword)
	f.audit.Close()
	for _, l := range readLines(t, f.auth.stateDir, audit.FileName) {
		if a := l["action"]; a == "login_failed" || a == "request_rejected" {
			t.Errorf("%v in the main ring", l)
		}
	}
	var failed bool
	for _, l := range readLines(t, f.auth.stateDir, audit.RejectedFileName) {
		failed = failed || l["action"] == "login_failed"
	}
	if !failed {
		t.Error("login_failed is not in the second ring")
	}
}

// The page of a refused Host: the addresses that work now, no echo of the name
// that was sent, the tunnel sentence on loopback only, both languages.
func TestRefusedHostPage(t *testing.T) {
	f := newLaneFixture(t)
	html := map[string]string{"Accept": "text/html,application/xhtml+xml"}
	rec := f.do(lr{path: "/", host: "evil.example:8484", header: html})
	body := rec.Body.String()
	if rec.Code != http.StatusForbidden || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, want := range []string{"https://oarfish-test.local:8484", "https://192.0.2.7:8484"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s: %s", want, body)
		}
	}
	if strings.Contains(body, "evil.example") || strings.Contains(strings.ToLower(body), "tunnel") || strings.Contains(body, "127.0.0.1") {
		t.Errorf("the LAN page: %s", body)
	}
	if !strings.Contains(body, `lang="en"`) {
		t.Error("English is the default")
	}
	de := f.do(lr{path: "/", host: "evil.example:8484", header: map[string]string{"Accept": "text/html", "Accept-Language": "de-DE,de;q=0.9"}}).Body.String()
	if !strings.Contains(de, `lang="de"`) || !strings.Contains(de, "Öffnen Sie") {
		t.Errorf("German page: %s", de)
	}
	// Loopback: the loopback address and the tunnel, and no LAN address although
	// the LAN is on: the page may be read by a DNS-rebinding site.
	lb := f.do(lr{h: f.base, path: "/", host: "evil.example:8484", header: html}).Body.String()
	if strings.Contains(lb, "https://") || strings.Contains(lb, "192.0.2.7") {
		t.Errorf("the loopback page names a LAN address: %s", lb)
	}
	for _, want := range []string{"http://127.0.0.1:8484", "SSH tunnel"} {
		if !strings.Contains(lb, want) {
			t.Errorf("loopback page lacks %s: %s", want, lb)
		}
	}
	f.lanes = LANStatus{Addresses: []string{}}
	if off := f.do(lr{h: f.base, path: "/", host: "evil.example", header: html}).Body.String(); strings.Contains(off, "https://") {
		t.Errorf("LAN is off but the page names a LAN address: %s", off)
	}
	// An API call and a non-page request get the typed error, with the same addresses.
	api := f.do(lr{path: "/api/v1/session", host: "evil.example:8484", header: html})
	expect(t, api, http.StatusForbidden, "host_rejected")
	if strings.Contains(api.Body.String(), "unnel") || !strings.Contains(api.Body.String(), "192.0.2.7:8484") {
		t.Errorf("LAN error: %s", api.Body)
	}
	if js := f.do(lr{h: f.base, path: "/api/v1/session", host: "evil.example"}).Body.String(); !strings.Contains(js, "SSH tunnel") || strings.Contains(js, "192.0.2.7") {
		t.Errorf("loopback error: %s", js)
	}
}

func TestHostPageTextsHaveBothLanguagesWithTheSameKeys(t *testing.T) {
	keys := func(m map[string]string) []string {
		var k []string
		for key := range m {
			k = append(k, key)
		}
		return k
	}
	de, en := hostPageTexts["de"], hostPageTexts["en"]
	if len(de) != len(en) {
		t.Fatalf("keys differ: %v / %v", keys(de), keys(en))
	}
	for k := range de {
		if _, ok := en[k]; !ok {
			t.Errorf("key %q only in German", k)
		}
	}
	if !reflect.DeepEqual(len(de), len(en)) {
		t.Fatal("unreachable")
	}
}
