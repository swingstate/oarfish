package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

func TestAppFrontKeepsItsPorts(t *testing.T) {
	dir, changes := t.TempDir(), 0
	f := NewAppFront(dir, func() { changes++ })
	f.Set([]int{8085, 8081, 8081, 80, 8484, 0})
	if got := f.Ports(); !slices.Equal(got, []int{8081, 8085}) {
		t.Fatalf("ports = %v", got)
	}
	f.Set([]int{8081, 8085})
	f.Release(8081)
	f.Release(8090)
	if changes != 2 {
		t.Errorf("changes = %d", changes)
	}
	if got := NewAppFront(dir, nil).Ports(); !slices.Equal(got, []int{8085}) {
		t.Errorf("after a restart: %v", got)
	}
	if got := NewAppFront(filepath.Join(dir, "none"), nil).Ports(); len(got) != 0 {
		t.Errorf("without a file: %v", got)
	}
	rows := []brokerclient.Container{{Port: 8080}, {Port: 8082, HTTPS: true}}
	if got := httpsPorts(rows); !slices.Equal(got, []int{8082}) {
		t.Errorf("httpsPorts = %v", got)
	}
}

func TestAppFrontPassesOnWithoutTheCookiesOfOarfish(t *testing.T) {
	var seen http.Header
	var host string
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, host = r.Header.Clone(), r.Host
		w.Header().Add("Set-Cookie", cookieNameTLS+"=stolen; Path=/; Secure")
		w.Header().Add("Set-Cookie", "app=1")
		_, _ = io.WriteString(w, "page")
	}))
	defer app.Close()
	_, p, _ := net.SplitHostPort(app.Listener.Addr().String())
	port, _ := strconv.Atoi(p)
	front := NewAppFront(t.TempDir(), nil)
	on := LANListener{Addr: netip.MustParseAddr("192.168.1.2"), Port: p, Hostname: func() string { return "box" }}
	h := front.handler(port, on)

	r := httptest.NewRequest("GET", "https://box.local:"+p+"/x", nil)
	r.RemoteAddr = "192.168.1.9:5000"
	r.Header.Set("Cookie", cookieNameTLS+"=secret; theme=dark; "+deviceCookie+"=d; "+cookieName+"=s")
	r.Header.Set("X-Real-IP", "10.0.0.1")
	r.Header.Set("X-Forwarded-For", "10.0.0.1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != 200 || w.Body.String() != "page" || host != "box.local:"+p {
		t.Fatalf("code %d, body %q, host %q", w.Code, w.Body, host)
	}
	if got := seen.Get("Cookie"); got != "theme=dark" {
		t.Errorf("Cookie = %q", got)
	}
	if seen.Get("X-Real-IP") != "192.168.1.9" || seen.Get("X-Forwarded-For") != "192.168.1.9" || seen.Get("X-Forwarded-Proto") != "https" {
		t.Errorf("headers = %v", seen)
	}
	if got := w.Header().Values("Set-Cookie"); len(got) != 1 || got[0] != "app=1" {
		t.Errorf("Set-Cookie = %v", got)
	}

	// Another name that points here does not reach the app.
	seen = nil
	other := httptest.NewRequest("GET", "https://evil.example:"+p+"/", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, other)
	if w.Code != http.StatusMisdirectedRequest || seen != nil {
		t.Errorf("code = %d", w.Code)
	}

	app.Close()
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r.Clone(r.Context()))
	if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "127.0.0.1") {
		t.Errorf("app gone: %d %q", w.Code, w.Body)
	}
}

func TestLANAnswersTheAppPortsWithHTTPS(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "the app") }))
	defer app.Close()
	r := newLANRig(t, nil)
	front := NewAppFront(t.TempDir(), r.lan.Sync)
	// The test's app listens on a port outside the range of apps.
	front.transport = &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, app.Listener.Addr().String())
	}}
	r.lan.cfg.Apps = front
	r.addrs.set("box", "192.168.1.2")
	r.lan.Sync()
	front.Set([]int{8081})

	res, body, err := r.get(t, "192.168.1.2:8081", "box.local:8081", "/")
	if err != nil || res.StatusCode != 200 || body != "the app" {
		t.Fatalf("the app: %v %q", err, body)
	}
	if got := r.lan.Status().Addresses; len(got) != 1 {
		t.Errorf("status = %v", got)
	}
	asked := len(r.bind.askedList())
	front.Set(nil)
	r.lan.mu.Lock()
	open := len(r.lan.open)
	r.lan.mu.Unlock()
	if open != 1 || len(r.bind.askedList()) != asked {
		t.Errorf("open = %d after the app is gone", open)
	}
}
