package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/admin"
	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
)

// Session cookie (ADR 0009, E3). On a TLS connection the name carries the
// __Host- prefix, which browsers only accept with Secure, Path=/ and no
// Domain. Secure follows the connection itself (r.TLS), never a forwarded
// header.
const (
	cookieName    = "oarfish_session"
	cookieNameTLS = "__Host-oarfish_session"
	// The device cookie (ADR 0012 N6): "this browser signed in here before".
	deviceCookie    = "oarfish_device"
	deviceCookieTLS = "__Host-oarfish_device"
	csrfHeader      = "X-Oarfish-CSRF"
	// maxAuthBody is the body limit of login, setup and password change (E4).
	maxAuthBody = 1 << 10
	// SessionSchemaVersion is the version of the session status response.
	SessionSchemaVersion = 1
)

// WithAuth puts every /api/v1 route except session status, login and setup
// behind a session of m (D-C46). Without it those routes answer 401.
func WithAuth(m *auth.Manager) Option { return func(c *config) { c.auth = m } }

// WithAudit records account events and rejected requests in l.
func WithAudit(l *audit.Log) Option { return func(c *config) { c.audit = l } }

// WithAllowedHosts adds host names the Host header may carry besides the
// loopback names. G5.1 passes none; it exists for the LAN design (D-D10).
func WithAllowedHosts(names ...string) Option {
	return func(c *config) {
		for _, n := range names {
			c.allowedHosts = append(c.allowedHosts, strings.ToLower(n))
		}
	}
}

// ---- correlation ID ------------------------------------------------------

type ctxKey int

const correlationKey ctxKey = 0

// withCorrelation gives every request a server-made 64-bit correlation ID,
// returned in X-Correlation-ID and in typed errors. A value the client sends
// is ignored.
func withCorrelation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b [8]byte
		_, _ = rand.Read(b[:])
		id := hex.EncodeToString(b[:])
		w.Header().Set("X-Correlation-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), correlationKey, id)))
	})
}

func correlationID(r *http.Request) string {
	id, _ := r.Context().Value(correlationKey).(string)
	return id
}

// ---- Host, Origin, Content-Type, CSRF ------------------------------------

// hostOf returns the host part of a Host header or URL host, without port and
// brackets, in lower case.
func hostOf(hostport string) string {
	h := hostport
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		h = host
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(h, "["), "]"))
}

// hostAllowed is the DNS-rebinding guard (E3, ADR 0012 N5). On the loopback
// listener the Host header must name the device by a loopback address or
// "localhost", or by a configured name; the port is ignored, because an SSH
// tunnel may use another local port. On a LAN listener it must be the name of the
// device with ".local" or the literal address of the listener, with its port.
func hostAllowed(r *http.Request, allowed []string) bool {
	if l := lanOf(r); l != nil {
		return l.hostAllowed(r.Host)
	}
	h := hostOf(r.Host)
	if h == "localhost" {
		return true
	}
	// A literal loopback address cannot be rebound; this covers 127.0.0.1,
	// ::1 and the rest of 127.0.0.0/8, which the listen guard also accepts.
	if ip, err := netip.ParseAddr(h); err == nil && ip.Zone() == "" && ip.Unmap().IsLoopback() {
		return true
	}
	for _, a := range allowed {
		if h == a {
			return true
		}
	}
	return false
}

// originAllowed is the first CSRF layer: a browser that sends Sec-Fetch-Site
// must say same-origin; otherwise Origin must be there and equal the scheme of
// the listener plus the Host header of the request, port included (ADR 0012 N5;
// "http" on loopback, "https" on a LAN listener). A request with neither is
// refused. When both are present, both must pass.
func originAllowed(r *http.Request) bool {
	sfs := r.Header.Get("Sec-Fetch-Site")
	origin := r.Header.Get("Origin")
	if sfs == "" && origin == "" {
		return false
	}
	if sfs != "" && sfs != "same-origin" {
		return false
	}
	if origin == "" {
		return true
	}
	scheme := "http"
	if lanOf(r) != nil {
		scheme = "https"
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != scheme || u.Host == "" || u.Path != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func octetContentType(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/octet-stream"
}

// jsonContentType is the third CSRF layer: an HTML form cannot send JSON.
func jsonContentType(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

// csrfValid is the second layer: the per-session token in X-Oarfish-CSRF.
func csrfValid(r *http.Request, s *auth.Session) bool {
	got := r.Header.Get(csrfHeader)
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.CSRFToken)) == 1
}

// hostGuard refuses every request whose Host header is not allowed, before
// any route sees it. The refusal is recorded with the fixed target of the
// route, or "-" for a path that is no route; the host name that was sent is
// never stored (ADR 0012 N7 item 10, ADR 0009 E7).
func hostGuard(cfg config, next http.Handler) http.Handler {
	a := &authAPI{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(r, cfg.allowedHosts) {
			a.reject(r, apiTarget(r.URL.Path), audit.HostRejected)
			if wantsPage(r) {
				writeHostPage(w, r)
				return
			}
			writeError(w, r, http.StatusForbidden, hostRejected(r))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// apiTarget maps a path to its audit target. The target is fixed per route; a
// path that is not a route is "-", because its text comes from the client.
func apiTarget(path string) audit.Target {
	switch path {
	case "/api/v1/session", "/api/v1/session/mfa":
		return audit.TargetSession
	case "/api/v1/setup":
		return audit.TargetSetup
	case "/api/v1/account/password":
		return audit.TargetPassword
	case "/api/v1/account/mfa", "/api/v1/account/mfa/setup", "/api/v1/account/mfa/enable", "/api/v1/account/mfa/disable", "/api/v1/account/mfa/recovery", "/api/v1/account/mfa/trusted", "/api/v1/account/user", "/api/v1/account/keys", "/api/v1/account", "/api/v1/account/profile", "/api/v1/account/sessions", "/api/v1/changes":
		return audit.TargetAccount
	case "/api/v1/admin":
		return audit.TargetAdmin
	case "/api/v1/about":
		return audit.TargetAbout
	case "/api/v1/device", "/api/v1/network/wifi", "/api/v1/network/ssh", "/api/v1/network/config", "/api/v1/network/test":
		return audit.TargetDevice
	case "/api/v1/host":
		return audit.TargetHost
	case "/api/v1/metrics":
		return audit.TargetMetrics
	case "/api/v1/events":
		return audit.TargetEvents
	case "/api/v1/update", "/api/v1/update/notice", "/api/v1/update/check", "/api/v1/update/apply", "/api/v1/update/discard", "/api/v1/update/channel":
		return audit.TargetUpdate
	case "/api/v1/services", "/api/v1/services/action", "/api/v1/services/usage", "/api/v1/processes", "/api/v1/processes/all", "/api/v1/journal":
		return audit.TargetServices
	case "/api/v1/power":
		return audit.TargetPower
	case "/api/v1/settings", "/api/v1/settings/confirm", "/api/v1/settings/notice":
		return audit.TargetSettings
	case "/api/v1/plugins", "/api/v1/plugins/detail", "/api/v1/plugins/manage", "/api/v1/plugins/view", "/api/v1/plugins/action",
		"/api/v1/plugins/object", "/api/v1/plugins/use", "/api/v1/plugins/package", "/api/v1/plugins/operation",
		"/api/v1/plugins/control", "/api/v1/plugins/connectivity", "/api/v1/plugins/containers", "/api/v1/backup", "/api/v1/backup/inspect", "/api/v1/apps/check",
		"/api/v1/apps/own/folders", "/api/v1/apps/own/plan", "/api/v1/apps/own/settings", "/api/v1/apps/own/create", "/api/v1/apps/registries", "/api/v1/apps/registries/remove", "/api/v1/backup/restore",
		"/api/v1/backup/state", "/api/v1/backup/notice", "/api/v1/backup/saved", "/api/v1/backup/previous":
		return audit.TargetPlugins
	case "/api/v1/boards/check", "/api/v1/boards/upload":
		return audit.TargetDevice
	case "/api/v1/storage", "/api/v1/storage/health", "/api/v1/storage/action", "/api/v1/storage/operation":
		return audit.TargetStorage
	case "/api/v1/monitor", "/api/v1/monitor/history", "/api/v1/monitor/check", "/api/v1/monitor/settings":
		return audit.TargetMonitor
	case "/api/v1/os", "/api/v1/os/action", "/api/v1/os/operation":
		return audit.TargetOS
	case "/api/v1/shares", "/api/v1/shares/action", "/api/v1/files", "/api/v1/files/roots", "/api/v1/files/settings", "/api/v1/files/list", "/api/v1/files/view", "/api/v1/files/download", "/api/v1/files/change", "/api/v1/files/change/cancel", "/api/v1/files/upload", filesUploadPath, filesDownloadPath:
		return audit.TargetFiles
	}
	if strings.HasPrefix(path, filesDownloadPath) || strings.HasPrefix(path, filesUploadPath) {
		return audit.TargetFiles
	}
	return audit.TargetNone
}

// ---- cookie --------------------------------------------------------------

func sessionCookieName(r *http.Request) string {
	if r.TLS != nil {
		return cookieNameTLS
	}
	return cookieName
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(sessionCookieName(r))
	if err != nil {
		return ""
	}
	return c.Value
}

// setSessionCookie sets a session cookie without Max-Age or Expires: the
// browser drops it when it closes, and the server enforces the lifetimes.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName(r), Value: token, Path: "/",
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

func deviceCookieName(r *http.Request) string {
	if r.TLS != nil {
		return deviceCookieTLS
	}
	return deviceCookie
}

// attemptOf says where a sign-in or setup comes from (ADR 0012 N6). The source
// is the remote address of the connection on a LAN listener, never a header;
// a request on the loopback listener has none and is lane L3. The device
// cookie is only a claim until the manager has checked its MAC.
func attemptOf(r *http.Request) auth.Attempt {
	var att auth.Attempt
	if c, err := r.Cookie(deviceCookieName(r)); err == nil {
		att.Device = c.Value
	}
	if c, err := r.Cookie(trustCookieName(r)); err == nil {
		att.Trust = c.Value
	}
	if lanOf(r) != nil {
		att.Remote = netip.IPv4Unspecified() // a source that does not parse is one source
		if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
			att.Remote = ap.Addr()
		}
	}
	return att
}

// setDeviceCookie sets the device cookie after a sign-in or the setup: the
// same id when the browser had a valid one, a new one otherwise, renewed for
// 180 days. It has no meaning but the lane.
func (a *authAPI) setDeviceCookie(w http.ResponseWriter, r *http.Request) {
	prev := attemptOf(r).Device
	v, err := a.cfg.auth.IssueDevice(prev)
	if err != nil {
		return // the sign-in itself succeeded; the browser stays unknown
	}
	http.SetCookie(w, &http.Cookie{
		Name: deviceCookieName(r), Value: v, Path: "/", MaxAge: int(auth.DeviceMaxAge / time.Second),
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName(r), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

// ---- the account endpoints -----------------------------------------------

type authAPI struct{ cfg config }

// session returns the live session of the request's cookie. A cookie that
// names no live session is cleared.
func (a *authAPI) session(w http.ResponseWriter, r *http.Request, activity bool) (*auth.Session, bool) {
	token := sessionToken(r)
	if token == "" {
		return nil, false
	}
	if a.cfg.auth != nil {
		if s, _, ok := a.cfg.auth.Sessions().Lookup(token, activity); ok {
			return s, true
		}
	}
	clearSessionCookie(w, r)
	return nil, false
}

func (a *authAPI) record(r *http.Request, user string, action audit.Action, target audit.Target, result audit.Result) {
	if a.cfg.audit == nil {
		return
	}
	a.cfg.audit.Record(audit.Event{User: user, Action: action, Target: target, Result: result, CorrelationID: correlationID(r)})
}

// reject audits a refused request (aggregated by the audit log).
func (a *authAPI) reject(r *http.Request, target audit.Target, result audit.Result) {
	a.record(r, audit.NoUser, audit.RequestRejected, target, result)
}

// sessionResponse is GET /api/v1/session and the answer to login and setup.
// Username, CSRF token and expiry are present only when authenticated.
type sessionResponse struct {
	SchemaVersion      int    `json:"schema_version"`
	State              string `json:"state"` // setup_required | login_required | mfa_required | authenticated
	Username           string `json:"username,omitempty"`
	CSRFToken          string `json:"csrf_token,omitempty"`
	ExpiresAt          string `json:"expires_at,omitempty"`
	IdleExpiresAt      string `json:"idle_expires_at,omitempty"`
	IdleTimeoutSeconds int    `json:"idle_timeout_seconds,omitempty"`
	// Admin says whether the administration mode of this session is open and
	// for how long (ADR 0014 S3). Present only when authenticated.
	Admin *adminView `json:"admin,omitempty"`
	// DisplayName and StartFolder are the administrator's own choices.
	DisplayName string `json:"display_name,omitempty"`
	StartFolder string `json:"start_folder,omitempty"`
}

func (a *authAPI) authenticated(s *auth.Session, e auth.Expiry) sessionResponse {
	v := a.adminOf(s)
	resp := authenticated(s, e)
	resp.Admin = &v
	if a.cfg.auth != nil {
		p := a.cfg.auth.Profile()
		resp.DisplayName, resp.StartFolder = p.DisplayName, p.StartFolder
	}
	return resp
}

func authenticated(s *auth.Session, e auth.Expiry) sessionResponse {
	return sessionResponse{
		SchemaVersion: SessionSchemaVersion, State: "authenticated", Username: s.Username, CSRFToken: s.CSRFToken,
		ExpiresAt:          e.ExpiresAt.UTC().Format(time.RFC3339),
		IdleExpiresAt:      e.IdleExpiresAt.UTC().Format(time.RFC3339),
		IdleTimeoutSeconds: int(auth.IdleTimeout / time.Second),
	}
}

func (a *authAPI) sessionStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	m := a.cfg.auth
	if m.SetupRequired() {
		writeJSON(w, http.StatusOK, sessionResponse{SchemaVersion: SessionSchemaVersion, State: "setup_required"})
		return
	}
	if token := sessionToken(r); token != "" {
		// Asking for the status is not activity: it does not extend the session.
		if s, e, ok := m.Sessions().Lookup(token, false); ok {
			writeJSON(w, http.StatusOK, a.authenticated(s, e))
			return
		}
		clearSessionCookie(w, r)
	}
	writeJSON(w, http.StatusOK, sessionResponse{SchemaVersion: SessionSchemaVersion, State: "login_required"})
}

// decodeBody reads a small JSON object with exactly the known fields.
func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAuthBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil && dec.More() {
		err = errors.New("trailing data")
	}
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, r, http.StatusRequestEntityTooLarge, apiError{
			Code:     "request_too_large",
			Message:  "The request is too large.",
			Recovery: "Use a shorter user name and password.",
		})
		return false
	}
	writeError(w, r, http.StatusBadRequest, apiError{
		Code:     "invalid_request",
		Message:  "The request could not be read.",
		Recovery: "Reload the page and try again.",
	})
	return false
}

// startSession sets the cookie and answers like GET /api/v1/session. A
// session the request already had is ended first, so a browser holds one.
func (a *authAPI) startSession(w http.ResponseWriter, r *http.Request, token string, s *auth.Session) {
	if old := sessionToken(r); old != "" {
		a.cfg.auth.Logout(old)
	}
	_, e, _ := a.cfg.auth.Sessions().Lookup(token, false)
	setSessionCookie(w, r, token)
	a.setDeviceCookie(w, r)
	writeJSON(w, http.StatusOK, a.authenticated(s, e))
}

func (a *authAPI) login(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	var body struct {
		Username *string `json:"username"`
		Password *string `json:"password"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.Username == nil && body.Password == nil {
		// The probe of the update helper (ADR 0012 N9, criterion 3; D-C115 item
		// 2): an empty JSON object has passed the Host, Origin, content type
		// and route layers and is answered with the typed 400, before a hash, a
		// limiter slot, a device cookie or an audit entry. No sign-in sends it.
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	var username, password string
	if body.Username != nil {
		username = *body.Username
	}
	if body.Password != nil {
		password = *body.Password
	}
	token, s, err := a.cfg.auth.Login(r.Context(), attemptOf(r), username, password)
	var second *auth.MFARequiredError
	if errors.As(err, &second) {
		// The password was right; no session before the code (ADR 0024 T4).
		setChallengeCookie(w, r, second.Challenge)
		writeJSON(w, http.StatusOK, sessionResponse{SchemaVersion: SessionSchemaVersion, State: "mfa_required"})
		return
	}
	if err != nil {
		a.accountError(w, r, audit.LoginFailed, audit.TargetSession, audit.NoUser, err)
		return
	}
	a.record(r, s.Username, audit.LoginSucceeded, audit.TargetSession, audit.Success)
	a.cfg.auth.Sessions().Describe(s, clientName(r.UserAgent()), viaName(r))
	a.startSession(w, r, token, s)
}

func (a *authAPI) setup(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	var body struct {
		SetupToken string `json:"setup_token"`
		Username   string `json:"username"`
		Password   string `json:"password"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	token, s, err := a.cfg.auth.Setup(r.Context(), attemptOf(r), body.SetupToken, body.Username, body.Password)
	if err != nil {
		a.accountError(w, r, audit.LoginFailed, audit.TargetSetup, audit.NoUser, err)
		return
	}
	a.record(r, s.Username, audit.SetupCompleted, audit.TargetSetup, audit.Success)
	// The broker's verifier is made with the account (ADR 0014 S3). If that
	// fails, the first opening of the administration mode enrols it.
	password := body.Password
	body.Password = ""
	if a.cfg.admin != nil {
		_ = a.cfg.admin.Enroll(r.Context(), password, correlationID(r))
	}
	password = ""
	a.cfg.auth.Sessions().Describe(s, clientName(r.UserAgent()), viaName(r))
	a.startSession(w, r, token, s)
}

func (a *authAPI) logout(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	a.cfg.auth.Logout(sessionToken(r))
	clearSessionCookie(w, r)
	a.record(r, s.Username, audit.Logout, audit.TargetSession, audit.Success)
	writeJSON(w, http.StatusOK, sessionResponse{SchemaVersion: SessionSchemaVersion, State: "login_required"})
}

func (a *authAPI) changePassword(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	// The broker replaces its verifier and deletes every grant first; only then
	// is the account stored, and a failure there changes the verifier back (ADR
	// 0014 TP6, A5). A client that leaves does not split the two.
	root := a.rootPassword(context.WithoutCancel(r.Context()), r, s, body.CurrentPassword, body.NewPassword)
	if err := a.cfg.auth.ChangePasswordWith(r.Context(), s, body.CurrentPassword, body.NewPassword, root); err != nil {
		a.changeError(w, r, s, err)
		return
	}
	a.record(r, s.Username, audit.PasswordChanged, audit.TargetPassword, audit.Success)
	body.CurrentPassword, body.NewPassword = "", ""
	_, e, _ := a.cfg.auth.Sessions().Lookup(sessionToken(r), false)
	writeJSON(w, http.StatusOK, a.authenticated(s, e))
}

// rootPassword is the broker's part of a password change, or nil without the
// administration mode in this build.
func (a *authAPI) rootPassword(ctx context.Context, r *http.Request, s *auth.Session, current, next string) auth.RootStep {
	if a.cfg.admin == nil {
		return nil
	}
	cid := correlationID(r)
	return func() (func() error, error) {
		if err := a.cfg.admin.Change(ctx, s, current, next, cid); err != nil {
			return nil, err
		}
		return func() error { return a.cfg.admin.Change(ctx, s, next, current, cid) }, nil
	}
}

// changeError answers a failed password change: the errors of the account as
// everywhere, and those of the broker's side.
func (a *authAPI) changeError(w http.ResponseWriter, r *http.Request, s *auth.Session, err error) {
	var split *auth.RootNotRestoredError
	var e *admin.Error
	switch {
	case errors.As(err, &split):
		a.record(r, s.Username, audit.PasswordChangeFailed, audit.TargetPassword, audit.Failed)
		writeError(w, r, http.StatusConflict, errVerifierMismatch)
	case errors.As(err, &e):
		result := audit.Failed
		switch e.Code {
		case "rate_limited":
			result = audit.RateLimited
		case "open_rate_limited":
			result = audit.OpenRateLimited
		}
		a.record(r, s.Username, audit.PasswordChangeFailed, audit.TargetPassword, result)
		writeAdminError(w, r, e)
	default:
		a.accountError(w, r, audit.PasswordChangeFailed, audit.TargetPassword, s.Username, err)
	}
}

// accountError maps an error of the auth package to a typed API error and
// audits the failure. Only failures that come from a guess are audited as
// failed attempts; a policy error on the password is the user's typo.
func (a *authAPI) accountError(w http.ResponseWriter, r *http.Request, action audit.Action, target audit.Target, user string, err error) {
	var limited *auth.RateLimitedError
	var policy *auth.PolicyError
	switch {
	case errors.As(err, &limited):
		a.record(r, user, action, target, audit.RateLimited)
		secs := retryAfter(w, limited.RetryAfter)
		writeError(w, r, http.StatusTooManyRequests, apiError{
			Code:              "rate_limited",
			Message:           "Too many attempts.",
			Recovery:          "Wait and try again.",
			RetryAfterSeconds: secs,
		})
	case errors.Is(err, auth.ErrInvalidCredentials):
		a.record(r, user, action, target, audit.InvalidCredentials)
		writeError(w, r, http.StatusUnauthorized, apiError{
			Code:     "invalid_credentials",
			Message:  "The user name or the password is wrong.",
			Recovery: "Check both and try again.",
		})
	case errors.Is(err, auth.ErrInvalidSetupToken):
		a.record(r, user, action, target, audit.InvalidSetupToken)
		writeError(w, r, http.StatusForbidden, apiError{
			Code:     "invalid_setup_token",
			Message:  "The setup token is wrong.",
			Recovery: "Read it again on the device with: sudo cat /var/lib/oarfish/setup-token",
		})
	case errors.Is(err, auth.ErrSessionEnded):
		// The 10th wrong password in a row ended the session (lane L4).
		clearSessionCookie(w, r)
		a.record(r, user, action, target, audit.WrongPassword)
		writeError(w, r, http.StatusUnauthorized, apiError{
			Code:     "unauthenticated", // the page goes to the sign-in, like for any ended session
			Message:  "The session ended after too many wrong passwords.",
			Recovery: "Sign in again.",
		})
	case errors.Is(err, auth.ErrWrongPassword):
		a.record(r, user, action, target, audit.WrongPassword)
		writeError(w, r, http.StatusForbidden, apiError{
			Code:     "wrong_password",
			Message:  "The current password is wrong.",
			Recovery: "Enter your current password again.",
		})
	case errors.As(err, &policy):
		if action == audit.PasswordChangeFailed {
			a.record(r, user, action, target, audit.PolicyRejected)
		}
		writeError(w, r, http.StatusBadRequest, apiError{
			Code:     policy.Code,
			Message:  "The user name or the new password does not meet the rules.",
			Recovery: "User name: 1 to 32 characters a-z, 0-9, dot, dash, underscore. Password: 12 to 128 characters, not a common password.",
		})
	case errors.Is(err, auth.ErrSetupDone):
		writeError(w, r, http.StatusConflict, apiError{
			Code:     "setup_not_available",
			Message:  "The administrator account exists already.",
			Recovery: "Sign in.",
		})
	case errors.Is(err, auth.ErrSetupRequired):
		writeError(w, r, http.StatusUnauthorized, errSetupRequired)
	case r.Context().Err() != nil:
		// The client left while waiting for the hash; nobody reads an answer.
	default:
		a.record(r, user, action, target, audit.Failed)
		writeError(w, r, http.StatusServiceUnavailable, apiError{
			Code:     "account_unavailable",
			Message:  "The account could not be read or saved.",
			Recovery: "Try again. If it repeats, look at the service log on the device.",
		})
	}
}

// worksAt lists the address of the listener the request arrived at, as a
// person types it (ADR 0012 N5, N7 item 5): on a LAN listener its name and its
// address; on loopback the loopback address only. A refused Host may be a page
// under DNS rebinding, which can read the answer, so no other address of the
// device is named. Nothing the request sent appears.
func worksAt(r *http.Request) []string {
	if l := lanOf(r); l != nil {
		dns, addr := l.names()
		out := []string{"https://" + hostPort(addr, l.Port)}
		if dns != "" {
			out = append([]string{"https://" + hostPort(dns, l.Port)}, out...)
		}
		return out
	}
	return []string{"http://127.0.0.1:8484"}
}

// hostRejected is the fixed answer to a Host header that is not allowed. It
// names the address of this listener; the sentence about an SSH tunnel is said
// on the loopback listener only.
func hostRejected(r *http.Request) apiError {
	works := strings.Join(worksAt(r), " or ")
	if lanOf(r) != nil {
		return apiError{
			Code:     "host_rejected",
			Message:  "Oarfish answers only to its own name and address.",
			Recovery: "Open " + works + ".",
		}
	}
	return apiError{
		Code:     "host_rejected",
		Message:  "Oarfish answers only to its own addresses.",
		Recovery: "Open " + works + " on the device, or reach the loopback address through an SSH tunnel.",
	}
}
