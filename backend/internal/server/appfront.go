// HTTPS for apps whose page works over HTTPS only, such as the web vault of
// Vaultwarden (ADR 0012 A10). The root side publishes such an app on loopback;
// the service answers its port on the addresses of the home network, with its
// own certificate, and passes each request on. The certificate and its key stay
// with the service, and a person who trusts the own authority (A9) trusts the
// apps with it.

package server

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// The file holds the ports, separated by spaces, so that they are answered
// again after a restart without asking the engine.
const appHTTPSFile = "apps-https"

const maxAppFronts = brokerclient.LastDeployPort - brokerclient.FirstDeployPort + 1

// appGateLimits bound the connections of the apps apart from those of Oarfish,
// so that a busy app never keeps a person out of Oarfish.
var appGateLimits = GateLimits{LANTotal: 96, PerSource: 32, Handshakes: 4, HandshakeTimeout: 5 * time.Second, Reserve: 16}

// AppFront keeps which ports are answered over HTTPS.
type AppFront struct {
	file      string
	changed   func()
	gate      *Gate
	transport http.RoundTripper

	mu    sync.Mutex
	ports []int // sorted
}

// NewAppFront reads the ports kept in the state directory; changed is called
// after every change of them.
func NewAppFront(stateDir string, changed func()) *AppFront {
	f := &AppFront{file: filepath.Join(stateDir, appHTTPSFile), changed: changed, gate: NewGate(appGateLimits),
		// No proxy of the environment: the target is always this hardware.
		transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute}}
	if r, err := os.Open(f.file); err == nil {
		defer r.Close()
		if data, err := io.ReadAll(io.LimitReader(r, 256)); err == nil {
			var ports []int
			for _, w := range strings.Fields(string(data)) {
				if n, err := strconv.Atoi(w); err == nil {
					ports = append(ports, n)
				}
			}
			f.ports = cleanPorts(ports)
		}
	}
	return f
}

// WithAppFront lets the list of containers say which ports need HTTPS.
func WithAppFront(f *AppFront) Option { return func(c *config) { c.appFront = f } }

// cleanPorts keeps the ports of the range of apps, sorted and each once.
func cleanPorts(ports []int) []int {
	out := []int{}
	for _, p := range ports {
		if p >= brokerclient.FirstDeployPort && p <= brokerclient.LastDeployPort {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	out = slices.Compact(out)
	return out[:min(len(out), maxAppFronts)]
}

func httpsPorts(rows []brokerclient.Container) []int {
	var ports []int
	for _, r := range rows {
		if r.HTTPS {
			ports = append(ports, r.Port)
		}
	}
	return ports
}

// Ports are the ports answered over HTTPS.
func (f *AppFront) Ports() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.ports)
}

// Set takes the ports of the apps that exist now.
func (f *AppFront) Set(ports []int) {
	f.update(func([]int) []int { return ports })
}

// Release gives a port up, for a new app that is about to use it.
func (f *AppFront) Release(port int) {
	f.update(func(now []int) []int { return slices.DeleteFunc(now, func(p int) bool { return p == port }) })
}

func (f *AppFront) update(next func([]int) []int) {
	f.mu.Lock()
	ports := cleanPorts(next(slices.Clone(f.ports)))
	if slices.Equal(ports, f.ports) {
		f.mu.Unlock()
		return
	}
	f.ports = ports
	words := make([]string, len(ports))
	for i, p := range ports {
		words[i] = strconv.Itoa(p)
	}
	// A file that cannot be written only means that the next start waits for
	// the page Apps.
	_ = securefile.WriteAtomic(f.file, []byte(strings.Join(words, " ")+"\n"))
	f.mu.Unlock()
	if f.changed != nil {
		f.changed()
	}
}

// oarfishCookies are never handed to an app. A browser keeps cookies by name of
// the host and not by port, so it sends those of Oarfish to an app too.
var oarfishCookies = []string{cookieName, cookieNameTLS, deviceCookie, deviceCookieTLS}

func stripOarfishCookies(h http.Header) {
	var keep []string
	for _, line := range h.Values("Cookie") {
		for _, pair := range strings.Split(line, ";") {
			name, _, _ := strings.Cut(strings.TrimSpace(pair), "=")
			if name != "" && !slices.Contains(oarfishCookies, strings.TrimSpace(name)) {
				keep = append(keep, strings.TrimSpace(pair))
			}
		}
	}
	h.Del("Cookie")
	if len(keep) > 0 {
		h.Set("Cookie", strings.Join(keep, "; "))
	}
}

// stripSetCookies keeps an app from replacing a cookie of Oarfish.
func stripSetCookies(h http.Header) {
	lines := h.Values("Set-Cookie")
	h.Del("Set-Cookie")
	for _, line := range lines {
		name, _, _ := strings.Cut(line, "=")
		if !slices.Contains(oarfishCookies, strings.TrimSpace(name)) {
			h.Add("Set-Cookie", line)
		}
	}
}

// handler passes the requests of one listener on to the app's loopback port.
// Nothing of a request is logged: an address can hold a token.
func (f *AppFront) handler(port int, on LANListener) http.Handler {
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			r.SetXForwarded()
			if host, _, err := net.SplitHostPort(r.In.RemoteAddr); err == nil {
				r.Out.Header.Set("X-Real-IP", host)
			}
			stripOarfishCookies(r.Out.Header)
		},
		ModifyResponse: func(res *http.Response) error {
			stripSetCookies(res.Header)
			return nil
		},
		Transport: f.transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "The app does not answer. Look on the page Apps of Oarfish whether it runs.", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The Host check of the LAN listeners (ADR 0012 N5): no other name
		// that points here reaches the app.
		if !on.hostAllowed(r.Host) {
			http.Error(w, "This address is not one of this hardware.", http.StatusMisdirectedRequest)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

// server is the HTTPS server of one app's listener. An upload and a connection
// that stays open for notices may take long, so only the header and an idle
// connection have a time limit.
func (f *AppFront) server(ctx context.Context, port int, on LANListener) *http.Server {
	return &http.Server{
		Handler:           f.handler(port, on),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
}
