package server

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
)

// The second factor of the sign-in (ADR 0024). The routes of the account page
// need a session; the second step of the sign-in has only the challenge cookie,
// which opens nothing else.
const (
	challengeCookie    = "oarfish_mfa"
	challengeCookieTLS = "__Host-oarfish_mfa"
)

func challengeCookieName(r *http.Request) string {
	if r.TLS != nil {
		return challengeCookieTLS
	}
	return challengeCookie
}

func setChallengeCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: challengeCookieName(r), Value: token, Path: "/", MaxAge: int(auth.ChallengeTime / time.Second),
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

func clearChallengeCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: challengeCookieName(r), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

var (
	errWrongCode = apiError{
		Code:     "wrong_code",
		Message:  "The code is not valid.",
		Recovery: "Enter the current code of your authenticator app, or a recovery code.",
	}
	errChallengeEnded = apiError{
		Code:     "mfa_expired",
		Message:  "The sign-in has to start again.",
		Recovery: "Enter your user name and password again.",
	}
)

func (a *authAPI) loginCode(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	var body struct {
		Code string `json:"code"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	var challenge string
	if c, err := r.Cookie(challengeCookieName(r)); err == nil {
		challenge = c.Value
	}
	token, s, recovery, err := a.cfg.auth.LoginCode(r.Context(), attemptOf(r), challenge, body.Code)
	switch {
	case errors.Is(err, auth.ErrChallengeEnded):
		clearChallengeCookie(w, r)
		writeError(w, r, http.StatusUnauthorized, errChallengeEnded)
		return
	case errors.Is(err, auth.ErrWrongCode):
		a.record(r, audit.NoUser, audit.MFAFailed, audit.TargetSession, audit.InvalidCredentials)
		writeError(w, r, http.StatusUnauthorized, errWrongCode)
		return
	case err != nil:
		a.accountError(w, r, audit.MFAFailed, audit.TargetSession, audit.NoUser, err)
		return
	}
	clearChallengeCookie(w, r)
	if recovery {
		a.record(r, s.Username, audit.MFARecoveryCodeUsed, audit.TargetSession, audit.Success)
	}
	a.record(r, s.Username, audit.LoginSucceeded, audit.TargetSession, audit.Success)
	a.cfg.auth.Sessions().Describe(s, clientName(r.UserAgent()), viaName(r))
	a.startSession(w, r, token, s)
}

type mfaView struct {
	SchemaVersion int  `json:"schema_version"`
	Enabled       bool `json:"enabled"`
	RecoveryLeft  int  `json:"recovery_codes_left"`
	// RecoveryCodes is present once, in the answer that made them.
	RecoveryCodes []string `json:"recovery_codes,omitempty"`
}

func (a *authAPI) mfaViewOf(codes []string) mfaView {
	on, left := a.cfg.auth.MFAStatus()
	return mfaView{SchemaVersion: 1, Enabled: on, RecoveryLeft: left, RecoveryCodes: codes}
}

func (a *authAPI) mfaStatus(w http.ResponseWriter, _ *http.Request, _ *auth.Session) {
	writeJSON(w, http.StatusOK, a.mfaViewOf(nil))
}

func (a *authAPI) mfaSetup(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	// The name of the hardware tells the entries in the app apart.
	name, _ := os.Hostname()
	name, _, _ = strings.Cut(name, ".")
	secret, uri, err := a.cfg.auth.MFAEnrol(r.Context(), s, body.Password, name)
	body.Password = ""
	if err != nil {
		a.mfaError(w, r, s, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		SchemaVersion int    `json:"schema_version"`
		Secret        string `json:"secret"`
		URI           string `json:"otpauth_uri"`
	}{1, secret, uri})
}

func (a *authAPI) mfaEnable(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Code string `json:"code"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	codes, err := a.cfg.auth.MFAEnable(s, body.Code)
	if err != nil {
		a.mfaError(w, r, s, err)
		return
	}
	a.record(r, s.Username, audit.MFAEnabled, audit.TargetAccount, audit.Success)
	writeJSON(w, http.StatusOK, a.mfaViewOf(codes))
}

type factorBody struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (a *authAPI) mfaDisable(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body factorBody
	if !decodeBody(w, r, &body) {
		return
	}
	recovery, err := a.cfg.auth.MFADisable(r.Context(), s, body.Password, body.Code)
	if recovery {
		a.record(r, s.Username, audit.MFARecoveryCodeUsed, audit.TargetAccount, audit.Success)
	}
	if err != nil {
		a.mfaError(w, r, s, err)
		return
	}
	a.record(r, s.Username, audit.MFADisabled, audit.TargetAccount, audit.Success)
	writeJSON(w, http.StatusOK, a.mfaViewOf(nil))
}

func (a *authAPI) mfaRecovery(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body factorBody
	if !decodeBody(w, r, &body) {
		return
	}
	codes, recovery, err := a.cfg.auth.MFANewRecoveryCodes(r.Context(), s, body.Password, body.Code)
	if recovery {
		a.record(r, s.Username, audit.MFARecoveryCodeUsed, audit.TargetAccount, audit.Success)
	}
	if err != nil {
		a.mfaError(w, r, s, err)
		return
	}
	a.record(r, s.Username, audit.MFARecoveryCodesReplaced, audit.TargetAccount, audit.Success)
	writeJSON(w, http.StatusOK, a.mfaViewOf(codes))
}

// mfaError answers the errors of the account page's routes.
func (a *authAPI) mfaError(w http.ResponseWriter, r *http.Request, s *auth.Session, err error) {
	switch {
	case errors.Is(err, auth.ErrWrongCode):
		a.record(r, s.Username, audit.MFAFailed, audit.TargetAccount, audit.Failed)
		// 403, not 401: the session stays.
		writeError(w, r, http.StatusForbidden, errWrongCode)
	case errors.Is(err, auth.ErrMFAOn), errors.Is(err, auth.ErrMFAOff), errors.Is(err, auth.ErrNoEnrolment):
		writeError(w, r, http.StatusConflict, apiError{
			Code:     "mfa_state",
			Message:  "The second factor is not in the state this step needs.",
			Recovery: "Reload the page and start again.",
		})
	default:
		a.accountError(w, r, audit.MFAFailed, audit.TargetAccount, s.Username, err)
	}
}
