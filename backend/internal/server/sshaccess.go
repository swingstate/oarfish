package server

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// SSH access on the page Netzwerk (ADR 0028 W7). The broker does every change;
// the password passes through here to it and to nothing else.

// SSHAccess is what the route needs.
type SSHAccess struct {
	Broker brokerclient.SSHAPI
	NewID  func() string

	mu     sync.Mutex
	at     time.Time
	reason string
}

// WithSSHAccess adds SSH access.
func WithSSHAccess(m *SSHAccess) Option { return func(c *config) { c.sshAccess = m } }

// why is the reason the page has nothing to offer, or "". It is kept for some
// seconds.
func (m *SSHAccess) why(ctx context.Context) string {
	if m == nil || m.Broker == nil || !m.Broker.Available() {
		return HostnameBrokerUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.at.IsZero() && time.Since(m.at) < hardwareUserFresh {
		return m.reason
	}
	st, code := m.Broker.Status(ctx, m.NewID())
	m.reason, m.at = "", time.Now()
	if code != brokerclient.CodeSuccess {
		m.reason = HostnameBrokerUnavailable
	} else if slices.ContainsFunc(brokerclient.SSHActions, func(a brokerclient.SSHAction) bool { return !slices.Contains(st.Operations, a.Op()) }) {
		m.reason = HostnameNeedsComponentSet
	}
	return m.reason
}

type sshAccessAPI struct {
	authAPI
	m *SSHAccess
}

type sshAccessResponse struct {
	SchemaVersion int               `json:"schema_version"`
	Reason        string            `json:"reason"`
	SSH           *brokerclient.SSH `json:"ssh"`
}

var errSSHUnavailable = apiError{Code: "ssh_unavailable", Message: "SSH access cannot be managed here.", Recovery: "Update the components, then reload the page."}

// get says whether the page has something to offer; the state itself needs the
// administration mode and is asked with POST.
func (a *sshAccessAPI) get(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	writeJSON(w, http.StatusOK, sshAccessResponse{SchemaVersion: 1, Reason: a.m.why(r.Context())})
}

// act answers POST /api/v1/network/ssh.
func (a *sshAccessAPI) act(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Action        string `json:"action"`
		PasswordLogin string `json:"password_login"`
		Password      string `json:"password"`
	}
	if !decodePluginBody(w, r, &body, hardwareUserMaxBody) {
		return
	}
	q := brokerclient.SSHRequest{Login: body.PasswordLogin, Password: body.Password}
	var done audit.Action
	switch body.Action {
	case "state":
		q.Action = brokerclient.SSHState
	case "install":
		q.Action, done = brokerclient.SSHInstall, audit.SSHInstallStarted
	case "enable":
		q.Action, done = brokerclient.SSHEnable, audit.SSHEnabled
	case "disable":
		q.Action, done = brokerclient.SSHDisable, audit.SSHDisabled
	case "password_login":
		q.Action, done = brokerclient.SSHPasswordSet, audit.SSHPasswordOff
		if body.PasswordLogin == "on" {
			done = audit.SSHPasswordOn
		}
	default:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.m.why(r.Context()) != "" {
		writeError(w, r, http.StatusServiceUnavailable, errSSHUnavailable)
		return
	}
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	cid := correlationID(r)
	record := func(code brokerclient.Code) {
		if a.cfg.audit == nil || done == "" {
			return
		}
		e := audit.Event{User: s.Username, Action: audit.SSHFailed, Target: audit.TargetDevice, Result: audit.AccountResult(string(code)), CorrelationID: cid}
		if code == brokerclient.CodeSuccess || code == "accepted" {
			e.Action, e.Result = done, audit.AccountResult(string(brokerclient.CodeSuccess))
		}
		a.cfg.audit.Record(e)
	}
	grant, open := a.cfg.admin.Grant(s)
	if !open {
		record(brokerclient.CodeAdminRequired)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), brokerclient.StorageDeadline)
	defer cancel()
	state, code, retry := a.m.Broker.SSH(ctx, q, grant, cid)
	record(code)
	switch code {
	case brokerclient.CodeSuccess:
		writeJSON(w, http.StatusOK, sshAccessResponse{SchemaVersion: 1, SSH: state})
	case "accepted":
		writeJSON(w, http.StatusAccepted, sshAccessResponse{SchemaVersion: 1, SSH: &brokerclient.SSH{Password: "unknown", Installing: true}})
	case brokerclient.CodeBadRequest:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	case brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.CodeRateLimited:
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again.", RetryAfterSeconds: retry})
	case brokerclient.CodeUnavailable:
		writeError(w, r, http.StatusServiceUnavailable, errSSHUnavailable)
	default:
		if !slices.Contains(brokerclient.SSHCodes, code) {
			code = brokerclient.CodeInternal
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The change of SSH access was refused.", Recovery: "Check what was entered and try again."})
	}
}
