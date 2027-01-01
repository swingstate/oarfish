// Package server implements the Oarfish HTTP surface.
package server

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/version"
)

// Option configures NewHandler.
type Option func(*config)

type config struct {
	device  DeviceSource
	host    HostSource
	metrics *metricsConfig
	// streamsDone is closed when the server shuts down, so that open event
	// streams end and Shutdown does not wait for them.
	streamsDone   <-chan struct{}
	auth          *auth.Manager
	audit         *audit.Log
	allowedHosts  []string
	appList       *AppList
	boards        *Boards
	own           *Own
	updater       UpdateService
	services      ServiceControl
	usage         UsageReader
	processes     ProcessReader
	power         *PowerConfig
	admin         AdminMode
	authority     func() []byte
	lan           func() LANStatus
	lanInfo       func() LANInfo
	tailnetInfo   func(*http.Request) TailnetInfo
	deviceName    *DeviceName
	nameUpdates   HostnameUpdates
	about         *AboutConfig
	settings      SettingsControl
	plugins       PluginHost
	objects       HostObjects
	appPlace      AppPlace
	appFront      *AppFront
	files         FilesSource
	filesTrash    func() int
	filesActive   func(ctx context.Context) bool
	filesTrashSet func(int) error
	shares        *Shares
	wifi          *wifiCache
	backup        *Backup
	journal       JournalReader
	hardwareUser  *HardwareUser
	sshAccess     *SSHAccess
	networkConfig *NetworkConfig
	storage       *StorageManager
	monitor       MonitorSource
	monitorActive func(ctx context.Context) bool
	// monitorSync brings the scheduler of the plugin monitor to the state of
	// the plugin after a change of it (ADR 0031 M1).
	monitorSync func(ctx context.Context)
	os          OSBroker
	newOSID     func() string
	views       *viewCounter
	// operationPoll overrides how often a package operation is followed; tests
	// use a short one.
	operationPoll time.Duration
}

// WithDevice enables GET /api/v1/device, backed by src.
func WithDevice(src DeviceSource) Option {
	return func(c *config) { c.device = src }
}

// NewHandler returns the HTTP handler serving /healthz, the API under /api/
// and the given frontend assets. Every request gets a correlation ID and the
// security headers, and is refused unless its Host header names the device by
// a loopback name (DNS rebinding, ADR 0009 E3). /healthz and the frontend files
// are public; the API is behind the session rules of apiHandler.
func NewHandler(assets fs.FS, opts ...Option) http.Handler {
	var cfg config
	for _, o := range opts {
		o(&cfg)
	}
	streamsCtx, closeStreams := context.WithCancel(context.Background())
	cfg.streamsDone = streamsCtx.Done()
	cfg.views = newViewCounter(maxViewsPerSession)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthzHandler(cfg))
	mux.HandleFunc("GET /readyz", readyHandler(cfg, assets))
	mux.HandleFunc("GET "+authorityPath, authorityHandler(cfg))
	mux.Handle("GET /", staticHandler(assets))
	api := apiHandler(cfg)
	return &handler{closeStreams: closeStreams, Handler: withCorrelation(securityHeaders(hostGuard(cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// /api/ is routed by prefix, not by the mux, so that every method and
		// every unknown path under it gets the same typed JSON error.
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	}))))}
}

// handler is the http.Handler NewHandler returns. New registers CloseStreams
// as the server's shutdown hook.
type handler struct {
	http.Handler
	closeStreams context.CancelFunc
}

// CloseStreams ends all open event streams. Without it a graceful Shutdown
// would wait for browsers that keep their stream open until its timeout.
func (h *handler) CloseStreams() { h.closeStreams() }

// Timeouts are the http.Server timeouts. WriteTimeout bounds a whole response,
// which suits every endpoint except the event stream; that handler sets its
// own write deadline before each write (see handleEvents).
type Timeouts struct {
	ReadHeader, Read, Write, Idle time.Duration
}

// DefaultTimeouts are the conservative production values.
var DefaultTimeouts = Timeouts{ReadHeader: 5 * time.Second, Read: 15 * time.Second, Write: 30 * time.Second, Idle: 60 * time.Second}

// New returns an http.Server for addr with conservative timeouts.
func New(addr string, handler http.Handler) *http.Server {
	return NewWithTimeouts(addr, handler, DefaultTimeouts)
}

// NewWithTimeouts is New with explicit timeouts; tests use short ones.
func NewWithTimeouts(addr string, handler http.Handler, t Timeouts) *http.Server {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: t.ReadHeader,
		ReadTimeout:       t.Read,
		WriteTimeout:      t.Write,
		IdleTimeout:       t.Idle,
		MaxHeaderBytes:    16 << 10,
	}
	if c, ok := handler.(interface{ CloseStreams() }); ok {
		srv.RegisterOnShutdown(c.CloseStreams)
	}
	return srv
}

// WithAuthority serves the certificate of the own authority (ADR 0012 A9) at
// /ca.crt. It is public data: every device that is to trust it loads it before
// it can open the pages without a warning.
func WithAuthority(der func() []byte) Option { return func(c *config) { c.authority = der } }

// The path and the headers of the certificate. The type makes iOS offer the
// profile; a Mac opens the file with the Keychain.
const (
	authorityPath        = "/ca.crt"
	authorityType        = "application/x-x509-ca-cert"
	authorityDisposition = `attachment; filename="oarfish-ca.crt"`
)

func authorityHandler(cfg config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var der []byte
		if cfg.authority != nil {
			der = cfg.authority()
		}
		if der == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", authorityType)
		w.Header().Set("Content-Disposition", authorityDisposition)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(der)
	}
}

// healthz is the public health answer (ADR 0010 A11.2, D-C57, D-C68). The
// version is public (specification 10.3); the process ID lets the update
// helper compare it with the MainPID of systemd, so that another process on
// the loopback port cannot pass the check. The installer only looks for
// "status":"ok", so the order of the members matters and status stays first.
// On loopback it also names the LAN addresses with an open listener and the
// certificate in use (ADR 0012 N9); an older reader ignores the member
// (ADR 0010 U15 rule 6).
type healthz struct {
	Status  string     `json:"status"`
	Version string     `json:"version"`
	PID     int        `json:"pid"`
	LAN     *LANStatus `json:"lan,omitempty"`
}

// healthzLAN is the answer on a LAN listener: no process ID (ADR 0012 N7 item 6).
type healthzLAN struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// LANStatus is the `lan` member of /healthz on loopback.
type LANStatus struct {
	// Addresses are the LAN addresses with an open listener, sorted.
	Addresses []string `json:"addresses"`
	// CertSHA256 is the SHA-256 of the certificate in use, 64 lower-case hex
	// digits, or empty while there is none.
	CertSHA256 string `json:"cert_sha256"`
}

// WithLAN gives /healthz on loopback its `lan` member (ADR 0012 N9).
func WithLAN(status func() LANStatus) Option { return func(c *config) { c.lan = status } }

func healthzHandler(cfg config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if lanOf(r) != nil {
			writeJSON(w, http.StatusOK, healthzLAN{Status: "ok", Version: version.Version})
			return
		}
		h := healthz{Status: "ok", Version: version.Version, PID: os.Getpid()}
		if cfg.lan != nil {
			st := cfg.lan()
			if st.Addresses == nil {
				st.Addresses = []string{}
			}
			h.LAN = &st
		}
		writeJSON(w, http.StatusOK, h)
	}
}

// readyz is the answer of /readyz. status stays first; an older reader looks
// at it only (ADR 0010 U15 rule 6).
type readyz struct {
	Status      string `json:"status"`
	AccountFile bool   `json:"account_file"`
	Argon2      bool   `json:"argon2"`
}

// readyHandler answers /readyz (specification 13.1, ADR 0010 A11.2): the
// configuration (the access store and the audit log were opened), the profiles
// (the detection result exists and names a profile, which needs the embedded
// profile registry) and
// the required local resources (the embedded frontend has its index.html) are
// ready. The checks look at memory only and do no disk access. Not ready is
// 503 with a body that does not contain "status":"ok".
func readyHandler(cfg config, assets fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if lanOf(r) != nil {
			// The helper asks over loopback; nobody in the network needs this.
			writeError(w, r, http.StatusNotFound, apiError{
				Code:     "not_found",
				Message:  "This address does not exist.",
				Recovery: "Open the Oarfish page.",
			})
			return
		}
		ready := cfg.auth != nil && cfg.audit != nil && cfg.device != nil && cfg.device.Result().Profile.ID != ""
		if ready {
			_, err := fs.Stat(assets, "index.html")
			ready = err == nil
		}
		if !ready {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
			return
		}
		// The members of N9, criterion 4: the account file parses (read again
		// now; it is a few hundred bytes) and one hash on the dummy hash ran
		// since the start (made once at start, off the request path).
		writeJSON(w, http.StatusOK, readyz{Status: "ok", AccountFile: cfg.auth.AccountFileOK(), Argon2: cfg.auth.HashReady()})
	}
}

// staticHandler serves the embedded frontend. A build without frontend assets
// answers 503 rather than a misleading 404.
//
// Caching (task N0, ADR 0011 A8.8): the embedded files have no modification
// time, so the file server sends no validator and no Cache-Control, and a
// browser may keep showing the page of the previous version after an update.
// index.html and every other file without a content hash in its name are
// therefore sent with "no-cache" (the browser must ask again before it uses a
// copy). A file that Vite names by its content hash cannot change under its
// name and may be kept; an answer for a name that does not exist is not.
func staticHandler(assets fs.FS) http.Handler {
	files := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(assets, "index.html"); err != nil {
			http.Error(w, "frontend assets are not embedded in this build", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", cacheControlFor(assets, r.URL.Path))
		files.ServeHTTP(w, r)
	})
}

// hashedAsset is the name Vite gives a built file: assets/<name>-<hash>.<ext>,
// the hash 8 or more characters of the URL-safe base64 alphabet.
var hashedAsset = regexp.MustCompile(`^assets/[A-Za-z0-9_.-]+-[A-Za-z0-9_-]{8,}\.[a-z0-9]{1,8}$`)

// Cache-Control values of the frontend.
const (
	cacheRevalidate = "no-cache"
	cacheImmutable  = "public, max-age=31536000, immutable"
)

func cacheControlFor(assets fs.FS, urlPath string) string {
	name := strings.TrimPrefix(urlPath, "/")
	if !hashedAsset.MatchString(name) || strings.Contains(name, "..") {
		return cacheRevalidate
	}
	if info, err := fs.Stat(assets, name); err != nil || info.IsDir() {
		return cacheRevalidate
	}
	return cacheImmutable
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
