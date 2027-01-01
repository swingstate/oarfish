package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/files"
	"github.com/swingstate/oarfish/backend/internal/lanset"
)

type restoreShares struct {
	added []brokerclient.ShareRequest
	codes []brokerclient.Code
}

func (f *restoreShares) Shares(_ context.Context, plugin, _ string) ([]brokerclient.Share, brokerclient.Code) {
	if plugin != "backup" {
		return nil, brokerclient.CodePluginInactive // Files is off
	}
	return []brokerclient.Share{{Name: "da"}}, brokerclient.CodeSuccess
}

func (f *restoreShares) ShareChange(_ context.Context, q brokerclient.ShareRequest, _, _ string) (brokerclient.Code, int) {
	if q.Plugin != "backup" {
		return brokerclient.CodePluginInactive, 0
	}
	f.added = append(f.added, q)
	if len(f.codes) > 0 {
		c := f.codes[0]
		f.codes = f.codes[1:]
		return c, 7
	}
	return brokerclient.CodeSuccess, 0
}

type restoreSettingsControl struct {
	SettingsControl
	notice []bool
}

func (c *restoreSettingsControl) State() lanset.State { return lanset.State{UpdateNotice: true} }
func (c *restoreSettingsControl) SetUpdateNotice(_ lanset.Who, on bool) error {
	c.notice = append(c.notice, on)
	return nil
}

const (
	backupPassword = "korrekt-pferd-batterie"
	oldPassword    = "Sentinel-Old-Pw-55aa01"
)

// backupFile is a backup of another installation: its account has the name
// "other" and the password oldPassword.
func backupFile(t *testing.T) []byte {
	t.Helper()
	other := newTestAuth(t, clock.System())
	if _, _, err := other.m.Setup(context.Background(), auth.Attempt{}, other.setupToken(t), "other", oldPassword); err != nil {
		t.Fatal(err)
	}
	account, err := os.ReadFile(auth.AccountPath(other.stateDir))
	if err != nil {
		t.Fatal(err)
	}
	section := func(v any) backup.Section {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return backup.Section{Schema: 1, Data: data}
	}
	file, err := backup.Seal(backup.Document{Created: time.Unix(1700000000, 0).UTC(), Hardware: "old", Release: "v0",
		Sections: map[string]backup.Section{
			backup.SectionAccount: section(backup.Account{Account: account, Profile: backup.Profile{DisplayName: "Old Name"}}),
			backup.SectionSettings: section(backup.Settings{Settings: []byte(`{"schema_version":3,"lan":"on","update_notice":"off"}`),
				TrashPercent: 10, AppLogMB: defaultLogMB, AppMinFreeGB: defaultMinFreeGB}),
			backup.SectionShares: section([]backup.Share{
				{Name: "da", Kind: "smb", Host: "nas", Share: "a"},
				{Name: "new", Kind: "smb", Host: "nas", Share: "b", User: "u", Password: "Sentinel-Share-Pw"},
			}),
		}}, backupPassword, backup.Params{MemoryKiB: 8 * 1024, Time: 1, Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	return file
}

type restoreFixture struct {
	*accessFixture
	s      session
	shares *restoreShares
	ctl    *restoreSettingsControl
	trash  *files.TrashSetting
	waits  []time.Duration
	maker  *fakeMaker
	backup *Backup
	dir    string
}

// fakeMaker stands in for the worker that makes the file.
type fakeMaker struct {
	code  brokerclient.Code
	calls [][]string
}

func (m *fakeMaker) Create(_ context.Context, _ string, sections []string, _, _ string) ([]byte, brokerclient.Code) {
	m.calls = append(m.calls, sections)
	if m.code != "" {
		return nil, m.code
	}
	return []byte("sealed"), brokerclient.CodeSuccess
}

func newRestoreFixture(t *testing.T, more ...Option) *restoreFixture {
	t.Helper()
	f := &restoreFixture{accessFixture: newAccessFixture(t, clock.System()), shares: &restoreShares{}, ctl: &restoreSettingsControl{}}
	f.admin = &fakeAdmin{}
	f.maker = &fakeMaker{}
	dir := t.TempDir()
	f.dir = dir
	f.trash = files.NewTrashSetting(filepath.Join(dir, "files.json"))
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	f.backup = &Backup{Maker: f.maker, StateDir: f.auth.stateDir, Active: func(context.Context) bool { return true }, Wait: func(d time.Duration) { f.waits = append(f.waits, d) }}
	f.handler = NewHandler(assets, append([]Option{WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin), WithSettings(f.ctl),
		WithAppPlace(NewAppPlace(dir)), WithFilesTrash(f.trash.Percent), WithFilesTrashSet(f.trash.Set),
		WithShares(&Shares{Broker: f.shares, NewID: func() string { return "0123456789abcdef" }}),
		WithBackup(f.backup)}, more...)...)
	f.s = f.setupViaAPI()
	return f
}

func restoreBody(t *testing.T, file []byte, extra map[string]any) string {
	t.Helper()
	m := map[string]any{"password": backupPassword, "file": file}
	for k, v := range extra {
		m[k] = v
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBackupInspect(t *testing.T) {
	f := newRestoreFixture(t)
	file := backupFile(t)
	const path = "/api/v1/backup/inspect"
	rec := f.do(req{method: http.MethodPost, path: path, session: &f.s, body: restoreBody(t, file, nil)})
	expect(t, rec, http.StatusOK, "")
	var out previewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Account.Username != "other" || !out.Settings.LAN || out.Settings.UpdateNotice || len(out.Shares) != 2 || !out.Shares[0].Exists || out.Shares[1].Exists {
		t.Errorf("%s", rec.Body)
	}
	for _, secret := range []string{"Sentinel-Share-Pw", "argon2id"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("the preview holds %s", secret)
		}
	}
	expect(t, f.do(req{method: http.MethodPost, path: path, session: &f.s, body: restoreBody(t, file, map[string]any{"password": "wrong-password-123"})}), http.StatusUnprocessableEntity, "wrong_backup_password")
	expect(t, f.do(req{method: http.MethodPost, path: path, session: &f.s, body: restoreBody(t, []byte("hello"), nil)}), http.StatusUnprocessableEntity, "not_a_backup")
}

func TestBackupRestore(t *testing.T) {
	f := newRestoreFixture(t)
	file := backupFile(t)
	const path = "/api/v1/backup/restore"
	all := map[string]any{"account": true, "settings": true, "shares": true, "login_password": oldPassword, "current_password": testPassword}

	// A wrong password for the account changes nothing.
	wrong := map[string]any{"account": true, "settings": true, "shares": true, "login_password": "not-the-old-password", "current_password": testPassword}
	expect(t, f.do(req{method: http.MethodPost, path: path, session: &f.s, body: restoreBody(t, file, wrong)}), http.StatusUnprocessableEntity, "wrong_login_password")
	if len(f.shares.added) != 0 || len(f.ctl.notice) != 0 || f.trash.Percent() != files.DefaultTrashPercent {
		t.Fatal("changed despite the refusal")
	}

	f.shares.codes = []brokerclient.Code{brokerclient.CodeRateLimited}
	rec := f.do(req{method: http.MethodPost, path: path, session: &f.s, body: restoreBody(t, file, all)})
	expect(t, rec, http.StatusOK, "")
	var out restoreResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Settings != restoreDone || out.Account != restoreDone || !out.SignInAgain ||
		len(out.Shares) != 2 || out.Shares[0].Result != restoreExists || out.Shares[1].Result != restoreDone {
		t.Fatalf("%s", rec.Body)
	}
	if f.trash.Percent() != 10 || len(f.ctl.notice) != 1 || f.ctl.notice[0] {
		t.Errorf("settings: %d %v", f.trash.Percent(), f.ctl.notice)
	}
	if len(f.shares.added) != 2 || f.shares.added[1].Password != "Sentinel-Share-Pw" || len(f.waits) != 1 || f.waits[0] != 7*time.Second {
		t.Errorf("shares %d, waits %v", len(f.shares.added), f.waits)
	}
	if len(f.admin.changes) != 1 {
		t.Errorf("the root side was not told")
	}
	// The old sign-in is over; the account of the backup signs in.
	expect(t, f.do(req{method: http.MethodPost, path: path, session: &f.s, body: restoreBody(t, file, all)}), http.StatusUnauthorized, "unauthenticated")
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/session", body: loginBody("other", oldPassword)}), http.StatusOK, "")
	if p := f.auth.m.Profile(); p.DisplayName != "Old Name" {
		t.Errorf("profile %+v", p)
	}
}

func TestBackupCreateRefusesAnUnknownChoice(t *testing.T) {
	f := newRestoreFixture(t)
	for _, sections := range []string{`[]`, `["nope"]`, `["account","account"]`} {
		body := `{"password":"` + backupPassword + `","sections":` + sections + `}`
		expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/backup", session: &f.s, body: body}), http.StatusBadRequest, "invalid_request")
	}
}

func (f *restoreFixture) backupState(t *testing.T) backupStateResponse {
	t.Helper()
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/backup/state", session: &f.s})
	expect(t, rec, http.StatusOK, "")
	var out backupStateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (f *restoreFixture) post(path, body string) *httptest.ResponseRecorder {
	return f.do(req{method: http.MethodPost, path: path, session: &f.s, body: body})
}

// ORB-BAK-007: pending until a backup of every part has reached its target,
// pending again after a change, and switched off for good when asked.
func TestBackupNotice(t *testing.T) {
	f := newRestoreFixture(t)
	save := func(body string) {
		t.Helper()
		rec := f.post("/api/v1/backup", body)
		expect(t, rec, http.StatusOK, "")
		id := rec.Header().Get(backupIDHeader)
		if !f.backupState(t).Pending {
			t.Fatal("a file that did not arrive counts as saved")
		}
		expect(t, f.post("/api/v1/backup/saved", `{"id":"`+id+`"}`), http.StatusNoContent, "")
	}
	if st := f.backupState(t); !st.Notice || !st.Pending || st.Previous != nil {
		t.Fatalf("%+v", st)
	}
	save(`{"password":"` + backupPassword + `","sections":["settings"]}`)
	if !f.backupState(t).Pending {
		t.Fatal("the account and the shares were not saved")
	}
	save(`{"password":"` + backupPassword + `","sections":["account","shares"]}`)
	if f.backupState(t).Pending {
		t.Fatal("still pending after every part was saved")
	}
	if err := f.trash.Set(f.trash.Percent() + 1); err != nil {
		t.Fatal(err)
	}
	if !f.backupState(t).Pending {
		t.Fatal("a changed setting is not noticed")
	}
	expect(t, f.post("/api/v1/backup/notice", `{"on":false}`), http.StatusNoContent, "")
	if st := f.backupState(t); st.Notice || st.Pending {
		t.Fatalf("%+v", st)
	}
	expect(t, f.post("/api/v1/backup/saved", `{"id":"0000"}`), http.StatusNotFound, "no_such_backup")
}

// ORB-BAK-006: the state as it was is kept before a restore; without that copy
// nothing changes.
func TestBackupCopyBeforeRestore(t *testing.T) {
	f := newRestoreFixture(t)
	file := backupFile(t)
	body := restoreBody(t, file, map[string]any{"settings": true, "shares": true})
	expect(t, f.post("/api/v1/backup/previous", `{}`), http.StatusNotFound, "no_such_backup")

	before := f.trash.Percent()
	f.maker.code = "backup_failed"
	expect(t, f.post("/api/v1/backup/restore", body), http.StatusConflict, "no_safety_copy")
	if f.trash.Percent() != before || len(f.shares.added) != 0 || len(f.ctl.notice) != 0 {
		t.Fatal("changed without a copy")
	}

	f.maker.code = ""
	expect(t, f.post("/api/v1/backup/restore", body), http.StatusOK, "")
	if last := f.maker.calls[len(f.maker.calls)-1]; last != nil {
		t.Errorf("the copy holds only %v", last)
	}
	if f.backupState(t).Previous == nil {
		t.Fatal("no copy is shown")
	}
	rec := f.post("/api/v1/backup/previous", `{}`)
	expect(t, rec, http.StatusOK, "")
	if rec.Body.String() != "sealed" {
		t.Errorf("%q", rec.Body)
	}
	info, err := os.Stat(filepath.Join(f.auth.stateDir, backupDir, backupCopyFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the copy: %v %v", info, err)
	}
}

// A failed backup names its reason in the answer and in the log, never the
// password.
func TestBackupFailureSaysWhy(t *testing.T) {
	f := newRestoreFixture(t)
	var out bytes.Buffer
	f.backup.Log = slog.New(slog.NewTextHandler(&out, nil))
	for code, want := range map[brokerclient.Code]string{brokerclient.CodeUnavailable: "backup_no_broker", brokerclient.CodeInternal: "backup_no_worker", "backup_failed": "backup_failed"} {
		f.maker.code = code
		out.Reset()
		expect(t, f.post("/api/v1/backup", `{"password":"`+backupPassword+`"}`), http.StatusConflict, want)
		if !strings.Contains(out.String(), "reason="+string(code)) || strings.Contains(out.String(), backupPassword) {
			t.Errorf("%s: %q", code, out.String())
		}
	}
}
