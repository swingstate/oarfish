package server

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// The routes of storage (ADR 0018 ST-4, ST-8; ST2):
//
//	GET  /api/v1/storage            the drives, the arrays and what runs
//	GET  /api/v1/storage/health     ?fresh=1  what the drives say about themselves
//	POST /api/v1/storage/action     one change; needs the administration mode
//	GET  /api/v1/storage/operation  ?operation=  the step or the end of a change
//
// The root side decides about every drive again. A model, a label and a mount
// point go to the page and to nobody else: no log line and no audit entry of
// this part carries one.

const (
	// StorageSchemaVersion is the schema of the answers of storage.
	StorageSchemaVersion = 1

	// The reasons why storage cannot be managed here.
	StorageBrokerUnavailable = "broker_unavailable"
	StorageNeedsComponentSet = "needs_component_set"

	// storageHealthAge is how long a health reading is used again (ST-6a).
	storageHealthAge  = 10 * time.Minute
	storageReasonAge  = 15 * time.Second
	storageStatusTime = 10 * time.Second
	maxStorageBody    = 2 << 10
)

// StorageConfig configures StorageManager.
type StorageConfig struct {
	Broker brokerclient.StorageAPI
	NewID  func() string
	Now    func() time.Time // default time.Now
}

// StorageManager is the part of the service for storage. It has no goroutine
// while no change runs.
type StorageManager struct {
	cfg StorageConfig

	mu       sync.Mutex
	reason   string
	reasonAt time.Time
	running  string // the id of the change that is followed

	healthMu sync.Mutex // held during a reading, so that two pages cause one

	seenMu   sync.Mutex
	health   []brokerclient.StorageHealth
	healthAt time.Time
}

// NewStorageManager returns the part.
func NewStorageManager(cfg StorageConfig) *StorageManager {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &StorageManager{cfg: cfg}
}

// WithStorage enables the routes of /api/v1/storage.
func WithStorage(m *StorageManager) Option { return func(c *config) { c.storage = m } }

// Warnings are the drives whose last health reading warns, and when that was.
// It reads nothing: the alerts use what a page has asked for.
func (m *StorageManager) Warnings() ([]string, time.Time) {
	m.seenMu.Lock()
	defer m.seenMu.Unlock()
	var out []string
	for _, h := range m.health {
		if h.Warning {
			out = append(out, h.Name)
		}
	}
	return out, m.healthAt
}

// unavailable is why storage cannot be managed here, or "". It is kept for a
// short time, so that a page does not ask the broker with every load.
func (m *StorageManager) unavailable(ctx context.Context) string {
	m.mu.Lock()
	if !m.reasonAt.IsZero() && m.cfg.Now().Sub(m.reasonAt) < storageReasonAge {
		defer m.mu.Unlock()
		return m.reason
	}
	m.mu.Unlock()
	r := ""
	if !m.cfg.Broker.Available() {
		r = StorageBrokerUnavailable
	} else if st, code := m.cfg.Broker.Status(ctx, m.cfg.NewID()); code != brokerclient.CodeSuccess {
		r = StorageBrokerUnavailable
	} else if !slices.Contains(st.Operations, brokerclient.OpStorageDrives) {
		r = StorageNeedsComponentSet
	}
	m.mu.Lock()
	m.reason, m.reasonAt = r, m.cfg.Now()
	m.mu.Unlock()
	return r
}

// readHealth returns the last reading, or a new one when it is too old or
// fresh is wanted.
func (m *StorageManager) readHealth(ctx context.Context, fresh bool, cid string) ([]brokerclient.StorageHealth, time.Time, brokerclient.Code) {
	asked := m.cfg.Now()
	m.healthMu.Lock()
	defer m.healthMu.Unlock()
	m.seenMu.Lock()
	h, at := m.health, m.healthAt
	m.seenMu.Unlock()
	// A reading that began to run while this request waited is fresh as well.
	if !at.IsZero() && (at.After(asked) || !fresh && asked.Sub(at) < storageHealthAge) {
		return h, at, brokerclient.CodeSuccess
	}
	h, code := m.cfg.Broker.StorageHealth(ctx, cid)
	if code != brokerclient.CodeSuccess {
		return nil, time.Time{}, code
	}
	at = m.cfg.Now()
	m.seenMu.Lock()
	m.health, m.healthAt = h, at
	m.seenMu.Unlock()
	return h, at, code
}

func (m *StorageManager) operation() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

// Running says whether a storage operation is in flight. The scheduler of the
// plugin monitor asks it before it starts a job (ADR 0031 M1: a busy system
// postpones a job).
func (m *StorageManager) Running() bool {
	return m.operation() != ""
}

// ReadHealthNow is a fresh drive health reading through the same path as the
// page Speicher, for the scheduler of the plugin monitor (ADR 0031 M2). It
// updates the cache that Warnings and the dashboard alert reuse, so that a
// sleeping disk is never woken (ADR 0018 ST-6a) and the finding appears with
// its time.
func (m *StorageManager) ReadHealthNow(ctx context.Context, cid string) ([]brokerclient.StorageHealth, time.Time, brokerclient.Code) {
	return m.readHealth(ctx, true, cid)
}

func (m *StorageManager) begin(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.running = id
}

func (m *StorageManager) end(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running == id {
		m.running = ""
	}
}

type storageAPI struct {
	authAPI
	m *StorageManager
}

type storageResponse struct {
	SchemaVersion int `json:"schema_version"`
	// Reason is why storage cannot be managed here, "" when it can; then
	// Storage is there.
	Reason  string                    `json:"reason"`
	Storage *brokerclient.StorageList `json:"storage"`
	// Operation is the id of the change that runs, or "".
	Operation string `json:"operation"`
}

type storageHealthResponse struct {
	SchemaVersion int                          `json:"schema_version"`
	ReadAt        string                       `json:"read_at"`
	Drives        []brokerclient.StorageHealth `json:"drives"`
}

var errStorageUnavailable = apiError{Code: "unavailable", Message: "Storage cannot be managed here.", Recovery: "Check the installation of Oarfish on the hardware."}

func storageRefused(w http.ResponseWriter, r *http.Request, code brokerclient.Code, retry int) {
	switch code {
	case brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.CodeUnavailable, brokerclient.CodeOperationUnknown:
		writeError(w, r, http.StatusServiceUnavailable, errStorageUnavailable)
	case brokerclient.CodeRateLimited:
		if retry > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
		}
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again.", RetryAfterSeconds: retry})
	default:
		if !slices.Contains(brokerclient.StorageCodes, code) {
			code = brokerclient.CodeInternal
		}
		writeError(w, r, http.StatusConflict, apiError{Code: string(code), Message: "The storage request was refused.", Recovery: "Reload the page; the state shown there is current."})
	}
}

// get answers GET /api/v1/storage.
func (a *storageAPI) get(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.m == nil {
		writeJSON(w, http.StatusOK, storageResponse{SchemaVersion: StorageSchemaVersion, Reason: StorageBrokerUnavailable})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), brokerclient.StorageDeadline)
	defer cancel()
	if reason := a.m.unavailable(ctx); reason != "" {
		writeJSON(w, http.StatusOK, storageResponse{SchemaVersion: StorageSchemaVersion, Reason: reason})
		return
	}
	l, code := a.m.cfg.Broker.StorageDrives(ctx, correlationID(r))
	if code != brokerclient.CodeSuccess {
		storageRefused(w, r, code, 0)
		return
	}
	writeJSON(w, http.StatusOK, storageResponse{SchemaVersion: StorageSchemaVersion, Storage: &l, Operation: a.m.operation()})
}

// healthOf answers GET /api/v1/storage/health.
func (a *storageAPI) healthOf(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q, ok := query(w, r, "fresh")
	if !ok {
		return
	}
	if q.Has("fresh") && q.Get("fresh") != "1" {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.m == nil {
		writeError(w, r, http.StatusServiceUnavailable, errStorageUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), brokerclient.StorageDeadline)
	defer cancel()
	h, at, code := a.m.readHealth(ctx, q.Has("fresh"), correlationID(r))
	if code != brokerclient.CodeSuccess {
		storageRefused(w, r, code, 0)
		return
	}
	writeJSON(w, http.StatusOK, storageHealthResponse{SchemaVersion: StorageSchemaVersion, ReadAt: at.UTC().Format(time.RFC3339), Drives: h})
}

// storageDone is the audit action of a change that succeeded.
var storageDone = map[brokerclient.StorageAction]audit.Action{
	brokerclient.StorageMount:          audit.StorageMounted,
	brokerclient.StorageUnmount:        audit.StorageUnmounted,
	brokerclient.StorageFormat:         audit.StorageFormatted,
	brokerclient.StorageArrayCreate:    audit.StorageArrayCreated,
	brokerclient.StorageArrayAdd:       audit.StorageArrayExtended,
	brokerclient.StorageArrayRemove:    audit.StorageArrayRemoved,
	brokerclient.StorageToolInstall:    audit.StorageToolInstalled,
	brokerclient.StorageArrayFormat:    audit.StorageArrayFormatted,
	brokerclient.StorageArrayCheck:     audit.StorageArrayCheckStarted,
	brokerclient.StorageArrayCheckStop: audit.StorageArrayCheckStopped,
}

func (a *storageAPI) record(user, cid string, action brokerclient.StorageAction, code brokerclient.Code) {
	if a.cfg.audit == nil {
		return
	}
	e := audit.Event{User: user, Action: audit.StorageFailed, Target: audit.TargetStorage, Result: audit.StorageResult(string(code)), CorrelationID: cid}
	if code == brokerclient.CodeSuccess {
		e.Action = storageDone[action]
	}
	a.cfg.audit.Record(e)
}

// change answers POST /api/v1/storage/action.
func (a *storageAPI) change(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Action string   `json:"action"`
		ID     string   `json:"id"`
		Drives []string `json:"drives"`
		Name   string   `json:"name"`
		FS     string   `json:"fs"`
		Level  string   `json:"level"`
		Tool   string   `json:"tool"`
		Erase  bool     `json:"erase"`
	}
	if !decodePluginBody(w, r, &body, maxStorageBody) {
		return
	}
	action := brokerclient.StorageAction(body.Action)
	if _, known := storageDone[action]; !known {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.m == nil {
		writeError(w, r, http.StatusServiceUnavailable, errStorageUnavailable)
		return
	}
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return
	}
	cid := correlationID(r)
	grant, open := a.cfg.admin.Grant(s)
	if !open {
		a.record(s.Username, cid, action, brokerclient.CodeAdminRequired)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), brokerclient.StorageDeadline)
	defer cancel()
	code, retry := a.m.cfg.Broker.StorageChange(ctx, brokerclient.StorageRequest{Action: action, ID: body.ID, Drives: body.Drives,
		Name: body.Name, FS: body.FS, Level: body.Level, Tool: body.Tool, Erase: body.Erase}, grant, cid)
	if code == brokerclient.CodeBadRequest {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if code != brokerclient.CodeAccepted {
		a.record(s.Username, cid, action, code)
		storageRefused(w, r, code, retry)
		return
	}
	a.m.begin(cid)
	go a.follow(s.Username, cid, action)
	writeJSON(w, http.StatusOK, packageResponse{SchemaVersion: StorageSchemaVersion, Code: string(code), Operation: cid})
}

// follow asks for the end of a change and records it. The questions also bring
// a change of two runs to its second one (ST-5), so it goes on when the page is
// closed. It exists only while a change runs, and ends with the service.
func (a *storageAPI) follow(user, cid string, action brokerclient.StorageAction) {
	poll := a.cfg.operationPoll
	if poll <= 0 {
		poll = operationPoll
	}
	defer a.m.end(cid)
	t := time.NewTicker(poll)
	defer t.Stop()
	end := time.NewTimer(operationLimit)
	defer end.Stop()
	for {
		select {
		case <-a.cfg.streamsDone:
			return
		case <-end.C:
			a.record(user, cid, action, brokerclient.CodeTimeout)
			return
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), storageStatusTime)
		o, code := a.m.cfg.Broker.OperationStatus(ctx, cid, a.m.cfg.NewID())
		cancel()
		switch {
		case code == brokerclient.CodeSuccess && o.Done:
			a.record(user, cid, action, o.Result)
			return
		case code == brokerclient.CodeSuccess || code == brokerclient.CodeUnavailable || code == brokerclient.CodeBusy || code == brokerclient.CodeRateLimited:
			// It runs, or the broker is between two starts.
		default:
			a.record(user, cid, action, code)
			return
		}
	}
}

// step answers GET /api/v1/storage/operation.
func (a *storageAPI) step(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q, ok := query(w, r, "operation")
	if !ok {
		return
	}
	id := q.Get("operation")
	if !isCorrelationID(id) {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.m == nil {
		writeError(w, r, http.StatusServiceUnavailable, errStorageUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), storageStatusTime)
	defer cancel()
	o, code := a.m.cfg.Broker.OperationStatus(ctx, id, correlationID(r))
	switch code {
	case brokerclient.CodeSuccess:
		if o.Done {
			a.m.end(id) // the page sees the end first and reads the drives next
		}
		writeJSON(w, http.StatusOK, operationResponse{SchemaVersion: StorageSchemaVersion, Operation: o})
	case brokerclient.CodeOperationNotFound:
		writeError(w, r, http.StatusNotFound, apiError{Code: string(code), Message: "This operation is not known.", Recovery: "Reload the page; the state shown there is current."})
	default:
		storageRefused(w, r, code, 0)
	}
}
