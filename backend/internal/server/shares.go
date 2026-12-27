package server

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// Network shares (ADR 0020). The broker keeps the list and does every change;
// the service tries the server of a share before the page or Files touches it,
// because a mounted share whose server stopped answering holds up whoever
// looks into it.

const (
	sharesMaxBody  = 4 << 10
	sharesFresh    = 10 * time.Second // how long a look at the servers counts
	shareProbeWait = 2 * time.Second
	shareLeaves    = time.Second
)

// Shares is what the routes and Files share of the network shares.
type Shares struct {
	Broker brokerclient.SharesAPI
	NewID  func() string
	// Probe tries host:port; nil uses TCP.
	Probe func(ctx context.Context, address string) error

	mu    sync.Mutex
	at    time.Time
	list  []brokerclient.Share
	reach map[string]bool // by id
}

// WithShares adds the network shares.
func WithShares(s *Shares) Option { return func(c *config) { c.shares = s } }

func (m *Shares) probe(ctx context.Context, q brokerclient.Share) bool {
	port := "445"
	if q.Kind == "nfs" {
		port = "2049"
	}
	ctx, cancel := context.WithTimeout(ctx, shareProbeWait)
	defer cancel()
	probe := m.Probe
	if probe == nil {
		probe = func(ctx context.Context, address string) error {
			c, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
			if err == nil {
				c.Close()
			}
			return err
		}
	}
	return probe(ctx, net.JoinHostPort(q.Host, port)) == nil
}

// look reads the list and tries the servers, at most every few seconds.
func (m *Shares) look(ctx context.Context) ([]brokerclient.Share, map[string]bool, brokerclient.Code) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reach != nil && time.Since(m.at) < sharesFresh {
		return m.list, m.reach, brokerclient.CodeSuccess
	}
	list, code := m.Broker.Shares(ctx, "", m.NewID())
	if code != brokerclient.CodeSuccess {
		return nil, nil, code
	}
	reach := make(map[string]bool, len(list))
	var wg sync.WaitGroup
	var lock sync.Mutex
	for _, s := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok := m.probe(ctx, s)
			lock.Lock()
			reach[s.ID] = ok
			lock.Unlock()
		}()
	}
	wg.Wait()
	m.list, m.reach, m.at = list, reach, time.Now()
	return list, reach, code
}

// disconnectAll disconnects every share before Files is switched off, so that
// none is left that nobody can disconnect any more. The list and the passwords
// stay. It answers the names that are still connected, and whether that could be
// read. All shares are asked, also those that are not connected now: one whose
// server is off would come back at the next start of the hardware.
func (m *Shares) disconnectAll(ctx context.Context, grant string, record func(brokerclient.Code)) (left []string, known bool) {
	left = []string{}
	list, code := m.Broker.Shares(ctx, "", m.NewID())
	if code != brokerclient.CodeSuccess {
		return left, false
	}
	if len(list) == 0 {
		return left, true
	}
	for _, s := range list {
		q := brokerclient.ShareRequest{Action: brokerclient.ShareUnmount, ID: s.ID}
		code, _ := m.Broker.ShareChange(ctx, q, grant, m.NewID())
		if code == "volume_in_use" {
			// The worker of a copy that was just stopped may still be leaving.
			time.Sleep(shareLeaves)
			code, _ = m.Broker.ShareChange(ctx, q, grant, m.NewID())
		}
		record(code)
	}
	m.forget()
	if list, code = m.Broker.Shares(ctx, "", m.NewID()); code != brokerclient.CodeSuccess {
		return left, false
	}
	for _, s := range list {
		if s.Mounted {
			left = append(left, s.Name)
		}
	}
	return left, true
}

func (m *Shares) forget() {
	m.mu.Lock()
	m.reach = nil
	m.mu.Unlock()
}

// down reports whether a path below a root leads into a mounted share whose
// server does not answer. names are entries of the path that are acted on.
func (m *Shares) down(ctx context.Context, root, path string, names ...string) bool {
	if m == nil || root != "mnt" {
		return false
	}
	touched := names
	if first, _, _ := strings.Cut(path, "/"); first != "" {
		touched = []string{first}
	}
	if len(touched) == 0 {
		return false
	}
	list, reach, _ := m.look(ctx)
	return slices.ContainsFunc(list, func(s brokerclient.Share) bool {
		return s.Mounted && !reach[s.ID] && slices.Contains(touched, s.Name)
	})
}

var errShareUnreachable = apiError{Code: "share_unreachable", Message: "The server of this share does not answer.", Recovery: "Check that it is on and on the network, then try again."}

// shareDown answers the request when it would look into a silent share.
func (a *filesAPI) shareDown(w http.ResponseWriter, r *http.Request, root, path string, names ...string) bool {
	if !a.cfg.shares.down(r.Context(), root, path, names...) {
		return false
	}
	writeError(w, r, http.StatusConflict, errShareUnreachable)
	return true
}

type sharesAPI struct {
	authAPI
	m *Shares
}

type shareView struct {
	brokerclient.Share
	Reachable bool `json:"reachable"`
}

type sharesResponse struct {
	SchemaVersion int         `json:"schema_version"`
	Shares        []shareView `json:"shares"`
}

var errSharesUnavailable = apiError{Code: "shares_unavailable", Message: "Network shares are not available.", Recovery: "Update the components, then reload the page."}

func (a *sharesAPI) get(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.m == nil {
		writeError(w, r, http.StatusServiceUnavailable, errSharesUnavailable)
		return
	}
	list, reach, code := a.m.look(r.Context())
	if code != brokerclient.CodeSuccess {
		writeError(w, r, http.StatusServiceUnavailable, errSharesUnavailable)
		return
	}
	out := sharesResponse{SchemaVersion: 1, Shares: []shareView{}}
	for _, s := range list {
		out.Shares = append(out.Shares, shareView{s, reach[s.ID]})
	}
	writeJSON(w, http.StatusOK, out)
}

var shareDone = map[brokerclient.ShareAction]audit.Action{
	brokerclient.ShareAdd:     audit.ShareAdded,
	brokerclient.ShareRemove:  audit.ShareRemoved,
	brokerclient.ShareMount:   audit.ShareMounted,
	brokerclient.ShareUnmount: audit.ShareUnmounted,
}

// change answers POST /api/v1/shares/action. The record names what was done and
// how it ended, never the server, the share, the account or the password.
func (a *sharesAPI) change(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Action   string `json:"action"`
		ID       string `json:"id"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
		Host     string `json:"host"`
		Share    string `json:"share"`
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if !decodePluginBody(w, r, &body, sharesMaxBody) {
		return
	}
	action := brokerclient.ShareAction(body.Action)
	done, known := shareDone[action]
	if !known || len(body.Password) > 512 {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.m == nil {
		writeError(w, r, http.StatusServiceUnavailable, errSharesUnavailable)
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
		e := audit.Event{User: s.Username, Action: audit.ShareFailed, Target: audit.TargetFiles, Result: audit.ShareResult(string(code)), CorrelationID: cid}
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
	code, retry := a.m.Broker.ShareChange(ctx, brokerclient.ShareRequest{Action: action, ID: body.ID, Name: body.Name, Kind: body.Kind,
		Host: body.Host, Share: body.Share, User: body.User, Password: body.Password}, grant, cid)
	a.m.forget()
	record(code)
	switch {
	case code == brokerclient.CodeSuccess:
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1})
	case code == brokerclient.CodeBadRequest:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
	case code == brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.SwitchedOff(code):
		writeError(w, r, http.StatusConflict, errFilesOff)
	case code == brokerclient.CodeRateLimited:
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again.", RetryAfterSeconds: retry})
	default:
		if !slices.Contains(brokerclient.ShareCodes, code) {
			code = brokerclient.CodeInternal
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The share request was refused.", Recovery: "Check what was entered and try again."})
	}
}
