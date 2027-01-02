package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
	"github.com/swingstate/oarfish/backend/internal/ownsvc"
)

// otherContainers stands for the operations a restore does not use.
type otherContainers = Containers

type restoreApps struct {
	otherContainers
	fakeObjects
	set  []appsettings.Settings
	auto []bool
	// refuse answers a change with folders.
	refuse brokerclient.Code
}

func (f *restoreApps) Containers(context.Context, string, string) (brokerclient.ContainerList, brokerclient.Code) {
	return brokerclient.ContainerList{Rows: []brokerclient.Container{{ID: "abc", Template: "vaultwarden", Port: 8080, Settable: true}, {ID: "def", Own: "web"}}}, brokerclient.CodeSuccess
}

func (f *restoreApps) ContainerSettingsSet(_ context.Context, _ string, s appsettings.Settings, _, _ string) brokerclient.Code {
	f.set = append(f.set, s)
	if s.Folders != nil && f.refuse != "" {
		return f.refuse
	}
	return brokerclient.CodeAccepted
}

func (f *restoreApps) ContainerAutoSet(_ context.Context, _ string, on bool, _, _ string) brokerclient.Code {
	f.auto = append(f.auto, on)
	return brokerclient.CodeSuccess
}

// The values of an app that is here go through the operation of the dialog; an
// app that is not here is named and left out; Monitoring gets its settings.
func TestRestoreAppsAndMonitoring(t *testing.T) {
	apps := &restoreApps{}
	apps.operation, apps.operationCode = brokerclient.Operation{Done: true, Result: brokerclient.CodeSuccess}, brokerclient.CodeSuccess
	mon := &fakeMonitor{}
	// An own container of the same name and image is here, with other values.
	cur := owncontainer.Spec{Name: "web", Image: "docker.io/library/nginx:latest", MemoryMB: 128, LogMB: 5, MinFreeGB: 2, Change: true}
	own := &fakeOwn{code: brokerclient.CodeAccepted, answer: ownsvc.Answer{Code: brokerclient.CodeSuccess, Spec: &cur, Plan: &ownsvc.Plan{ID: strings.Repeat("b", 64)}}}
	saved := cur
	saved.Change, saved.MemoryMB, saved.Env = false, 256, []owncontainer.Var{{Name: "P", Value: "sentinel-own-secret"}}
	f := newRestoreFixture(t, WithPlugins(&containersHost{state: "active", granted: []string{"container.read", "container.deploy", "container.create"}}),
		WithOwn(&Own{Asker: own, Broker: own}),
		WithHostObjects(apps), WithMonitor(mon), WithMonitorActive(func(context.Context) bool { return true }),
		func(c *config) { c.operationPoll = time.Millisecond })
	section := func(v any) backup.Section {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return backup.Section{Schema: 1, Data: data}
	}
	env := []appsettings.Var{{Name: "SMTP_PASSWORD", Value: "sentinel-app-secret"}}
	file, err := backup.Seal(backup.Document{Created: time.Unix(1700000000, 0).UTC(), Hardware: "old", Release: "v0",
		Sections: map[string]backup.Section{
			backup.SectionSettings: section(backup.Settings{Settings: []byte(`{"schema_version":3,"lan":"off","update_notice":"on"}`),
				AppLogMB: defaultLogMB, AppMinFreeGB: defaultMinFreeGB,
				Monitor: &backup.Monitor{Jobs: []backup.MonitorJob{{ID: "sensors", On: false, EveryMin: 5}, {ID: "unknown", On: true}}}}),
			backup.SectionApps: section(backup.Apps{Apps: []backup.App{
				{Template: "vaultwarden", Port: 8090, Memory: 2, LogMB: 10, Env: env, Auto: true},
				{Template: "jellyfin", Port: 8081, Memory: 1, LogMB: 5},
			}, Own: []owncontainer.Spec{saved}}),
		}}, backupPassword, backup.Params{MemoryKiB: 8 * 1024, Time: 1, Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	rec := f.post("/api/v1/backup/inspect", restoreBody(t, file, nil))
	expect(t, rec, http.StatusOK, "")
	if got := rec.Body.String(); !strings.Contains(got, `{"name":"vaultwarden","here":true},{"name":"jellyfin","here":false},{"name":"web","own":true,"here":true}`) || strings.Contains(got, "sentinel") {
		t.Fatalf("preview: %s", got)
	}
	rec = f.post("/api/v1/backup/restore", restoreBody(t, file, map[string]any{"settings": true, "apps": true}))
	expect(t, rec, http.StatusOK, "")
	got := rec.Body.String()
	if !strings.Contains(got, `"monitoring":"done"`) || !strings.Contains(got, `{"name":"vaultwarden","result":"done"}`) ||
		!strings.Contains(got, `{"name":"jellyfin","result":"not_added"}`) || strings.Contains(got, "sentinel") {
		t.Fatalf("report: %s", got)
	}
	if len(apps.set) != 1 || apps.set[0].Port != 8090 || apps.set[0].Memory != 2 || apps.set[0].Env[0] != env[0] ||
		len(apps.auto) != 1 || !apps.auto[0] || len(mon.settings) != 1 {
		t.Fatalf("applied: %+v %v %+v", apps.set, apps.auto, mon.settings)
	}
	if !strings.Contains(got, `{"name":"web","result":"done"}`) || len(own.created) != 1 ||
		!strings.Contains(own.asked[len(own.asked)-1], `"memory_mb":256`) || !strings.Contains(own.asked[len(own.asked)-1], "sentinel-own-secret") {
		t.Fatalf("own: %s %v", got, own.asked)
	}
}

// The folders of an app come back with its values. Where they cannot be used
// here, the values still come and the report says so.
func TestRestoreAppFolders(t *testing.T) {
	folders := []owncontainer.Folder{{Inside: "/media", Drive: "daten", Path: "Filme"}}
	x := backup.App{Template: "vaultwarden", Port: 8090, Memory: 2, LogMB: 10, Folders: folders}
	for name, c := range map[string]struct {
		refuse brokerclient.Code
		own    bool
		want   string
		sets   int
	}{
		"here":        {"", true, restoreDone, 1},
		"no drive":    {brokerclient.CodeFolderMissing, true, restoreNoFolders, 2},
		"no right":    {"", false, restoreNoFolders, 1},
		"other fault": {brokerclient.CodeHostPortInUse, true, string(brokerclient.CodeHostPortInUse), 1},
	} {
		apps := &restoreApps{refuse: c.refuse}
		apps.operation, apps.operationCode = brokerclient.Operation{Done: true, Result: brokerclient.CodeSuccess}, brokerclient.CodeSuccess
		rows, _ := apps.Containers(context.Background(), "", "")
		a := &backupAPI{cfg: config{objects: apps, operationPoll: time.Millisecond}}
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		got := a.restoreApp(context.Background(), r, &auth.Session{}, "", &appsHere{src: apps, rows: rows.Rows, own: c.own}, x, true)
		if got != c.want || len(apps.set) != c.sets {
			t.Errorf("%s: %q %+v", name, got, apps.set)
			continue
		}
		if first := apps.set[0].Folders; c.own != (first != nil) || apps.set[c.sets-1].Memory != 2 {
			t.Errorf("%s: %+v", name, apps.set)
		}
	}
}
