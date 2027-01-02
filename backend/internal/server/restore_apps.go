package server

// The restore of what a person set per app and for the plugin Monitoring (ADR
// 0022 A6). Nothing here is a new way into the system: each value goes through
// the operation the page of its owner uses, with the checks of that operation.
// No app is added and no data is touched; an app that is not here is named and
// left out.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/metrics"
	"github.com/swingstate/oarfish/backend/internal/monitor"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// The further results of an app and of Monitoring.
const (
	restoreNotAdded   = "not_added"
	restoreAppsOff    = "apps_off"
	restoreOtherImage = "other_image"
	restoreMonitorOff = "monitor_off"
	// The app has its values, but not its folders of the person.
	restoreNoFolders = "no_folders"
)

// newOperationID names one operation of a restore: a request makes several,
// and each is followed by its own id.
func newOperationID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// appsHere is what a restore needs of the page Apps: the apps that are there
// and the rights of the plugin that looks after them.
type appsHere struct {
	src  Containers
	rows []brokerclient.Container
	// own says that own containers may be changed too.
	own bool
}

// find answers the row of an app of the list or of an own container.
func (h *appsHere) find(template, own string) (brokerclient.Container, bool) {
	i := slices.IndexFunc(h.rows, func(r brokerclient.Container) bool {
		if own != "" {
			return r.Own == own
		}
		return r.Own == "" && r.Template == template
	})
	if i < 0 {
		return brokerclient.Container{}, false
	}
	return h.rows[i], true
}

// appsHere answers nil while apps cannot be changed: the plugin is off, it may
// not set up apps, or the list does not read.
func (a *backupAPI) appsHere(ctx context.Context, r *http.Request) *appsHere {
	if a.cfg.plugins == nil {
		return nil
	}
	p, found := a.cfg.plugins.Plugin(ownPluginID)
	src, has := a.cfg.objects.(Containers)
	if !found || !has || p.State != pluginhost.StateActive && p.State != pluginhost.StateNeedsApproval ||
		!slices.Contains(p.Granted, "container.deploy") {
		return nil
	}
	list, code := src.Containers(ctx, host.RefPodman, correlationID(r))
	if code != brokerclient.CodeSuccess {
		return nil
	}
	return &appsHere{src: src, rows: list.Rows, own: slices.Contains(p.Granted, "container.create")}
}

type previewApp struct {
	Name string `json:"name"`
	// Own: a container of the person, not an app of the list.
	Own  bool `json:"own,omitempty"`
	Here bool `json:"here"`
}

func (a *backupAPI) previewApps(ctx context.Context, r *http.Request, apps backup.Apps) []previewApp {
	out := []previewApp{}
	here := a.appsHere(ctx, r)
	for _, x := range apps.Apps {
		p := previewApp{Name: x.Template}
		if here != nil {
			_, p.Here = here.find(x.Template, "")
		}
		out = append(out, p)
	}
	for _, x := range apps.Own {
		p := previewApp{Name: x.Name, Own: true}
		if here != nil {
			_, p.Here = here.find("", x.Name)
		}
		out = append(out, p)
	}
	return out
}

// validApps bounds what a file may name, with the checks of the operations.
func validApps(apps backup.Apps) bool {
	const most = 128
	if len(apps.Apps) > most || len(apps.Own) > most {
		return false
	}
	return !slices.ContainsFunc(apps.Apps, func(x backup.App) bool {
		return x.Template == "" || len(x.Template) > 32 || x.Memory != 0 && !(appsettings.Settings{
			Port: max(x.Port, appsettings.FirstPort), Memory: x.Memory, LogMB: x.LogMB, Env: x.Env}).Valid() || !appsettings.ValidFolders(x.Folders)
	}) && !slices.ContainsFunc(apps.Own, func(x owncontainer.Spec) bool { return !x.ValidStored() })
}

// longer gives the answer of a restore the time that one more app takes.
func longer(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(operationLimit + 5*time.Minute))
}

// waitApp follows an accepted change of an app to its end.
func (a *backupAPI) waitApp(cid string) brokerclient.Code {
	poll := a.cfg.operationPoll
	if poll <= 0 {
		poll = operationPoll
	}
	t := time.NewTicker(poll)
	defer t.Stop()
	end := time.After(operationLimit)
	for {
		select {
		case <-a.cfg.streamsDone:
			return brokerclient.CodeUnavailable
		case <-end:
			return brokerclient.CodeTimeout
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), hostDeadline)
		o, code := a.cfg.objects.Operation(ctx, host.RefPodman, cid, cid)
		cancel()
		switch {
		case code == brokerclient.CodeSuccess && o.Done:
			return o.Result
		case code == brokerclient.CodeSuccess || code == brokerclient.CodeUnavailable:
		default:
			return code
		}
	}
}

func (a *backupAPI) recordApp(r *http.Request, user, cid string, done audit.Action, code brokerclient.Code) {
	if a.cfg.audit == nil {
		return
	}
	e := audit.Event{User: user, Action: audit.ContainerFailed, Target: audit.PluginTarget(ownPluginID), Result: audit.PackageResult(string(code)), CorrelationID: cid}
	if code == brokerclient.CodeSuccess {
		e.Action = done
	}
	a.cfg.audit.Record(e)
}

type restoredApp struct {
	Name   string `json:"name"`
	Result string `json:"result"`
}

func appResult(code brokerclient.Code) string {
	switch code {
	case brokerclient.CodeSuccess:
		return restoreDone
	case brokerclient.CodeAlreadyInState:
		return restoreExists
	}
	return string(code)
}

// restoreApps gives the apps that are here the values of the file.
func (a *backupAPI) restoreApps(ctx context.Context, w http.ResponseWriter, r *http.Request, s *auth.Session, grant string, apps backup.Apps) []restoredApp {
	out := []restoredApp{}
	here := a.appsHere(ctx, r)
	monitorOn := a.cfg.monitorActive != nil && a.cfg.monitorActive(ctx)
	for _, x := range apps.Apps {
		result := restoreAppsOff
		if here != nil {
			longer(w)
			result = a.restoreApp(ctx, r, s, grant, here, x, monitorOn)
		}
		out = append(out, restoredApp{x.Template, result})
	}
	for _, x := range apps.Own {
		result := restoreAppsOff
		if here != nil && here.own && a.cfg.own != nil {
			longer(w)
			result = a.restoreOwn(ctx, r, s, grant, here, x)
		}
		out = append(out, restoredApp{x.Name, result})
	}
	return out
}

// folderCodes say that a folder of the person cannot be used. They come before
// anything of the app is changed.
var folderCodes = []brokerclient.Code{brokerclient.CodeFolderMissing, brokerclient.CodeFolderLocked, "folder_not_readable", "folder_not_writable"}

func (a *backupAPI) restoreApp(ctx context.Context, r *http.Request, s *auth.Session, grant string, here *appsHere, x backup.App, monitorOn bool) string {
	row, ok := here.find(x.Template, "")
	if !ok {
		return restoreNotAdded
	}
	// The consent first: a change of the settings makes the container anew,
	// which gets another id.
	auto, changed := restoreExists, false
	if row.Auto != x.Auto {
		if x.Auto && !monitorOn {
			auto = restoreMonitorOff
		} else {
			cid := newOperationID()
			code := here.src.ContainerAutoSet(ctx, row.ID, x.Auto, grant, cid)
			action := audit.ContainerAutoOff
			if x.Auto {
				action = audit.ContainerAutoOn
			}
			a.recordApp(r, s.Username, cid, action, code)
			auto, changed = appResult(code), code == brokerclient.CodeSuccess
		}
	}
	// Memory 0: only the consent was kept.
	result := restoreExists
	if x.Memory != 0 {
		port := x.Port
		if port == 0 {
			port = row.Port
		}
		want := appsettings.Settings{Port: port, Memory: x.Memory, LogMB: x.LogMB, Env: x.Env}
		if !row.Settable || !want.Valid() {
			return restoreFailed
		}
		if port != row.Port && a.cfg.appFront != nil {
			a.cfg.appFront.Release(port)
		}
		set := func() brokerclient.Code {
			cid := newOperationID()
			code := a.waiting(func() brokerclient.Code { return here.src.ContainerSettingsSet(ctx, row.ID, want, grant, cid) })
			if code == brokerclient.CodeAccepted {
				code = a.waitApp(cid)
			}
			if code != brokerclient.CodeAlreadyInState {
				a.recordApp(r, s.Username, cid, audit.ContainerSettingsChanged, code)
			}
			return code
		}
		// The folders are those of the hardware the file was made on. Where they
		// cannot be used here, the rest is restored and they stay as they are.
		left := false
		if len(x.Folders) > 0 {
			want.Folders = &x.Folders
			if left = !here.own || !want.Valid(); left {
				want.Folders = nil
			}
		}
		code := set()
		if want.Folders != nil && slices.Contains(folderCodes, code) {
			want.Folders, left = nil, true
			code = set()
		}
		result = appResult(code)
		if left && (result == restoreDone || result == restoreExists) {
			return restoreNoFolders
		}
	}
	switch {
	case result != restoreExists && result != restoreDone:
		return result
	case auto != restoreExists && auto != restoreDone:
		return auto
	case changed:
		return restoreDone
	}
	return result
}

// waiting waits once where the broker takes no more for the moment.
func (a *backupAPI) waiting(do func() brokerclient.Code) brokerclient.Code {
	code := do()
	if code == brokerclient.CodeRateLimited {
		a.cfg.backup.wait(time.Minute)
		code = do()
	}
	return code
}

// restoreOwn gives an own container of the same name and image its ports,
// memory, log size, variables and start behaviour. Its folders stay as they
// are here: they point at data of this hardware.
func (a *backupAPI) restoreOwn(ctx context.Context, r *http.Request, s *auth.Session, grant string, here *appsHere, x owncontainer.Spec) string {
	if _, ok := here.find("", x.Name); !ok {
		return restoreNotAdded
	}
	ask := func(op string, body any) (plan string, spec *owncontainer.Spec, code brokerclient.Code) {
		var in bytes.Buffer
		enc := json.NewEncoder(&in)
		enc.SetEscapeHTML(false)
		if enc.Encode(body) != nil {
			return "", nil, brokerclient.CodeInternal
		}
		defer clear(in.Bytes())
		got := a.cfg.own.Asker.Ask(ctx, op, in.Bytes(), grant, newOperationID())
		if got.Plan != nil {
			plan = got.Plan.ID
		}
		return plan, got.Spec, got.Code
	}
	_, cur, code := ask(brokerclient.OwnSettings, map[string]string{"name": x.Name})
	if code != brokerclient.CodeSuccess || cur == nil {
		return appResult(code)
	}
	if cur.Image != x.Image {
		return restoreOtherImage
	}
	// The values of the variables here are not shown, so with variables the
	// container is made anew even where they are the same.
	if len(cur.Env) == 0 && len(x.Env) == 0 && slices.Equal(cur.Ports, x.Ports) &&
		cur.MemoryMB == x.MemoryMB && cur.LogMB == x.LogMB && cur.Boot == x.Boot {
		return restoreExists
	}
	next := *cur
	next.Ports, next.MemoryMB, next.LogMB, next.Boot, next.Env, next.Change = x.Ports, x.MemoryMB, x.LogMB, x.Boot, x.Env, true
	plan, _, code := ask(brokerclient.OwnPlan, next)
	if code != brokerclient.CodeSuccess || plan == "" {
		return appResult(code)
	}
	cid := newOperationID()
	code = a.waiting(func() brokerclient.Code { return a.cfg.own.Broker.OwnCreate(ctx, plan, grant, cid) })
	if code == brokerclient.CodeAccepted {
		code = a.waitApp(cid)
	}
	a.recordApp(r, s.Username, cid, audit.ContainerSettingsChanged, code)
	return appResult(code)
}

// restoreMonitor sets the checks of Monitoring as they were. A history that is
// recorded here is not switched off by a restore: that would delete it.
func (a *backupAPI) restoreMonitor(ctx context.Context, r *http.Request, s *auth.Session, grant string, m *backup.Monitor) string {
	if a.cfg.monitor == nil || a.cfg.monitorActive == nil || !a.cfg.monitorActive(ctx) {
		return restoreMonitorOff
	}
	var jobs []monitor.JobSetting
	for _, j := range m.Jobs {
		// A check this release does not have is left out.
		if slices.Contains(monitor.JobIDs(), monitor.JobID(j.ID)) {
			jobs = append(jobs, monitor.JobSetting{ID: monitor.JobID(j.ID), On: j.On, EveryMin: j.EveryMin})
		}
	}
	err := a.cfg.monitor.SetSettings(ctx, jobs)
	if err == nil && m.Limits != nil {
		err = a.cfg.monitor.SetLimits(ctx, metrics.Thresholds(*m.Limits))
	}
	if err == nil && m.History {
		err = a.cfg.monitor.SetHistory(ctx, true)
	}
	// Last: a drive that is not here does not hold back the rest.
	if err == nil && m.Drive != "" {
		place := monitor.Place{Drive: m.Drive, Folder: m.Folder}
		if !place.Valid() {
			err = monitor.ErrPlaceInvalid
		} else {
			err = a.cfg.monitor.SetPlace(ctx, place, grant)
		}
	}
	result, out := audit.Success, restoreDone
	if err != nil {
		result, out = audit.Failed, restoreFailed
	}
	a.record(r, s.Username, audit.SettingChanged, audit.TargetMonitor, result)
	return out
}
