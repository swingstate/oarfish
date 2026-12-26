package server

import (
	"context"
	"encoding/json"
	"net/http"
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
}

func newRestoreFixture(t *testing.T) *restoreFixture {
	t.Helper()
	f := &restoreFixture{accessFixture: newAccessFixture(t, clock.System()), shares: &restoreShares{}, ctl: &restoreSettingsControl{}}
	f.admin = &fakeAdmin{}
	dir := t.TempDir()
	f.trash = files.NewTrashSetting(filepath.Join(dir, "files.json"))
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	f.handler = NewHandler(assets, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin), WithSettings(f.ctl),
		WithAppPlace(NewAppPlace(dir)), WithFilesTrash(f.trash.Percent), WithFilesTrashSet(f.trash.Set),
		WithShares(&Shares{Broker: f.shares, NewID: func() string { return "0123456789abcdef" }}),
		WithBackup(&Backup{Active: func(context.Context) bool { return true }, Wait: func(d time.Duration) { f.waits = append(f.waits, d) }}))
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
	for _, sections := range []string{`[]`, `["apps"]`, `["account","account"]`} {
		body := `{"password":"` + backupPassword + `","sections":` + sections + `}`
		expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/backup", session: &f.s, body: body}), http.StatusBadRequest, "invalid_request")
	}
}
