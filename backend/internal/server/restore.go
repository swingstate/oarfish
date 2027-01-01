package server

// The restore of a backup by upload (ADR 0022 A2). The service gets the file
// and its password from the browser, so it opens the file itself; it applies
// each part through the same code as the pages do, and adds a share with the
// broker's shares.add, as if a person typed it. No part of the root side is
// written from the file.
//
// What was set per app and for Monitoring is in restore_apps.go.
//
// The order is settings, shares, apps, account: taking over the account ends the
// administration mode and the sign-in, so it comes last. What can be refused
// is checked before the first change.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/settings"
)

// restoreMaxBody holds the largest file this release writes, as base64.
const restoreMaxBody = 512 << 10

// The results of a part.
const (
	restoreDone    = "done"
	restoreFailed  = "failed"
	restoreSkipped = "skipped"
	restoreExists  = "exists"
)

var (
	errNotBackup      = apiError{Code: "not_a_backup", Message: "This is not a backup of Oarfish.", Recovery: "Choose the file that Oarfish made."}
	errBackupPassword = apiError{Code: "wrong_backup_password", Message: "The password is wrong, or the file is damaged.", Recovery: "Enter the password of this backup."}
	errBackupNewer    = apiError{Code: "backup_newer", Message: "The backup is from a newer release.", Recovery: "Update Oarfish first."}
	errBackupContent  = apiError{Code: "backup_invalid", Message: "The content of the backup is not valid.", Recovery: "Make a new backup."}
	errLoginPassword  = apiError{Code: "wrong_login_password", Message: "This is not the sign-in password of the backup.", Recovery: "Enter it, or leave the account out."}
)

var errNoCopy = apiError{Code: "no_safety_copy", Message: "The current state could not be saved first. Nothing was changed.", Recovery: "Try again."}

// copyBefore makes a backup of everything as it is and keeps it in the place of
// the one before.
func (a *backupAPI) copyBefore(ctx context.Context, r *http.Request, password, grant string) bool {
	b := a.cfg.backup
	if b.Maker == nil {
		return false
	}
	file, code := b.Maker.Create(ctx, password, nil, grant, correlationID(r))
	if code != brokerclient.CodeSuccess {
		b.failed("copy before restore", string(code))
		return false
	}
	if err := b.keep(backupCopyFile, file); err != nil {
		b.failed("copy before restore", "not_stored")
		return false
	}
	return true
}

type backupContent struct {
	doc      backup.Document
	account  *auth.Account
	profile  backup.Profile
	settings backup.Settings
	decoded  settings.Settings
	shares   []backup.Share
	apps     backup.Apps
	has      map[string]bool
}

// openBackup decrypts the file and reads every section it has, so that a part
// that does not read stops the restore before the first change.
func openBackup(file []byte, password string) (c backupContent, err error) {
	// The key derivation takes 64 MiB; give them back to the system.
	defer debug.FreeOSMemory()
	c.doc, err = backup.Open(file, password)
	if err != nil {
		return c, err
	}
	c.has = map[string]bool{}
	read := func(name string, into any) bool {
		s, ok := c.doc.Sections[name]
		if !ok {
			return true
		}
		c.has[name] = true
		return json.Unmarshal(s.Data, into) == nil
	}
	var acc backup.Account
	if !read(backup.SectionAccount, &acc) || !read(backup.SectionSettings, &c.settings) || !read(backup.SectionShares, &c.shares) || !read(backup.SectionApps, &c.apps) || !validApps(c.apps) {
		return c, backup.ErrDocument
	}
	if c.has[backup.SectionAccount] {
		if c.account, err = auth.DecodeAccount(acc.Account); err != nil {
			return c, backup.ErrDocument
		}
		c.profile = acc.Profile
	}
	if c.has[backup.SectionSettings] {
		if c.decoded, err = settings.Decode(c.settings.Settings); err != nil {
			return c, backup.ErrDocument
		}
	}
	return c, nil
}

func (a *backupAPI) writeOpenError(w http.ResponseWriter, r *http.Request, err error) {
	e := errBackupContent
	switch {
	case errors.Is(err, backup.ErrNotBackup), errors.Is(err, backup.ErrTooLarge):
		e = errNotBackup
	case errors.Is(err, backup.ErrPassword):
		e = errBackupPassword
	case errors.Is(err, backup.ErrNewer):
		e = errBackupNewer
	}
	a.cfg.backup.failed("open", e.Code)
	writeError(w, r, http.StatusUnprocessableEntity, e)
}

// ready checks the plugin and the administration mode and takes the turn: one
// backup file is opened at a time, each costs a key derivation.
func (a *backupAPI) ready(w http.ResponseWriter, r *http.Request, s *auth.Session) (grant string, done func(), ok bool) {
	b := a.cfg.backup
	if b == nil || !b.Active(r.Context()) {
		writeError(w, r, http.StatusServiceUnavailable, errBackupUnavailable)
		return "", nil, false
	}
	if grant, ok = a.grant(w, r, s); !ok {
		return "", nil, false
	}
	if !b.turn.TryLock() {
		writeError(w, r, http.StatusConflict, apiError{Code: "busy", Message: "A backup is being read.", Recovery: "Wait a moment and try again."})
		return "", nil, false
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	return grant, b.turn.Unlock, true
}

type previewShare struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Host   string `json:"host"`
	Share  string `json:"share"`
	Exists bool   `json:"exists"`
}

type previewSettings struct {
	UpdateNotice bool `json:"update_notice"`
	TrashPercent int  `json:"trash_percent"`
	AppLogMB     int  `json:"app_log_mb"`
	AppMinFreeGB int  `json:"app_min_free_gb"`
	// LAN and Tailnet are shown and left to the person (ADR 0022, B-6 item 6).
	LAN     bool `json:"lan"`
	Tailnet bool `json:"tailnet"`
	// Monitoring: the file holds the settings of the plugin.
	Monitoring bool `json:"monitoring"`
}

type previewResponse struct {
	SchemaVersion int       `json:"schema_version"`
	Created       time.Time `json:"created"`
	Hardware      string    `json:"hardware"`
	Release       string    `json:"release"`
	Account       *struct {
		Username string `json:"username"`
	} `json:"account,omitempty"`
	Settings *previewSettings `json:"settings,omitempty"`
	Shares   []previewShare   `json:"shares"`
	Apps     []previewApp     `json:"apps"`
}

// inspect answers POST /api/v1/backup/inspect: what the file holds, without a
// secret.
func (a *backupAPI) inspect(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Password string `json:"password"`
		File     []byte `json:"file"`
	}
	if !decodePluginBody(w, r, &body, restoreMaxBody) {
		return
	}
	_, done, ok := a.ready(w, r, s)
	if !ok {
		return
	}
	defer done()
	c, err := openBackup(body.File, body.Password)
	if err != nil {
		a.writeOpenError(w, r, err)
		return
	}
	out := previewResponse{SchemaVersion: 1, Created: c.doc.Created, Hardware: c.doc.Hardware, Release: c.doc.Release, Shares: []previewShare{}}
	if c.account != nil {
		out.Account = &struct {
			Username string `json:"username"`
		}{c.account.Username}
	}
	if c.has[backup.SectionSettings] {
		out.Settings = &previewSettings{UpdateNotice: !c.decoded.UpdateNoticeOff, TrashPercent: c.settings.TrashPercent,
			AppLogMB: c.settings.AppLogMB, AppMinFreeGB: c.settings.AppMinFreeGB, LAN: c.decoded.LAN, Tailnet: c.decoded.Tailnet,
			Monitoring: c.settings.Monitor != nil}
	}
	here := a.sharesHere(r.Context())
	for _, q := range c.shares {
		out.Shares = append(out.Shares, previewShare{q.Name, q.Kind, q.Host, q.Share, slices.Contains(here, q.Name)})
	}
	out.Apps = a.previewApps(r.Context(), r, c.apps)
	writeJSON(w, http.StatusOK, out)
}

func (a *backupAPI) sharesHere(ctx context.Context) []string {
	if a.cfg.shares == nil {
		return nil
	}
	list, code := a.cfg.shares.Broker.Shares(ctx, pluginBackup, a.cfg.shares.NewID())
	if code != brokerclient.CodeSuccess {
		return nil
	}
	var names []string
	for _, q := range list {
		names = append(names, q.Name)
	}
	return names
}

type restoredShare struct {
	Name   string `json:"name"`
	Result string `json:"result"`
}

type restoreResponse struct {
	SchemaVersion int             `json:"schema_version"`
	Settings      string          `json:"settings"`
	Account       string          `json:"account"`
	Shares        []restoredShare `json:"shares"`
	Monitoring    string          `json:"monitoring"`
	Apps          []restoredApp   `json:"apps"`
	// SignInAgain says that the session has ended with the account.
	SignInAgain bool `json:"sign_in_again"`
}

// restore answers POST /api/v1/backup/restore with the report.
func (a *backupAPI) restore(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Password string `json:"password"`
		File     []byte `json:"file"`
		Account  bool   `json:"account"`
		Settings bool   `json:"settings"`
		Shares   bool   `json:"shares"`
		Apps     bool   `json:"apps"`
		// LoginPassword is the sign-in password of the backup,
		// CurrentPassword the one of this sign-in.
		LoginPassword   string `json:"login_password"`
		CurrentPassword string `json:"current_password"`
	}
	if !decodePluginBody(w, r, &body, restoreMaxBody) {
		return
	}
	grant, done, ok := a.ready(w, r, s)
	if !ok {
		return
	}
	defer done()
	c, err := openBackup(body.File, body.Password)
	if err != nil {
		a.writeOpenError(w, r, err)
		return
	}
	// A restore that has started is finished: a client that leaves does not
	// leave half of it.
	ctx := context.WithoutCancel(r.Context())
	account := body.Account && c.account != nil
	if account {
		// Both passwords are checked before anything is changed.
		if err := a.cfg.auth.ConfirmPassword(ctx, s, body.CurrentPassword); err != nil {
			a.changeError(w, r, s, err)
			return
		}
		match, err := a.cfg.auth.VerifyBackupPassword(ctx, c.account, body.LoginPassword)
		if err != nil {
			a.changeError(w, r, s, err)
			return
		}
		if !match {
			writeError(w, r, http.StatusUnprocessableEntity, errLoginPassword)
			return
		}
		if err := auth.ValidatePassword(body.LoginPassword); err != nil {
			a.changeError(w, r, s, err)
			return
		}
	}
	// The state as it is now is saved first, with the password of this backup
	// (ORB-BAK-006). Without that copy nothing is changed.
	if !a.copyBefore(ctx, r, body.Password, grant) {
		writeError(w, r, http.StatusConflict, errNoCopy)
		return
	}
	out := restoreResponse{SchemaVersion: 1, Settings: restoreSkipped, Account: restoreSkipped, Shares: []restoredShare{},
		Monitoring: restoreSkipped, Apps: []restoredApp{}}
	if body.Settings && c.has[backup.SectionSettings] {
		out.Settings = a.restoreSettings(r, s, c)
		if c.settings.Monitor != nil {
			out.Monitoring = a.restoreMonitor(ctx, r, s, grant, c.settings.Monitor)
		}
	}
	if body.Shares {
		out.Shares = a.restoreShares(ctx, r, s, grant, c.shares)
	}
	if body.Apps {
		out.Apps = a.restoreApps(ctx, w, r, s, grant, c.apps)
	}
	if account {
		out.Account = a.restoreAccount(ctx, r, s, c, body.CurrentPassword, body.LoginPassword)
		if out.Account == restoreDone {
			a.cfg.auth.Logout(sessionToken(r))
			clearSessionCookie(w, r)
			out.SignInAgain = true
		}
	}
	result, action := audit.Success, audit.BackupRestored
	if out.Settings == restoreFailed || out.Account == restoreFailed || out.Monitoring == restoreFailed ||
		// An app that is not here or cannot be changed here is not a failure.
		slices.ContainsFunc(out.Apps, func(q restoredApp) bool {
			return !slices.Contains([]string{restoreDone, restoreExists, restoreNotAdded, restoreAppsOff, restoreOtherImage, restoreMonitorOff}, q.Result)
		}) ||
		slices.ContainsFunc(out.Shares, func(q restoredShare) bool { return q.Result != restoreDone && q.Result != restoreExists }) {
		result, action = audit.Failed, audit.BackupRestoreFailed
		a.cfg.backup.failed("restore", "settings="+out.Settings+" account="+out.Account)
	}
	a.record(r, s.Username, action, audit.TargetPlugins, result)
	writeJSON(w, http.StatusOK, out)
}

// restoreSettings writes the settings of the service. A part that fails takes
// the others back. The reachability is not touched.
func (a *backupAPI) restoreSettings(r *http.Request, s *auth.Session, c backupContent) string {
	if a.cfg.settings == nil || a.cfg.filesTrash == nil || a.cfg.filesTrashSet == nil || a.cfg.appPlace == nil {
		return restoreFailed
	}
	who := (&settingsAPI{authAPI: a.authAPI}).who(r, s)
	trash := a.cfg.filesTrash()
	logMB, free := a.cfg.appPlace.AppLimits()
	notice := a.cfg.settings.State().UpdateNotice
	err := a.cfg.filesTrashSet(c.settings.TrashPercent)
	if err == nil {
		err = a.cfg.appPlace.SetAppLimits(c.settings.AppLogMB, c.settings.AppMinFreeGB)
	}
	if want := !c.decoded.UpdateNoticeOff; err == nil && want != notice {
		err = a.cfg.settings.SetUpdateNotice(who, want)
	}
	if err != nil {
		_ = a.cfg.filesTrashSet(trash)
		_ = a.cfg.appPlace.SetAppLimits(logMB, free)
		return restoreFailed
	}
	return restoreDone
}

// restoreShares adds the shares that are not there. One that cannot be added,
// for instance because its server is off, does not stop the others.
func (a *backupAPI) restoreShares(ctx context.Context, r *http.Request, s *auth.Session, grant string, shares []backup.Share) []restoredShare {
	out := []restoredShare{}
	here := a.sharesHere(ctx)
	for _, q := range shares {
		name := strings.ToValidUTF8(q.Name, "")
		switch {
		case a.cfg.shares == nil:
			out = append(out, restoredShare{name, restoreFailed})
			continue
		case slices.Contains(here, q.Name):
			out = append(out, restoredShare{name, restoreExists})
			continue
		}
		add := func() (brokerclient.Code, int) {
			ctx, cancel := context.WithTimeout(ctx, brokerclient.StorageDeadline)
			defer cancel()
			return a.cfg.shares.Broker.ShareChange(ctx, brokerclient.ShareRequest{Plugin: pluginBackup, Action: brokerclient.ShareAdd, Name: q.Name,
				Kind: q.Kind, Host: q.Host, Share: q.Share, User: q.User, Password: q.Password}, grant, a.cfg.shares.NewID())
		}
		code, retry := add()
		// The broker takes a few additions a minute: wait once.
		if code == brokerclient.CodeRateLimited {
			a.cfg.backup.wait(time.Duration(min(max(retry, 1), 60)) * time.Second)
			code, _ = add()
		}
		e := audit.Event{User: s.Username, Action: audit.ShareAdded, Target: audit.TargetFiles, Result: audit.ShareResult(string(code)), CorrelationID: correlationID(r)}
		result := restoreDone
		if code != brokerclient.CodeSuccess {
			e.Action, result = audit.ShareFailed, string(code)
		}
		if a.cfg.audit != nil {
			a.cfg.audit.Record(e)
		}
		out = append(out, restoredShare{name, result})
	}
	if a.cfg.shares != nil {
		a.cfg.shares.forget()
	}
	return out
}

// restoreAccount takes over name, password and profile.
func (a *backupAPI) restoreAccount(ctx context.Context, r *http.Request, s *auth.Session, c backupContent, current, next string) string {
	err := a.cfg.auth.AdoptAccount(ctx, s, current, next, c.account, a.rootPassword(ctx, r, s, current, next))
	if err != nil {
		a.record(r, s.Username, audit.PasswordChangeFailed, audit.TargetPassword, audit.Failed)
		return restoreFailed
	}
	a.record(r, s.Username, audit.PasswordChanged, audit.TargetPassword, audit.Success)
	// The profile is a convenience; a value this release refuses is left out.
	_ = a.cfg.auth.SetProfile(auth.Profile{DisplayName: c.profile.DisplayName, StartFolder: c.profile.StartFolder})
	return restoreDone
}
