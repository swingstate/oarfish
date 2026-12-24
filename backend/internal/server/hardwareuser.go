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

// The user of the hardware (ADR 0021): the one Linux user the administrator is
// linked with, and the SSH keys of that user. The broker keeps the link and
// does every change. Names, keys and the password pass through here to the
// broker or the page and to nothing else.

const (
	hardwareUserMaxBody = 6 << 10 // a key of 3 KiB and a password
	hardwareUserFresh   = 15 * time.Second
)

// HardwareUser is what the routes need.
type HardwareUser struct {
	Broker brokerclient.AccountAPI
	NewID  func() string

	mu     sync.Mutex
	at     time.Time
	reason string
}

// WithHardwareUser adds the user of the hardware.
func WithHardwareUser(m *HardwareUser) Option { return func(c *config) { c.hardwareUser = m } }

// why is the reason the page has nothing to offer, or "": the broker answers
// and knows every operation. It is kept for some seconds.
func (m *HardwareUser) why(ctx context.Context) string {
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
	} else if slices.ContainsFunc(brokerclient.AccountActions, func(a brokerclient.AccountAction) bool { return !slices.Contains(st.Operations, a.Op()) }) {
		m.reason = HostnameNeedsComponentSet
	}
	return m.reason
}

type hardwareUserAPI struct {
	authAPI
	m *HardwareUser
}

type hardwareUserResponse struct {
	SchemaVersion int    `json:"schema_version"`
	Reason        string `json:"reason"`
	Name          string `json:"name"`
	Made          bool   `json:"made"`
}

var errHardwareUserUnavailable = apiError{Code: "account_unavailable", Message: "The users of the hardware are not available.", Recovery: "Update the components, then reload the page."}

func (a *hardwareUserAPI) get(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	out := hardwareUserResponse{SchemaVersion: 1, Reason: a.m.why(r.Context())}
	if out.Reason == "" {
		link, code, _ := a.m.Broker.Account(r.Context(), brokerclient.AccountRequest{Action: brokerclient.AccountLinked}, "", correlationID(r))
		if code != brokerclient.CodeSuccess {
			writeError(w, r, http.StatusServiceUnavailable, errHardwareUserUnavailable)
			return
		}
		out.Name, out.Made = link.Name, link.Made
	}
	writeJSON(w, http.StatusOK, out)
}

// user answers POST /api/v1/account/user.
func (a *hardwareUserAPI) user(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Action string `json:"action"`
		Name   string `json:"name"`
	}
	if !decodePluginBody(w, r, &body, hardwareUserMaxBody) {
		return
	}
	q := brokerclient.AccountRequest{Action: brokerclient.AccountAction(body.Action), Name: body.Name}
	switch q.Action {
	case brokerclient.AccountUsers:
		a.run(w, r, s, q, "")
	case brokerclient.AccountLink:
		a.run(w, r, s, q, audit.AccountUserLinked)
	case brokerclient.AccountCreate:
		a.run(w, r, s, q, audit.AccountUserCreated)
	case brokerclient.AccountUnlink:
		a.run(w, r, s, q, audit.AccountUserUnlinked)
	default:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	}
}

// keys answers POST /api/v1/account/keys.
func (a *hardwareUserAPI) keys(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Action      string `json:"action"`
		Key         string `json:"key"`
		Password    string `json:"password"`
		Fingerprint string `json:"fingerprint"`
		Revision    string `json:"revision"`
	}
	if !decodePluginBody(w, r, &body, hardwareUserMaxBody) {
		return
	}
	switch body.Action {
	case "list":
		a.run(w, r, s, brokerclient.AccountRequest{Action: brokerclient.AccountKeys}, "")
	case "add":
		a.run(w, r, s, brokerclient.AccountRequest{Action: brokerclient.AccountKeyAdd, Key: body.Key, Password: body.Password}, audit.SSHKeyAdded)
	case "remove":
		a.run(w, r, s, brokerclient.AccountRequest{Action: brokerclient.AccountKeyRemove, Fingerprint: body.Fingerprint, Revision: body.Revision}, audit.SSHKeyRemoved)
	default:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	}
}

// run sends one operation to the broker and answers with what it says. done is
// what the audit log gets on success; a look has none and is not recorded.
func (a *hardwareUserAPI) run(w http.ResponseWriter, r *http.Request, s *auth.Session, q brokerclient.AccountRequest, done audit.Action) {
	if a.m.why(r.Context()) != "" {
		writeError(w, r, http.StatusServiceUnavailable, errHardwareUserUnavailable)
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
		e := audit.Event{User: s.Username, Action: audit.AccountUserFailed, Target: audit.TargetAccount, Result: audit.AccountResult(string(code)), CorrelationID: cid}
		if code == brokerclient.CodeSuccess {
			e.Action = done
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
	account, code, retry := a.m.Broker.Account(ctx, q, grant, cid)
	record(code)
	switch code {
	case brokerclient.CodeSuccess:
		writeJSON(w, http.StatusOK, struct {
			SchemaVersion int `json:"schema_version"`
			*brokerclient.Account
		}{1, account})
	case brokerclient.CodeBadRequest:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	case brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.CodeRateLimited:
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again.", RetryAfterSeconds: retry})
	case brokerclient.CodeUnavailable:
		writeError(w, r, http.StatusServiceUnavailable, errHardwareUserUnavailable)
	default:
		if !slices.Contains(brokerclient.AccountCodes, code) {
			code = brokerclient.CodeInternal
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The request about the user of the hardware was refused.", Recovery: "Check what was entered and try again."})
	}
}
