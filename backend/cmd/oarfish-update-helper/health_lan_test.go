package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TR1c-3: the LAN criteria of ADR 0012 N9. The LAN is a test server on
// loopback with a test certificate; no real address is used.

// lanBehavior says which criterion the test server breaks.
type lanBehavior int32

const (
	lanGood lanBehavior = iota
	lanIndex500
	lanNoScript
	lanScript404
	lanScriptText
	lanSessionBad
	lanSessionAuthenticated
	lanPostLogin401
	lanPostOK200
	lanPostWrongCode
	lanSetup // session says setup_required; the POST answers as the service does
	lanSetupPostBad
	lanWrongHost
)

type lanServer struct {
	*httptest.Server
	mode  atomic.Int32
	hosts atomic.Value // the Host header of the last request
	pin   string
	port  string
}

func newLANServer(t *testing.T) *lanServer { return newLANServerWith(t, nil) }

// throwawayCert is a certificate made for one test, other than the built-in
// certificate of the test server.
func throwawayCert(t *testing.T) *tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(77), Subject: pkix.Name{CommonName: "Throwaway"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func newLANServerWith(t *testing.T, cert *tls.Certificate) *lanServer {
	t.Helper()
	s := &lanServer{}
	mux := http.NewServeMux()
	handler := func(w http.ResponseWriter, r *http.Request) {
		m := lanBehavior(s.mode.Load())
		s.hosts.Store(r.Host)
		// The probe sends the Host a browser would send: the address and port.
		if want := s.Listener.Addr().String(); r.Host != want {
			w.WriteHeader(421)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/":
			switch m {
			case lanIndex500:
				w.WriteHeader(500)
			case lanNoScript:
				fmt.Fprint(w, `<!doctype html><title>x</title>`)
			default:
				fmt.Fprint(w, `<!doctype html><script type="module" crossorigin src="/assets/index-AbC123_-.js"></script>`)
			}
		case r.URL.Path == "/assets/index-AbC123_-.js":
			switch m {
			case lanScript404:
				w.WriteHeader(404)
			case lanScriptText:
				w.Header().Set("Content-Type", "text/plain")
				fmt.Fprint(w, "x")
			default:
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
				fmt.Fprint(w, "x")
			}
		case r.Method == "GET" && r.URL.Path == "/api/v1/session":
			switch m {
			case lanSessionBad:
				w.WriteHeader(500)
			case lanSessionAuthenticated:
				fmt.Fprint(w, `{"state":"authenticated"}`)
			case lanSetup, lanSetupPostBad:
				fmt.Fprint(w, `{"state":"setup_required"}`)
			default:
				fmt.Fprint(w, `{"state":"login_required"}`)
			}
		case r.Method == "POST" && r.URL.Path == "/api/v1/session":
			// The layers of the service: Origin and content type first.
			if r.Header.Get("Origin") != "https://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"error":{"code":"origin_rejected"}}`)
				return
			}
			switch m {
			case lanPostLogin401:
				w.WriteHeader(401)
				fmt.Fprint(w, `{"error":{"code":"invalid_credentials"}}`)
			case lanPostOK200:
				fmt.Fprint(w, `{"state":"authenticated"}`)
			case lanPostWrongCode:
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"code":"something_else"}}`)
			case lanSetup:
				w.WriteHeader(401)
				fmt.Fprint(w, `{"error":{"code":"setup_required"}}`)
			case lanSetupPostBad:
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"code":"invalid_request"}}`)
			default:
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"code":"invalid_request"}}`)
			}
		default:
			w.WriteHeader(404)
		}
	}
	mux.HandleFunc("/", handler)
	s.Server = httptest.NewUnstartedServer(mux)
	if cert != nil {
		s.Server.TLS = &tls.Config{Certificates: []tls.Certificate{*cert}}
	}
	s.StartTLS()
	t.Cleanup(s.Close)
	sum := sha256.Sum256(s.TLS.Certificates[0].Certificate[0])
	s.pin = hex.EncodeToString(sum[:])
	_, s.port, _ = net.SplitHostPort(s.Listener.Addr().String())
	return s
}

func (s *lanServer) prober() lanProber {
	return lanProber{port: s.port, allowed: func(a netip.Addr) bool { return a.IsLoopback() }, timeout: 2 * time.Second}
}

func (s *lanServer) report() lanReport {
	return lanReport{Addresses: []string{"127.0.0.1"}, Cert: s.pin}
}

func readyOK(addr, path string) (int, []byte, error) {
	return 200, []byte(`{"status":"ok","account_file":true,"argon2":true}`), nil
}

func TestLANCriteriaPassAgainstATestServer(t *testing.T) {
	s := newLANServer(t)
	if got := s.prober().probe(s.report(), "127.0.0.1:8484", readyOK); got != lanPass {
		t.Fatalf("verdict %d, want pass", got)
	}
	// The Host a browser sends is the address and the port.
	if h, _ := s.hosts.Load().(string); h != s.Listener.Addr().String() {
		t.Fatalf("Host %q", h)
	}
}

func TestEachLANCriterionCanFail(t *testing.T) {
	for _, c := range []struct {
		name  string
		mode  lanBehavior
		ready func(string, string) (int, []byte, error)
		want  lanVerdict
	}{
		{"1: GET / is not 200", lanIndex500, readyOK, lanFail},
		{"1: GET / names no script", lanNoScript, readyOK, lanFail},
		{"1: the script is 404", lanScript404, readyOK, lanFail},
		{"1: the script has no JavaScript type", lanScriptText, readyOK, lanFail},
		{"2: the session status is 500", lanSessionBad, readyOK, lanFail},
		{"2: the session status is authenticated", lanSessionAuthenticated, readyOK, lanFail},
		{"3: the empty POST is a failed sign-in", lanPostLogin401, readyOK, lanFail},
		{"3: the empty POST is 200", lanPostOK200, readyOK, lanFail},
		{"3: the empty POST is another 400", lanPostWrongCode, readyOK, lanFail},
		{"3: setup mode, the POST is not the setup answer", lanSetupPostBad, readyOK, lanFail},
		{"4: readyz is 503", lanGood, func(string, string) (int, []byte, error) { return 503, nil, nil }, lanFail},
		{"4: the account file does not parse", lanGood, func(string, string) (int, []byte, error) {
			return 200, []byte(`{"status":"ok","account_file":false,"argon2":true}`), nil
		}, lanFail},
		{"4: the hash did not run", lanGood, func(string, string) (int, []byte, error) {
			return 200, []byte(`{"status":"ok","account_file":true,"argon2":false}`), nil
		}, lanFail},
		{"4: the members are missing", lanGood, func(string, string) (int, []byte, error) { return 200, []byte(`{"status":"ok"}`), nil }, lanFail},
		{"4: the answer is not JSON", lanGood, func(string, string) (int, []byte, error) { return 200, []byte(`ok`), nil }, lanFail},
		{"setup mode passes with its own typed answer", lanSetup, readyOK, lanPass},
		{"all good", lanGood, readyOK, lanPass},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newLANServer(t)
			s.mode.Store(int32(c.mode))
			if got := s.prober().probe(s.report(), "127.0.0.1:8484", c.ready); got != c.want {
				t.Fatalf("verdict %d, want %d", got, c.want)
			}
		})
	}
}

func TestPinningRejectsADifferentCertificate(t *testing.T) {
	s := newLANServer(t)
	other := newLANServerWith(t, throwawayCert(t)) // another certificate
	rep := lanReport{Addresses: []string{"127.0.0.1"}, Cert: other.pin}
	if got := s.prober().probe(rep, "127.0.0.1:8484", readyOK); got != lanFail {
		t.Fatalf("a certificate that is not the pinned one gave verdict %d", got)
	}
	for _, pin := range []string{"", "xyz", strings.ToUpper(s.pin), s.pin[:63]} {
		rep.Cert = pin
		if got := s.prober().probe(rep, "127.0.0.1:8484", readyOK); got != lanFail {
			t.Fatalf("pin %q gave verdict %d", pin, got)
		}
	}
}

func TestAnAddressThatIsGoneIsUntested(t *testing.T) {
	s := newLANServer(t)
	p := s.prober()
	p.allowed = func(netip.Addr) bool { return true }
	// A documentation address is not an address of this machine: binding it as
	// a source fails with EADDRNOTAVAIL.
	rep := lanReport{Addresses: []string{"192.0.2.77"}, Cert: s.pin}
	if got := p.probe(rep, "127.0.0.1:8484", readyOK); got != lanUntested {
		t.Fatalf("verdict %d, want untested", got)
	}
}

func TestOnlyPrivateAddressesOnPort8484AreProbed(t *testing.T) {
	if productionProber.port != "8484" {
		t.Fatalf("the production port is %q", productionProber.port)
	}
	p := productionProber
	for _, c := range []struct {
		addr string
		ok   bool
	}{
		{"10.0.0.5", true}, {"10.255.255.255", true}, {"172.16.0.1", true}, {"172.31.255.255", true},
		{"192.168.1.9", true}, {"fd00:db8::7", true}, {"fc00::1", true},
		{"172.15.255.255", false}, {"172.32.0.1", false}, {"192.169.0.1", false}, {"11.0.0.1", false},
		{"127.0.0.1", false}, {"::1", false}, {"100.64.0.1", false}, {"169.254.1.1", false},
		{"fe80::1", false}, {"fe80::1%eth0", false}, {"::ffff:10.0.0.1", false}, {"2001:db8::1", false},
		{"0.0.0.0", false}, {"::", false}, {"8.8.8.8", false}, {"", false}, {"not an address", false},
	} {
		_, got := p.target(lanReport{Addresses: []string{c.addr}})
		if got != c.ok {
			t.Errorf("%q: target = %v, want %v", c.addr, got, c.ok)
		}
	}
	// The first usable address is the target; others are ignored.
	a, ok := p.target(lanReport{Addresses: []string{"8.8.8.8", "fe80::1", "192.168.0.7", "10.0.0.5"}})
	if !ok || a.String() != "192.168.0.7" {
		t.Fatalf("target %v %v, want the first private address", a, ok)
	}
	if got := p.probe(lanReport{Addresses: []string{"8.8.8.8", "fe80::1"}}, "127.0.0.1:8484", readyOK); got != lanNA {
		t.Fatalf("no usable address gave verdict %d, want n/a", got)
	}
}

func TestParseLANReport(t *testing.T) {
	good := `{"status":"ok","version":"1","pid":1,"lan":{"addresses":["192.168.0.7"],"cert_sha256":"` + strings.Repeat("a", 64) + `"}}`
	if rep, ok := parseLANReport([]byte(good)); !ok || len(rep.Addresses) != 1 || rep.Cert != strings.Repeat("a", 64) {
		t.Fatalf("%+v %v", rep, ok)
	}
	for name, body := range map[string]string{
		"no lan member":   `{"status":"ok"}`,
		"lan is null":     `{"lan":null}`,
		"lan is a list":   `{"lan":[]}`,
		"unknown member":  `{"lan":{"addresses":[],"cert_sha256":"","extra":1}}`,
		"addresses wrong": `{"lan":{"addresses":"192.168.0.7","cert_sha256":""}}`,
		"not json":        `lan`,
		"too many":        `{"lan":{"addresses":[` + strings.Repeat(`"10.0.0.1",`, 70) + `"10.0.0.2"],"cert_sha256":""}}`,
	} {
		if _, ok := parseLANReport([]byte(body)); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func FuzzParseLANReport(f *testing.F) {
	f.Add([]byte(`{"lan":{"addresses":["192.168.0.7"],"cert_sha256":"` + strings.Repeat("a", 64) + `"}}`))
	f.Add([]byte(`{"lan":{"addresses":[],"cert_sha256":""}}`))
	f.Add([]byte(`{"lan":null}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		rep, ok := parseLANReport(data)
		if !ok {
			return
		}
		// Whatever is accepted is bounded and can only yield a private target.
		if len(rep.Addresses) > 64 {
			t.Fatal("unbounded list")
		}
		if a, ok := productionProber.target(rep); ok && !privateLAN(a) {
			t.Fatalf("target %v is not in the ranges", a)
		}
	})
}

func TestScriptSource(t *testing.T) {
	for in, want := range map[string]string{
		`<script type="module" src="/assets/index-AbC.js"></script>`: "/assets/index-AbC.js",
		`<SCRIPT SRC='/a/b.js'>`:                           "/a/b.js",
		`<link href="/x.css"><script defer src = "/z.js">`: "/z.js",
	} {
		if got, ok := scriptSource([]byte(in)); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{
		``, `<script>alert(1)</script>`, `<script src="https://evil.example/x.js">`, `<script src="//evil.example/x.js">`,
		`<script src="x.js">`, `<script src="/a/../b.js">`, `<script src="/a b.js">`, `<script src="/a?x=1">`,
		`<script src="/` + strings.Repeat("a", 300) + `">`,
	} {
		if got, ok := scriptSource([]byte(in)); ok {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

func TestJavascriptType(t *testing.T) {
	for ct, want := range map[string]bool{
		"text/javascript": true, "text/javascript; charset=utf-8": true, "application/javascript": true, "Text/JavaScript": true,
		"text/html": false, "text/plain": false, "": false, "application/json": false, "text/javascriptx": false,
	} {
		if javascriptType(ct) != want {
			t.Errorf("%q: want %v", ct, want)
		}
	}
}

// ---- in a transaction -----------------------------------------------------

// lanEnv is an activation environment whose /healthz lists the test server.
func lanEnv(t *testing.T) (*tenv, *lanServer) {
	t.Helper()
	v := newActiveEnv(t)
	s := newLANServer(t)
	p := s.prober()
	v.h.lanProbe = &p
	member := fmt.Sprintf(`{"addresses":["127.0.0.1"],"cert_sha256":%q}`, s.pin)
	v.sd.lanMember = map[string]string{installedVersionString: member, "1.1.0": member}
	v.sd.readyBody = `{"status":"ok","account_file":true,"argon2":true}`
	return v, s
}

func TestUpdateWithAWorkingLANPathCommitsWithoutANote(t *testing.T) {
	v, _ := lanEnv(t)
	wantOK(t, v.activate("1.1.0"))
	st, _ := v.readState()
	if st.Last.Outcome != outcomeSuccess || st.Last.ReasonCode != "" {
		t.Fatalf("last %+v", st.Last)
	}
}

func TestUpdateIsRolledBackWhenTheLANPathFails(t *testing.T) {
	for name, mode := range map[string]lanBehavior{
		"script not JavaScript": lanScriptText, "no script": lanNoScript, "session status": lanSessionBad, "empty POST": lanPostLogin401,
	} {
		t.Run(name, func(t *testing.T) {
			v, s := lanEnv(t)
			// The LAN path breaks when the new release runs.
			v.sd.onRestart = func() {
				if target, _ := os.Readlink(filepath.Join(v.root, "current")); strings.HasSuffix(target, "1.1.0") {
					s.mode.Store(int32(mode))
				} else {
					s.mode.Store(int32(lanGood)) // the old release is fine again
				}
			}
			wantOK(t, v.activate("1.1.0"))
			if v.current() != "1.0.0" {
				t.Fatalf("current %q: the update was kept", v.current())
			}
			st, _ := v.readState()
			if st.Last.Outcome != outcomeRolledBack || st.Last.ReasonCode != reasonLANFailed {
				t.Fatalf("last %+v", st.Last)
			}
		})
	}
}

func TestReadyzWithoutTheHashRollsBackToo(t *testing.T) {
	v, _ := lanEnv(t)
	v.sd.readyBody = `{"status":"ok","account_file":true,"argon2":false}`
	v.sd.lanMember["1.0.0"] = "" // the old release lists no LAN: only the new one is checked
	wantOK(t, v.activate("1.1.0"))
	st, _ := v.readState()
	if st.Last.Outcome != outcomeRolledBack || st.Last.ReasonCode != reasonLANFailed {
		t.Fatalf("last %+v", st.Last)
	}
}

func TestAddressGoneIsUntestedAndLoopbackDecides(t *testing.T) {
	v, s := lanEnv(t)
	p := s.prober()
	p.allowed = func(netip.Addr) bool { return true }
	v.h.lanProbe = &p
	member := fmt.Sprintf(`{"addresses":["192.0.2.77"],"cert_sha256":%q}`, s.pin)
	v.sd.lanMember = map[string]string{installedVersionString: member, "1.1.0": member}
	wantOK(t, v.activate("1.1.0"))
	if v.current() != "1.1.0" {
		t.Fatalf("current %q: loopback is healthy and must decide", v.current())
	}
	st, _ := v.readState()
	if st.Last.Outcome != outcomeSuccess || st.Last.ReasonCode != reasonLANUntested {
		t.Fatalf("last %+v", st.Last)
	}
}

func TestBrokenLANPathBeforeTheUpdateDoesNotDecide(t *testing.T) {
	// Broken before, fixed by the update: the update is kept, nothing to report.
	v, s := lanEnv(t)
	s.mode.Store(int32(lanScriptText))
	v.sd.onRestart = func() { s.mode.Store(int32(lanGood)) }
	r := wantOK(t, v.activate("1.1.0"))
	_ = r
	if v.current() != "1.1.0" {
		t.Fatalf("current %q: a LAN path that was broken before must not block the update", v.current())
	}
	if st, _ := v.readState(); st.Last.Outcome != outcomeSuccess || st.Last.ReasonCode != "" {
		t.Fatalf("last %+v", st.Last)
	}

	// Broken before and after: reported as that, the update is kept.
	v, s = lanEnv(t)
	s.mode.Store(int32(lanScriptText))
	wantOK(t, v.activate("1.1.0"))
	if v.current() != "1.1.0" {
		t.Fatalf("current %q", v.current())
	}
	st, _ := v.readState()
	if st.Last.Outcome != outcomeSuccess || st.Last.ReasonCode != reasonLANBrokenBefore {
		t.Fatalf("last %+v", st.Last)
	}
}

func TestBrokenLANPathIsNotCurrentUnhealthy(t *testing.T) {
	v, s := lanEnv(t)
	s.mode.Store(int32(lanIndex500))
	// activate must not answer current_unhealthy for it.
	out := v.activate("1.1.0")
	if strings.Contains(string(out), string(codeCurrentUnhealthy)) {
		t.Fatalf("answer %s", out)
	}
}

func TestOlderServiceWithoutLANMemberHasNoLANCriteria(t *testing.T) {
	v := newActiveEnv(t) // /healthz without `lan`
	wantOK(t, v.activate("1.1.0"))
	if st, _ := v.readState(); st.Last.Outcome != outcomeSuccess || st.Last.ReasonCode != "" {
		t.Fatalf("last %+v", st.Last)
	}
}
