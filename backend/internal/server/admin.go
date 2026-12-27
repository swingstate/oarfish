package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/swingstate/oarfish/backend/internal/admin"
	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
)

// The administration mode (ADR 0014 S3, TR1b-1): POST /api/v1/admin opens it
// with the password of the sign-in, DELETE /api/v1/admin ends it. The session
// status says whether it is open and for how long (the "admin" member). The
// grant never leaves the service: it is not in an answer, a header or a log.

// AdminSchemaVersion is the schema of the answers of /api/v1/admin.
const AdminSchemaVersion = 1

// AdminMode is what the routes need of the mode.
type AdminMode interface {
	Open(ctx context.Context, s *auth.Session, password string, minutes int, cid string) (time.Time, error)
	Choosable(ctx context.Context) bool
	Close(ctx context.Context, s *auth.Session, cid string) bool
	Grant(s *auth.Session) (string, bool)
	Remaining(s *auth.Session) (time.Duration, bool)
	Enroll(ctx context.Context, password, cid string) error
	Change(ctx context.Context, s *auth.Session, oldPassword, newPassword, cid string) error
}

var _ AdminMode = (*admin.Mode)(nil)

// WithAdmin enables the administration mode. Without it every route that
// changes something answers admin_unavailable: nothing runs without the mode.
func WithAdmin(m AdminMode) Option { return func(c *config) { c.admin = m } }

var (
	errAdminRequired = apiError{
		Code:     "admin_required",
		Message:  "The administration mode is not open.",
		Recovery: "Enter your password to open it.",
	}
	errAdminUnavailable = apiError{
		Code:     "admin_unavailable",
		Message:  "The administration mode is not available in this build.",
		Recovery: "Restart Oarfish.",
	}
)

// adminView is the "admin" member of the session status and the answer of the
// admin routes: whether the mode is open and for how many whole seconds.
type adminView struct {
	Open             bool `json:"open"`
	RemainingSeconds int  `json:"remaining_seconds"`
}

func (a *authAPI) adminOf(s *auth.Session) adminView {
	if a.cfg.admin == nil {
		return adminView{}
	}
	if d, open := a.cfg.admin.Remaining(s); open {
		return adminView{Open: true, RemainingSeconds: int(d / time.Second)}
	}
	return adminView{}
}

// grant returns the grant of the session's mode. When there is none it has
// written the answer: admin_required, or admin_unavailable without a mode in
// this build.
func (a *authAPI) grant(w http.ResponseWriter, r *http.Request, s *auth.Session) (string, bool) {
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return "", false
	}
	if g, ok := a.cfg.admin.Grant(s); ok {
		return g, true
	}
	writeError(w, r, http.StatusForbidden, errAdminRequired)
	return "", false
}

type adminAPI struct{ authAPI }

// open answers POST /api/v1/admin: the body is the password only. The broker
// checks it (one Argon2id hash, on that side); the service's limiter is used
// only on the one path where the broker has no verifier yet and the service
// checks its own account first.
func (a *adminAPI) open(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	password := body.Password
	body.Password = ""
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	if password == "" || len(password) > 512 {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	// Lane L4: the session's own wait, and its count of wrong passwords. The
	// broker has its own limiter besides this one.
	if wait := a.cfg.auth.SessionAllow(s); wait > 0 {
		a.accountError(w, r, audit.AdminFailed, audit.TargetAdmin, s.Username, &auth.RateLimitedError{RetryAfter: wait})
		return
	}
	_, err := a.cfg.admin.Open(r.Context(), s, password, a.cfg.auth.Profile().AdminLasts(), correlationID(r))
	password = ""
	if err != nil {
		a.openError(w, r, s, err)
		return
	}
	a.cfg.auth.SessionOK(s)
	writeJSON(w, http.StatusOK, struct {
		SchemaVersion int       `json:"schema_version"`
		Admin         adminView `json:"admin"`
	}{AdminSchemaVersion, a.adminOf(s)})
}

func (a *adminAPI) openError(w http.ResponseWriter, r *http.Request, s *auth.Session, err error) {
	var e *admin.Error
	if !errors.As(err, &e) {
		// An error of the service's own account check (the path of the first
		// enrolment): the same answers as for any password check.
		a.accountError(w, r, audit.AdminFailed, audit.TargetAdmin, s.Username, err)
		return
	}
	switch e.Code {
	case "wrong_password":
		if a.cfg.auth.SessionFailed(s) {
			a.accountError(w, r, audit.AdminFailed, audit.TargetAdmin, s.Username, auth.ErrSessionEnded)
			return
		}
		writeError(w, r, http.StatusForbidden, apiError{Code: "wrong_password", Message: "The password is wrong.", Recovery: "Enter your password again."})
	default:
		writeAdminError(w, r, e)
	}
}

// errVerifierMismatch is the answer when the broker's verifier and the account
// hold different passwords (ADR 0014 TP6).
var errVerifierMismatch = apiError{
	Code:     "verifier_mismatch",
	Message:  "The sign-in password and the password of the administration mode differ.",
	Recovery: "Follow \"Lost password\" in docs/AUTH.md: the part about the administration mode's own copy.",
}

// writeAdminError answers the refusals of the broker that the opening of the
// mode and the password change share.
func writeAdminError(w http.ResponseWriter, r *http.Request, e *admin.Error) {
	switch e.Code {
	case "verifier_mismatch":
		writeError(w, r, http.StatusConflict, errVerifierMismatch)
	case "rate_limited":
		secs := retryAfter(w, time.Duration(e.RetryAfterS)*time.Second)
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many attempts.", Recovery: "Wait and try again.", RetryAfterSeconds: secs})
	case "open_rate_limited":
		// No wait: the broker gives none.
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "open_rate_limited", Message: "Too many attempts.", Recovery: "Try again in a minute."})
	case "too_many_grants":
		writeError(w, r, http.StatusConflict, apiError{Code: "too_many_grants", Message: "The administration mode is open in too many sessions.", Recovery: "End it in another session, then try again."})
	case "unavailable":
		writeError(w, r, http.StatusServiceUnavailable, apiError{Code: "unavailable", Message: "The privilege broker cannot be reached.", Recovery: "Check the installation of Oarfish on the device."})
	default:
		writeError(w, r, http.StatusBadGateway, apiError{Code: "internal", Message: "The request failed.", Recovery: "Try again."})
	}
}

// close answers DELETE /api/v1/admin. Ending a mode that is not open is not an
// error.
func (a *adminAPI) close(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	a.cfg.admin.Close(context.WithoutCancel(r.Context()), s, correlationID(r))
	writeJSON(w, http.StatusOK, struct {
		SchemaVersion int       `json:"schema_version"`
		Admin         adminView `json:"admin"`
	}{AdminSchemaVersion, a.adminOf(s)})
}
