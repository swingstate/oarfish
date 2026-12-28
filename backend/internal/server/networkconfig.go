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

// Network settings on the page Netzwerk (ADR 0028 W3, W5). The broker does every
// change and takes it back by itself unless it is confirmed; no address is
// recorded here.

// NetworkConfig is what the route needs.
type NetworkConfig struct {
	Broker brokerclient.NetworkAPI
	NewID  func() string
	Probe  NetworkProbe

	testing sync.Mutex // one test at a time

	mu     sync.Mutex
	at     time.Time
	reason string
}

// WithNetworkConfig adds the network settings.
func WithNetworkConfig(m *NetworkConfig) Option { return func(c *config) { c.networkConfig = m } }

// why is the reason the page has nothing to offer, or "". It is kept for some
// seconds.
func (m *NetworkConfig) why(ctx context.Context) string {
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
	} else if slices.ContainsFunc(brokerclient.NetworkActions, func(a brokerclient.NetworkAction) bool { return !slices.Contains(st.Operations, a.Op()) }) {
		m.reason = HostnameNeedsComponentSet
	}
	return m.reason
}

type networkConfigAPI struct {
	authAPI
	m *NetworkConfig
}

type networkConfigResponse struct {
	SchemaVersion int                   `json:"schema_version"`
	Reason        string                `json:"reason"`
	Network       *brokerclient.Network `json:"network"`
}

var errNetworkUnavailable = apiError{Code: "network_unavailable", Message: "The network cannot be configured here.", Recovery: "Update the components, then reload the page."}

// get answers with what the interfaces use and whether a change waits.
func (a *networkConfigAPI) get(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	out := networkConfigResponse{SchemaVersion: 1, Reason: a.m.why(r.Context())}
	if out.Reason == "" {
		ctx, cancel := context.WithTimeout(r.Context(), brokerclient.StorageDeadline)
		defer cancel()
		state, code, retry := a.m.Broker.Network(ctx, brokerclient.NetworkRequest{Action: brokerclient.NetworkState}, "", correlationID(r))
		if code != brokerclient.CodeSuccess {
			a.refuse(w, r, code, retry)
			return
		}
		out.Network = state
	}
	writeJSON(w, http.StatusOK, out)
}

// act answers POST /api/v1/network/config.
func (a *networkConfigAPI) act(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Action    string   `json:"action"`
		Interface string   `json:"interface"`
		Servers   []string `json:"servers"`
		Address   string   `json:"address"`
		Router    string   `json:"router"`
		On        bool     `json:"on"`
		Name      string   `json:"name"`
		Password  string   `json:"password"`
		ID        string   `json:"id"`
	}
	if !decodePluginBody(w, r, &body, hardwareUserMaxBody) {
		return
	}
	var q brokerclient.NetworkRequest
	var done audit.Action
	switch body.Action {
	case "dns":
		q, done = brokerclient.NetworkRequest{Action: brokerclient.NetworkDNSSet, Interface: body.Interface, Servers: body.Servers}, audit.NetworkDNSChanged
	case "ipv4":
		q, done = brokerclient.NetworkRequest{Action: brokerclient.NetworkIPv4Set, Interface: body.Interface, Servers: body.Servers, Address: body.Address, Router: body.Router}, audit.NetworkIPv4Changed
	case "cable_only":
		q, done = brokerclient.NetworkRequest{Action: brokerclient.NetworkCable, On: body.On}, audit.NetworkCableOnlyOff
		if body.On {
			done = audit.NetworkCableOnlyOn
		}
	case "wifi_add":
		q, done = brokerclient.NetworkRequest{Action: brokerclient.NetworkWifiAdd, Name: body.Name, Password: body.Password}, audit.NetworkWifiAdded
	case "wifi_forget":
		q, done = brokerclient.NetworkRequest{Action: brokerclient.NetworkForget, ID: body.ID}, audit.NetworkWifiRemoved
	case "confirm":
		q.Action, done = brokerclient.NetworkConfirm, audit.NetworkConfirmed
	case "revert":
		q.Action, done = brokerclient.NetworkRevert, audit.NetworkReverted
	default:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.m.why(r.Context()) != "" {
		writeError(w, r, http.StatusServiceUnavailable, errNetworkUnavailable)
		return
	}
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	cid := correlationID(r)
	record := func(code brokerclient.Code) {
		if a.cfg.audit == nil {
			return
		}
		e := audit.Event{User: s.Username, Action: audit.NetworkFailed, Target: audit.TargetDevice, Result: audit.AccountResult(string(code)), CorrelationID: cid}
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
	_, code, retry := a.m.Broker.Network(ctx, q, grant, cid)
	record(code)
	if code != brokerclient.CodeSuccess {
		a.refuse(w, r, code, retry)
		return
	}
	writeJSON(w, http.StatusOK, networkConfigResponse{SchemaVersion: 1})
}

func (a *networkConfigAPI) refuse(w http.ResponseWriter, r *http.Request, code brokerclient.Code, retry int) {
	switch code {
	case brokerclient.CodeBadRequest:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	case brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.CodeRateLimited:
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again.", RetryAfterSeconds: retry})
	case brokerclient.CodeUnavailable:
		writeError(w, r, http.StatusServiceUnavailable, errNetworkUnavailable)
	default:
		if !slices.Contains(brokerclient.NetworkCodes, code) {
			code = brokerclient.CodeInternal
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The change of the network settings was refused.", Recovery: "Check what was entered and try again."})
	}
}

// Resume asks for the state once after the service started: the broker then
// sets the repeated timer of "Wi-Fi off with cable" again, which a restart of
// the hardware drops.
func (m *NetworkConfig) Resume(ctx context.Context) {
	if m.why(ctx) == "" {
		m.Broker.Network(ctx, brokerclient.NetworkRequest{Action: brokerclient.NetworkState}, "", m.NewID())
	}
}
