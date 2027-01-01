package server

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// The backup of the settings (ADR 0022): one request, the password in, the
// encrypted file out; what the service keeps besides is in backup_state.go. It runs only while the plugin is switched on and the
// administration mode is open.

// BackupMaker makes one encrypted file.
type BackupMaker interface {
	Create(ctx context.Context, password string, sections []string, grant, cid string) ([]byte, brokerclient.Code)
}

// Backup is what the route needs.
type Backup struct {
	Maker BackupMaker
	// Active says whether the plugin is switched on.
	Active func(ctx context.Context) bool
	// Wait replaces time.Sleep in tests.
	Wait func(time.Duration)
	// StateDir is the service's state; the folder backup below it holds what
	// is kept for the notice and the copy before a restore.
	StateDir string
	// Monitor answers the settings of the plugin Monitoring for the notice.
	Monitor func() *backup.Monitor
	// Log gets the reason of a failure, which the journal shows (Aktivität,
	// Protokoll). Never a password or a content.
	Log      *slog.Logger
	turn     sync.Mutex
	noteLock sync.Mutex
	made     []madeBackup
}

func (b *Backup) wait(d time.Duration) {
	if b.Wait != nil {
		b.Wait(d)
		return
	}
	time.Sleep(d)
}

// failed writes why a step of the backup did not work: a code, nothing else.
func (b *Backup) failed(step, reason string) {
	if b != nil && b.Log != nil {
		b.Log.Warn("backup failed", "step", step, "reason", reason)
	}
}

// WithBackup adds the backup.
func WithBackup(b *Backup) Option { return func(c *config) { c.backup = b } }

// pluginBackup names the plugin in what a restore asks of the shares: that works
// while the plugin Files is off.
const pluginBackup = "backup"

const backupMaxBody = 4 << 10

var errBackupUnavailable = apiError{Code: "backup_unavailable", Message: "The backup is not available.", Recovery: "Switch on the plugin Backup and update the components."}

type backupAPI struct{ authAPI }

// create answers POST /api/v1/backup with the file. The record says that a
// backup was made or failed, and nothing else.
func (a *backupAPI) create(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Password string `json:"password"`
		// Sections are the chosen parts; absent means all.
		Sections []string `json:"sections"`
	}
	if !decodePluginBody(w, r, &body, backupMaxBody) {
		return
	}
	if !backup.ValidSelection(body.Sections) {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	b := a.cfg.backup
	if b == nil || !b.Active(r.Context()) {
		writeError(w, r, http.StatusServiceUnavailable, errBackupUnavailable)
		return
	}
	cid := correlationID(r)
	record := func(code brokerclient.Code) {
		if a.cfg.audit == nil {
			return
		}
		e := audit.Event{User: s.Username, Action: audit.BackupFailed, Target: audit.TargetPlugins, Result: audit.StorageResult(string(code)), CorrelationID: cid}
		if code == brokerclient.CodeSuccess {
			e.Action = audit.BackupCreated
		}
		a.cfg.audit.Record(e)
	}
	grant, ok := a.grant(w, r, s)
	if !ok {
		record(brokerclient.CodeAdminRequired)
		return
	}
	// What is there now is what the file will hold.
	marks := a.marks(r.Context())
	for section := range marks {
		if len(body.Sections) > 0 && !slices.Contains(body.Sections, section) {
			delete(marks, section)
		}
	}
	// The worker derives a key; that takes some seconds on small hardware.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(3 * time.Minute))
	file, code := b.Maker.Create(context.WithoutCancel(r.Context()), body.Password, body.Sections, grant, cid)
	record(code)
	if code != brokerclient.CodeSuccess {
		b.failed("create", string(code))
	}
	switch code {
	case brokerclient.CodeSuccess:
		h := w.Header()
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", `attachment; filename="oarfish.oarfish-backup"`)
		h.Set("Content-Length", strconv.Itoa(len(file)))
		h.Set("Cache-Control", "no-store")
		if id := b.remember(marks); id != "" {
			h.Set(backupIDHeader, id)
		}
		_, _ = w.Write(file)
	case "weak_password":
		writeError(w, r, http.StatusBadRequest, apiError{Code: "weak_password", Message: "The password is too short.", Recovery: "Use at least 12 characters."})
	case brokerclient.CodeAdminRequired:
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case brokerclient.CodeBusy:
		writeError(w, r, http.StatusConflict, apiError{Code: "busy", Message: "A backup is being made.", Recovery: "Wait a moment and try again."})
	case brokerclient.CodeRateLimited:
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again."})
	case brokerclient.CodeUnavailable:
		writeError(w, r, http.StatusConflict, apiError{Code: "backup_no_broker", Message: "The administration service does not answer.", Recovery: "Restart Oarfish and try again."})
	case brokerclient.CodeInternal, brokerclient.CodeJobFailed, brokerclient.CodeTimeout:
		writeError(w, r, http.StatusConflict, apiError{Code: "backup_no_worker", Message: "The backup helper did not answer.", Recovery: "Look at the log of Oarfish, or update the components."})
	default:
		writeError(w, r, http.StatusConflict, apiError{Code: "backup_failed", Message: "The backup could not be made.", Recovery: "Try again. If it stays, update the components."})
	}
}
