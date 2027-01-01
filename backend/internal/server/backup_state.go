package server

// What the service keeps for Backup on disk (ADR 0022 A4): the fingerprints of
// what was last saved, the switch of the notice, and the copy that was made
// before the last restore. All of it lies in one folder of the service's state.
// Nothing of it is in clear text: a fingerprint is a hash, the copy is an
// encrypted file as a download is.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/settings"
)

const (
	backupDir      = "backup"
	backupNoteFile = "notice.json"
	backupCopyFile = "before-restore.oarfish-backup"
	// backupIDHeader names the backup that was just made, so that the page can
	// say later that it has reached its target.
	backupIDHeader = "X-Backup-Id"
	// backupMadeKept is how many made and not yet saved backups are remembered.
	backupMadeKept = 4
)

// backupNote is the content of notice.json.
type backupNote struct {
	// Off switches the notice off; the zero value is on.
	Off bool `json:"off,omitempty"`
	// Saved is the fingerprint of each section as it was last saved.
	Saved map[string]string `json:"saved,omitempty"`
	// Apps counts the changes of app settings. Their values are not readable
	// for the service, so a change is counted where it happens.
	Apps int `json:"apps,omitempty"`
}

var (
	errNotKept      = apiError{Code: "backup_not_kept", Message: "That could not be stored.", Recovery: "Try again."}
	errNoSuchBackup = apiError{Code: "no_such_backup", Message: "There is no such backup.", Recovery: "Load the page again."}
)

type madeBackup struct {
	id    string
	marks map[string]string
}

func (b *Backup) path(name string) string { return filepath.Join(b.StateDir, backupDir, name) }

func (b *Backup) note() backupNote {
	var n backupNote
	if data, err := os.ReadFile(b.path(backupNoteFile)); err == nil && len(data) <= 4<<10 {
		if json.Unmarshal(data, &n) != nil {
			return backupNote{}
		}
	}
	return n
}

// keep writes a file of the folder in one step, readable by the service only.
func (b *Backup) keep(name string, data []byte) error {
	if b.StateDir == "" {
		return errors.New("backup: no state folder")
	}
	dir := filepath.Join(b.StateDir, backupDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if c := f.Close(); err == nil {
		err = c
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

func (b *Backup) changeNote(change func(*backupNote)) error {
	b.noteLock.Lock()
	defer b.noteLock.Unlock()
	n := b.note()
	change(&n)
	data, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return b.keep(backupNoteFile, data)
}

// AppsChanged records that the settings of an app are not what they were.
func (b *Backup) AppsChanged() {
	if b == nil || b.StateDir == "" {
		return
	}
	if err := b.changeNote(func(n *backupNote) { n.Apps++ }); err != nil {
		b.failed("notice", "not_stored")
	}
}

// remember holds the fingerprints of a backup that was made until the page says
// that it was saved.
func (b *Backup) remember(marks map[string]string) string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	id := hex.EncodeToString(raw)
	b.noteLock.Lock()
	defer b.noteLock.Unlock()
	b.made = append(b.made, madeBackup{id, marks})
	if len(b.made) > backupMadeKept {
		b.made = b.made[len(b.made)-backupMadeKept:]
	}
	return id
}

func (b *Backup) recall(id string) map[string]string {
	b.noteLock.Lock()
	defer b.noteLock.Unlock()
	for _, m := range b.made {
		if m.id == id {
			return m.marks
		}
	}
	return nil
}

func fingerprint(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// marks are the fingerprints of the saved items as they are now. A section that
// cannot be read now has none.
func (a *backupAPI) marks(ctx context.Context) map[string]string {
	b, out := a.cfg.backup, map[string]string{}
	if data, err := os.ReadFile(auth.AccountPath(b.StateDir)); err == nil {
		if acc, err := auth.DecodeAccount(data); err == nil {
			p := a.cfg.auth.Profile()
			out[backup.SectionAccount] = fingerprint([]string{acc.Username, acc.PasswordHash, p.DisplayName, p.StartFolder})
		}
	}
	// A settings file that was never written stands for the defaults.
	var set settings.Settings
	data, err := os.ReadFile(filepath.Join(b.StateDir, "settings.json"))
	if err == nil {
		set, err = settings.Decode(data)
	}
	if err == nil || errors.Is(err, os.ErrNotExist) {
		trash, logMB, free := 0, 0, 0
		if a.cfg.filesTrash != nil {
			trash = a.cfg.filesTrash()
		}
		if a.cfg.appPlace != nil {
			logMB, free = a.cfg.appPlace.AppLimits()
		}
		items := []any{set.LAN, set.Tailnet, set.UpdateNoticeOff, trash, logMB, free}
		if b.Monitor != nil {
			items = append(items, b.Monitor())
		}
		out[backup.SectionSettings] = fingerprint(items)
	}
	if n := b.note().Apps; n > 0 {
		out[backup.SectionApps] = fingerprint(n)
	}
	if a.cfg.shares != nil {
		if list, code := a.cfg.shares.Broker.Shares(ctx, pluginBackup, a.cfg.shares.NewID()); code == brokerclient.CodeSuccess {
			rows := []string{}
			for _, q := range list {
				rows = append(rows, strings.Join([]string{q.Name, q.Kind, q.Host, q.Share, q.User}, "\x00"))
			}
			slices.Sort(rows)
			out[backup.SectionShares] = fingerprint(rows)
		}
	}
	return out
}

// on answers for the routes of the state: the plugin must be switched on.
func (a *backupAPI) on(w http.ResponseWriter, r *http.Request) (*Backup, bool) {
	b := a.cfg.backup
	if b == nil || b.StateDir == "" || !b.Active(r.Context()) {
		writeError(w, r, http.StatusServiceUnavailable, errBackupUnavailable)
		return nil, false
	}
	return b, true
}

type backupStateResponse struct {
	SchemaVersion int `json:"schema_version"`
	// Notice says that the notice is switched on; Pending that something that
	// a backup holds was not saved yet.
	Notice  bool `json:"notice"`
	Pending bool `json:"pending"`
	// Previous is when the copy before the last restore was made.
	Previous *time.Time `json:"previous,omitempty"`
}

// state answers GET /api/v1/backup/state.
func (a *backupAPI) state(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	b, ok := a.on(w, r)
	if !ok {
		return
	}
	n := b.note()
	out := backupStateResponse{SchemaVersion: 1, Notice: !n.Off}
	// With the notice off nothing is compared.
	if !n.Off {
		for section, mark := range a.marks(r.Context()) {
			if n.Saved[section] != mark {
				out.Pending = true
			}
		}
	}
	if info, err := os.Stat(b.path(backupCopyFile)); err == nil {
		at := info.ModTime().UTC()
		out.Previous = &at
	}
	writeJSON(w, http.StatusOK, out)
}

// notice answers POST /api/v1/backup/notice {on}.
func (a *backupAPI) notice(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		On bool `json:"on"`
	}
	if !decodePluginBody(w, r, &body, backupMaxBody) {
		return
	}
	b, ok := a.on(w, r)
	if !ok {
		return
	}
	if _, ok := a.grant(w, r, s); !ok {
		return
	}
	if err := b.changeNote(func(n *backupNote) { n.Off = !body.On }); err != nil {
		writeError(w, r, http.StatusInternalServerError, errNotKept)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// saved answers POST /api/v1/backup/saved {id}: the backup of this id reached
// its target. Only the sections it holds count as saved.
func (a *backupAPI) saved(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID string `json:"id"`
	}
	if !decodePluginBody(w, r, &body, backupMaxBody) {
		return
	}
	b, ok := a.on(w, r)
	if !ok {
		return
	}
	marks := b.recall(body.ID)
	if marks == nil {
		writeError(w, r, http.StatusNotFound, errNoSuchBackup)
		return
	}
	err := b.changeNote(func(n *backupNote) {
		if n.Saved == nil {
			n.Saved = map[string]string{}
		}
		for section, mark := range marks {
			n.Saved[section] = mark
		}
	})
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, errNotKept)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// previous answers POST /api/v1/backup/previous with the copy that was made
// before the last restore, to be restored like any other backup.
func (a *backupAPI) previous(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct{}
	if !decodePluginBody(w, r, &body, backupMaxBody) {
		return
	}
	b, ok := a.on(w, r)
	if !ok {
		return
	}
	if _, ok := a.grant(w, r, s); !ok {
		return
	}
	data, err := os.ReadFile(b.path(backupCopyFile))
	if err != nil {
		writeError(w, r, http.StatusNotFound, errNoSuchBackup)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="before-restore.oarfish-backup"`)
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
