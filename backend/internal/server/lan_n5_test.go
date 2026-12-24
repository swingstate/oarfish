package server

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/clock"
)

// Tests of the rules of ADR 0012 N5 and N7 per listener. Only documentation
// names and private example addresses; nothing here is a real device.

const (
	lanLabel = "oarfish-test"
	lanName  = lanLabel + ".local"
	lanV4    = "192.168.0.7"
	lanV6    = "fd00:db8::7"
)

type lanFixture struct {
	t      *testing.T
	auth   *testAuth
	base   http.Handler // the one handler of the service
	lan    http.Handler // wrapped for the listener of lanV4
	lan6   http.Handler // wrapped for the listener of lanV6
	label  string
	status LANStatus
}

func newLANFixture(t *testing.T) *lanFixture {
	t.Helper()
	a := newTestAuth(t, clock.System())
	l, err := audit.Open(a.stateDir, clock.System(), nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &lanFixture{t: t, auth: a, label: lanLabel}
	f.status = LANStatus{Addresses: []string{lanV4}, CertSHA256: strings.Repeat("ab", 32)}
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Oarfish</title>")}}
	f.base = NewHandler(assets, WithAuth(a.m), WithAudit(l), WithLAN(func() LANStatus { return f.status }),
		WithDevice(fakeDevice{id: "generic"}))
	host := func() string { return f.label }
	f.lan = OnLAN(f.base, LANListener{Addr: netip.MustParseAddr(lanV4), Port: "8484", Hostname: host})
	f.lan6 = OnLAN(f.base, LANListener{Addr: netip.MustParseAddr(lanV6), Port: "8484", Hostname: host})
	return f
}

type lreq struct {
	h            http.Handler
	method, path string
	host         string
	origin       string // "" = https://host; "-" = none
	sfs          string // "" = same-origin; "-" = not sent
	body         string
	cookie       *http.Cookie
	csrf         string
	plain        bool // no TLS state
}

func (f *lanFixture) do(r lreq) *httptest.ResponseRecorder {
	f.t.Helper()
	hr := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
	hr.Host = r.host
	if !r.plain {
		hr.TLS = &tls.ConnectionState{Version: tls.VersionTLS13}
	}
	scheme := "https://"
	if r.plain {
		scheme = "http://"
	}
	if stateChanging(r.method) {
		switch r.origin {
		case "":
			hr.Header.Set("Origin", scheme+r.host)
		case "-":
		default:
			hr.Header.Set("Origin", r.origin)
		}
		switch r.sfs {
		case "":
			hr.Header.Set("Sec-Fetch-Site", "same-origin")
		case "-":
		default:
			hr.Header.Set("Sec-Fetch-Site", r.sfs)
		}
		hr.Header.Set("Content-Type", "application/json")
	}
	if r.cookie != nil {
		hr.AddCookie(r.cookie)
	}
	if r.csrf != "" {
		hr.Header.Set(csrfHeader, r.csrf)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, hr)
	return rec
}

// ADR 0012 N5, Host row: the table of the two listener kinds.
func TestHostCheckPerListener(t *testing.T) {
	f := newLANFixture(t)
	type row struct {
		host string
		ok   bool
	}
	run := func(name string, h http.Handler, plain bool, rows []row) {
		t.Run(name, func(t *testing.T) {
			for _, r := range rows {
				rec := f.do(lreq{h: h, method: http.MethodGet, path: "/healthz", host: r.host, plain: plain})
				got := rec.Code == http.StatusOK
				if got != r.ok {
					t.Errorf("Host %q: status %d, allowed = %v, want %v", r.host, rec.Code, got, r.ok)
				}
				if !r.ok && errorCode(t, rec) != "host_rejected" {
					t.Errorf("Host %q: code %q, want host_rejected", r.host, errorCode(t, rec))
				}
			}
		})
	}
	run("LAN IPv4", f.lan, false, []row{
		{lanName + ":8484", true},
		{strings.ToUpper(lanName) + ":8484", true},
		{lanV4 + ":8484", true},
		{lanName, false},           // no port: 443 is not served
		{lanName + ":8485", false}, // the port must be 8484
		{lanName + ":443", false},
		{lanV4, false},
		{lanV4 + ":8485", false},
		{"192.168.0.8:8484", false}, // another address: only the one this connection arrived at
		{"10.0.0.5:8484", false},
		{"127.0.0.1:8484", false}, // a loopback name is refused on LAN
		{"localhost:8484", false},
		{"[::1]:8484", false},
		{"evil.example:8484", false},
		{"other.local:8484", false},
		{lanName + ".:8484", false},
		{"x." + lanName + ":8484", false},
		{"", false},
		{"[" + lanV6 + "]:8484", false}, // the address of the other listener
	})
	run("LAN IPv6", f.lan6, false, []row{
		{"[" + lanV6 + "]:8484", true},
		{"[FD00:DB8:0:0:0:0:0:7]:8484", true}, // the same address, spelled differently
		{lanName + ":8484", true},
		{"[fd00:db8::8]:8484", false},
		{lanV6 + ":8484", false}, // not a host:port
		{lanV4 + ":8484", false},
	})
	run("loopback", f.base, true, []row{
		{"127.0.0.1:8484", true},
		{"127.0.0.1:9000", true}, // an SSH tunnel may use another local port
		{"localhost", true},
		{"localhost:8484", true},
		{"[::1]:8484", true},
		{lanName + ":8484", false}, // a LAN name is refused on loopback
		{lanV4 + ":8484", false},
		{"evil.example:8484", false},
	})
}

// A host name that changes is followed without a restart; a device without a
// usable name has only the address.
func TestHostNameFollowsWithoutRestart(t *testing.T) {
	f := newLANFixture(t)
	ok := func(host string) bool {
		return f.do(lreq{h: f.lan, method: http.MethodGet, path: "/healthz", host: host}).Code == http.StatusOK
	}
	if !ok(lanName + ":8484") {
		t.Fatal("name refused")
	}
	f.label = "renamed"
	if ok(lanName+":8484") || !ok("renamed.local:8484") {
		t.Fatal("the new name is not followed")
	}
	f.label = ""
	if ok(".local:8484") || ok("renamed.local:8484") || !ok(lanV4+":8484") {
		t.Fatal("without a name only the address works")
	}
}

// The refused-Host answer names the two names that work, and nothing else of the device.
func TestRefusedHostNamesTheTwoNamesThatWork(t *testing.T) {
	f := newLANFixture(t)
	rec := f.do(lreq{h: f.lan, method: http.MethodGet, path: "/", host: "evil.example:8484"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"https://" + lanName + ":8484", "https://" + lanV4 + ":8484"} {
		if !strings.Contains(body, want) {
			t.Errorf("answer %q does not name %q", body, want)
		}
	}
	if strings.Contains(body, "127.0.0.1") || strings.Contains(body, "tunnel") {
		t.Errorf("a LAN listener must not send the loopback advice: %s", body)
	}
	rec = f.do(lreq{h: f.lan6, method: http.MethodGet, path: "/", host: "evil.example:8484"})
	if !strings.Contains(rec.Body.String(), "https://["+lanV6+"]:8484") {
		t.Errorf("IPv6 address not in bracket form: %s", rec.Body)
	}
}

// ADR 0012 N5, Origin row: scheme plus the Host header, port included, per listener.
func TestOriginPerListener(t *testing.T) {
	f := newLANFixture(t)
	post := func(h http.Handler, host, origin, sfs string, plain bool) int {
		return f.do(lreq{h: h, method: http.MethodPost, path: "/api/v1/session", host: host, origin: origin, sfs: sfs, body: `{}`, plain: plain}).Code
	}
	// The setup is open, so a request that passes Host and Origin reaches the handler
	// and answers 400 or 401, never 403 origin_rejected.
	passes := func(code int) bool { return code != http.StatusForbidden }
	lan := lanName + ":8484"
	for _, tc := range []struct {
		name         string
		h            http.Handler
		host, origin string
		sfs          string
		plain        bool
		ok           bool
	}{
		{"LAN same origin", f.lan, lan, "https://" + lan, "-", false, true},
		{"LAN host in other case", f.lan, lan, "https://" + strings.ToUpper(lan), "-", false, true},
		{"LAN address", f.lan, lanV4 + ":8484", "https://" + lanV4 + ":8484", "-", false, true},
		{"LAN http scheme", f.lan, lan, "http://" + lan, "-", false, false},
		{"LAN origin without the port", f.lan, lan, "https://" + lanName, "-", false, false},
		{"LAN other port", f.lan, lan, "https://" + lanName + ":8485", "-", false, false},
		{"LAN address in Origin, name in Host", f.lan, lan, "https://" + lanV4 + ":8484", "-", false, false},
		{"LAN other host", f.lan, lan, "https://evil.example:8484", "-", false, false},
		{"LAN origin with a path", f.lan, lan, "https://" + lan + "/x", "-", false, false},
		{"LAN origin with user info", f.lan, lan, "https://u@" + lan, "-", false, false},
		{"LAN null", f.lan, lan, "null", "-", false, false},
		{"LAN cross-site", f.lan, lan, "https://" + lan, "cross-site", false, false},
		{"LAN Sec-Fetch-Site only", f.lan, lan, "-", "same-origin", false, true},
		{"LAN neither", f.lan, lan, "-", "-", false, false},
		{"loopback same origin", f.base, "127.0.0.1:8484", "http://127.0.0.1:8484", "-", true, true},
		{"loopback tunnel port", f.base, "127.0.0.1:9000", "http://127.0.0.1:9000", "-", true, true},
		{"loopback other port", f.base, "127.0.0.1:8484", "http://127.0.0.1:9000", "-", true, false},
		{"loopback no port in Origin", f.base, "localhost:8484", "http://localhost", "-", true, false},
		{"loopback https scheme", f.base, "127.0.0.1:8484", "https://127.0.0.1:8484", "-", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := passes(post(tc.h, tc.host, tc.origin, tc.sfs, tc.plain)); got != tc.ok {
				t.Errorf("passes = %v, want %v", got, tc.ok)
			}
		})
	}
}

// The cookie of a LAN listener (ADR 0012 N5) and no HSTS anywhere.
func TestLANCookieAndNoHSTS(t *testing.T) {
	f := newLANFixture(t)
	host := lanName + ":8484"
	setup := f.do(lreq{h: f.lan, method: http.MethodPost, path: "/api/v1/setup", host: host,
		body: setupBody(f.auth.setupToken(t), testUser, testPassword)})
	if setup.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", setup.Code, setup.Body)
	}
	var c *http.Cookie
	for _, x := range setup.Result().Cookies() {
		if x.Name == "oarfish_session" {
			t.Error("the plain cookie name on a LAN listener")
		}
		if x.Name == "__Host-oarfish_session" {
			c = x
		}
	}
	if c == nil || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || c.MaxAge != 0 || !c.Expires.IsZero() {
		t.Fatalf("cookie = %+v (%q)", c, setup.Header().Get("Set-Cookie"))
	}
	for _, rec := range []*httptest.ResponseRecorder{
		setup,
		f.do(lreq{h: f.lan, method: http.MethodGet, path: "/", host: host}),
		f.do(lreq{h: f.lan, method: http.MethodGet, path: "/healthz", host: host}),
		f.do(lreq{h: f.lan, method: http.MethodGet, path: "/", host: "evil.example:8484"}),
	} {
		if h := rec.Header().Get("Strict-Transport-Security"); h != "" {
			t.Errorf("HSTS header %q", h)
		}
	}
	// Only the TLS name is read on a LAN listener.
	var body sessionResponse
	_ = json.Unmarshal(setup.Body.Bytes(), &body)
	get := func(name string) string {
		rec := f.do(lreq{h: f.lan, method: http.MethodGet, path: "/api/v1/session", host: host, cookie: &http.Cookie{Name: name, Value: c.Value}})
		var s sessionResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &s)
		return s.State
	}
	if get("__Host-oarfish_session") != "authenticated" || get("oarfish_session") == "authenticated" {
		t.Error("the LAN listener reads the wrong cookie name")
	}
}

// ADR 0012 N7 item 6: /healthz and /readyz per listener, and the `lan` member.
func TestHealthAndReadyPerListener(t *testing.T) {
	f := newLANFixture(t)
	// A device source so that /readyz can be ready on loopback.
	loop := f.do(lreq{h: f.base, method: http.MethodGet, path: "/healthz", host: "127.0.0.1:8484", plain: true})
	var m map[string]any
	if err := json.Unmarshal(loop.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m["status"] != "ok" || m["version"] == nil || m["pid"] == nil {
		t.Errorf("loopback healthz = %v", m)
	}
	lan, _ := m["lan"].(map[string]any)
	if lan == nil || lan["cert_sha256"] != strings.Repeat("ab", 32) || len(lan["addresses"].([]any)) != 1 || lan["addresses"].([]any)[0] != lanV4 {
		t.Errorf("lan member = %v", m["lan"])
	}
	if !strings.HasPrefix(loop.Body.String(), `{"status":"ok","version":`) {
		t.Errorf("status must stay first: %s", loop.Body)
	}
	// An empty list is an empty array, not null.
	f.status = LANStatus{}
	loop = f.do(lreq{h: f.base, method: http.MethodGet, path: "/healthz", host: "127.0.0.1:8484", plain: true})
	if !strings.Contains(loop.Body.String(), `"lan":{"addresses":[],"cert_sha256":""}`) {
		t.Errorf("lan member with LAN off: %s", loop.Body)
	}

	rec := f.do(lreq{h: f.lan, method: http.MethodGet, path: "/healthz", host: lanName + ":8484"})
	m = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	if len(m) != 2 || m["status"] != "ok" || m["version"] == nil {
		t.Errorf("LAN healthz = %v; want status and version only", m)
	}
	if rec := f.do(lreq{h: f.lan, method: http.MethodGet, path: "/readyz", host: lanName + ":8484"}); rec.Code != http.StatusNotFound {
		t.Errorf("LAN /readyz = %d, want 404", rec.Code)
	}
	if rec := f.do(lreq{h: f.base, method: http.MethodGet, path: "/readyz", host: "127.0.0.1:8484", plain: true}); rec.Code != http.StatusOK {
		t.Errorf("loopback /readyz = %d %s", rec.Code, rec.Body)
	}
}

// ADR 0012 N4: while no account exists a LAN listener serves the page files, the
// session status, /healthz and the setup route, nothing else.
func TestLANSetupModeServesOnlyTheAllowedSet(t *testing.T) {
	f := newLANFixture(t)
	host := lanName + ":8484"
	type want struct {
		method, path string
		status       int
		code         string
	}
	for _, w := range []want{
		{"GET", "/", 200, ""},
		{"GET", "/index.html", 301, ""}, // the file server's redirect to "./"
		{"GET", "/healthz", 200, ""},
		{"GET", "/api/v1/session", 200, ""},
		{"POST", "/api/v1/setup", 400, "invalid_request"}, // the route is open: an empty body is not a setup
		{"POST", "/api/v1/session", 401, "setup_required"},
		{"DELETE", "/api/v1/session", 401, "setup_required"},
		{"GET", "/api/v1/device", 401, "setup_required"},
		{"GET", "/api/v1/metrics", 401, "setup_required"},
		{"GET", "/api/v1/events", 401, "setup_required"},
		{"GET", "/api/v1/update", 401, "setup_required"},
		{"POST", "/api/v1/update/apply", 401, "setup_required"},
		{"GET", "/api/v1/services", 401, "setup_required"},
		{"GET", "/api/v1/services/usage", 401, "setup_required"},
		{"POST", "/api/v1/services/action", 401, "setup_required"},
		{"GET", "/api/v1/power", 401, "setup_required"},
		{"POST", "/api/v1/power", 401, "setup_required"},
		{"POST", "/api/v1/admin", 401, "setup_required"},
		{"POST", "/api/v1/account/password", 401, "setup_required"},
		{"GET", "/readyz", 404, "not_found"},
	} {
		body := ""
		if w.method == "POST" {
			body = `{"unknown":1}`
		}
		rec := f.do(lreq{h: f.lan, method: w.method, path: w.path, host: host, body: body})
		if rec.Code != w.status || (w.code != "" && errorCode(t, rec) != w.code) {
			t.Errorf("%s %s: %d %s, want %d %s", w.method, w.path, rec.Code, strings.TrimSpace(rec.Body.String()), w.status, w.code)
		}
	}
}

// The token is checked by the setup route and nothing else lets a stranger in.
func TestLANSetupNeedsTheToken(t *testing.T) {
	f := newLANFixture(t)
	host := lanName + ":8484"
	rec := f.do(lreq{h: f.lan, method: http.MethodPost, path: "/api/v1/setup", host: host, body: setupBody(strings.Repeat("0", 32), testUser, testPassword)})
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "invalid_setup_token" {
		t.Fatalf("wrong token: %d %s", rec.Code, rec.Body)
	}
	if !f.auth.m.SetupRequired() {
		t.Fatal("the account exists after a wrong token")
	}
	rec = f.do(lreq{h: f.lan, method: http.MethodPost, path: "/api/v1/setup", host: host, body: setupBody(f.auth.setupToken(t), testUser, testPassword)})
	if rec.Code != http.StatusOK {
		t.Fatalf("right token: %d %s", rec.Code, rec.Body)
	}
}
