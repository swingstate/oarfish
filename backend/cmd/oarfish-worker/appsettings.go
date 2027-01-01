// The settings of an app that is set up (ADR 0019 A30): port, memory, the size
// of its log and variables of the person. A change makes the container anew
// from the image it runs; the folders stay. Where the app does not answer, the
// old values come back. The record written before the old container goes lets
// the next operation do the same after a power cut.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
)

const (
	opContainersSettings    = "containers.settings"
	opContainersSettingsSet = "containers.settings_set"

	maxSettingsFile = 32 << 10

	refusalVarLocked = "variable_locked"
)

// keptSettings are the values of one app that are not in its container alone.
type keptSettings struct {
	Memory int               `json:"memory"`
	LogMB  int               `json:"log_mb"`
	Env    []appsettings.Var `json:"env,omitempty"`
}

// settingsChange is what a change needs for its way back.
type settingsChange struct {
	Step    string       `json:"step"`
	Image   string       `json:"image"`
	Folder  string       `json:"folder,omitempty"`
	OldPort int          `json:"old_port"`
	NewPort int          `json:"new_port"`
	Old     keptSettings `json:"old"`
	// Stopped: a person had stopped the app.
	Stopped bool `json:"stopped,omitempty"`
}

func settingsName(app string) string { return filepath.Join(appsDir, "settings", app+".json") }
func changeName(app string) string   { return filepath.Join(appsDir, "changes", app+".json") }

func (s keptSettings) valid() bool {
	return slices.Contains(appsettings.Memory, s.Memory) && slices.Contains(logSizesMB, s.LogMB) && appsettings.ValidVars(s.Env)
}

// readSettings answers nil for an app without its own values.
func (h packageHost) readSettings(app string) (*keptSettings, error) {
	b, err := readBounded(filepath.Join(h.stateDir, settingsName(app)), maxSettingsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s keptSettings
	if json.Unmarshal(b, &s) != nil || !s.valid() {
		return nil, errors.New("the settings of " + app + " are not valid")
	}
	return &s, nil
}

func (h packageHost) keepSettings(app string, s keptSettings) error {
	return h.keep(settingsName(app), s, maxSettingsFile)
}

// settable says whether the settings of an app can be changed: one container
// (apps with parts and own containers follow).
func settable(app string) bool {
	t, ok := containerTemplates[app]
	return ok && !t.blocked && len(t.parts) == 0
}

// markSettable marks the rows whose settings the page may open.
func markSettable(rows []containerRow) {
	for i, r := range rows {
		rows[i].Settable = r.Own == "" && settable(r.Template) && r.Name == "oarfish-"+r.Template &&
			reImageRef.MatchString(r.Image) && r.Port >= firstPort && r.Port <= lastPort
	}
}

// lockedEnv are the variables of an app that Oarfish sets itself.
func lockedEnv(app string) []string {
	t := containerTemplates[app]
	var out []string
	for _, n := range []string{t.userEnv, t.passwordEnv} {
		if n != "" {
			out = append(out, n)
		}
	}
	add := func(names ...string) { out = append(out, names...) }
	if t.https {
		add("IP_HEADER", "IP_HEADER_TRUSTED_PROXIES")
	}
	// Pi-hole: it has to answer the devices of the router.
	if t.secretAfter != "" {
		add("FTLCONF_dns_listeningMode")
	}
	return out
}

// logSizeOf reads the size of the log a container was made with, for an app
// that was set up before the size was kept.
func (h packageHost) logSizeOf(ctx context.Context, app, name string) int {
	if r, err := h.readRecord(app); err == nil && r != nil {
		return r.LogMB
	}
	out, code, err := h.run(ctx, podmanTool, []string{"inspect", "--type", "container", "--format", "{{.HostConfig.LogConfig.Size}}", name})
	if err == nil && code == 0 {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.ToUpper(strings.TrimSpace(string(out))), "MB"))
		if err == nil && slices.Contains(logSizesMB, n) {
			return n
		}
	}
	return defaultLogMB
}

// withSettings puts the kept values of an app into a choice. The variables go
// to the engine in a file that is there for this one start.
func (h packageHost) withSettings(app string, c *deployChoice) (drop func(), ok bool) {
	drop = func() {}
	s, err := h.readSettings(app)
	if err != nil || s == nil {
		return drop, err == nil
	}
	c.memory, c.LogMB = s.Memory, s.LogMB
	if len(s.Env) == 0 {
		return drop, true
	}
	var b strings.Builder
	for _, v := range s.Env {
		c.vars = append(c.vars, v.Name)
		b.WriteString(v.Name + "=" + v.Value + "\n")
	}
	on := h.deployFacts(deployChoice{})
	c.varFile, drop, err = h.pass(b.String(), on.uid, on.gid)
	if err != nil {
		return func() {}, false
	}
	return drop, true
}

// currentSettings are the values the app runs with.
func (h packageHost) currentSettings(ctx context.Context, row containerRow) (keptSettings, string) {
	s, err := h.readSettings(row.Template)
	if err != nil {
		return keptSettings{}, refusalEngineOutput
	}
	if s != nil {
		return *s, refusalNone
	}
	return keptSettings{Memory: 1, LogMB: h.logSizeOf(ctx, row.Template, row.Name)}, refusalNone
}

// settingsRow finishes what is open and answers an app whose settings can be
// changed.
func (h packageHost) settingsRow(ctx context.Context, id string) (containerRow, string) {
	row, refusal := h.rowForUpdate(ctx, id)
	if refusal != refusalNone {
		return row, refusal
	}
	rows := []containerRow{row}
	markSettable(rows)
	if !rows[0].Settable {
		return row, refusalContainerGone
	}
	return row, refusalNone
}

// appSettingsView is what the page shows. The value of a secret stays here.
func (h packageHost) appSettingsView(ctx context.Context, id string, on deployHost) (*appsettings.View, string) {
	row, refusal := h.settingsRow(ctx, id)
	if refusal != refusalNone {
		return nil, refusal
	}
	s, refusal := h.currentSettings(ctx, row)
	if refusal != refusalNone {
		return nil, refusal
	}
	v := &appsettings.View{Port: row.Port, Memory: s.Memory, MemoryMB: containerTemplates[row.Template].memoryMB,
		HardwareMB: int(on.memoryMB), LogMB: s.LogMB, Env: []appsettings.ViewVar{}, Locked: lockedEnv(row.Template)}
	if v.Locked == nil {
		v.Locked = []string{}
	}
	for _, e := range s.Env {
		x := appsettings.ViewVar{Name: e.Name, Value: e.Value}
		if appsettings.Secret(e.Name) {
			x.Value, x.Secret = "", true
		}
		v.Env = append(v.Env, x)
	}
	return v, refusalNone
}

// setSettings changes the values of an app and makes its container anew.
func (h packageHost) setSettings(ctx context.Context, id string, want appsettings.Settings, on deployHost) string {
	if !want.Valid() {
		return refusalEngineFailed
	}
	row, refusal := h.settingsRow(ctx, id)
	if refusal != refusalNone {
		return refusal
	}
	app := row.Template
	t := containerTemplates[app]
	old, refusal := h.currentSettings(ctx, row)
	if refusal != refusalNone {
		return refusal
	}
	next := keptSettings{Memory: want.Memory, LogMB: want.LogMB}
	locked := lockedEnv(app)
	for _, e := range want.Env {
		if slices.Contains(locked, e.Name) {
			return refusalVarLocked
		}
		if e.Keep {
			i := slices.IndexFunc(old.Env, func(o appsettings.Var) bool { return o.Name == e.Name })
			if i < 0 {
				return refusalEngineFailed
			}
			e = old.Env[i]
		}
		next.Env = append(next.Env, appsettings.Var{Name: e.Name, Value: e.Value})
	}
	switch {
	case want.Port == row.Port && next.Memory == old.Memory && next.LogMB == old.LogMB && slices.Equal(next.Env, old.Env):
		return refusalExists
	case next.Memory > 1 && on.memoryMB < uint64(t.memoryMB*next.Memory):
		return refusalSmall
	case want.Port != row.Port && h.portBusy(want.Port):
		return refusalPortInUse
	case !on.memoryLimit:
		return refusalNoMemoryLimit
	}
	c := settingsChange{Step: stepRunning, Image: row.Image, OldPort: row.Port, NewPort: want.Port, Old: old, Stopped: row.State != "running"}
	if len(t.folders) > 0 {
		if c.Folder = h.dataFolder(ctx, row); c.Folder == "" {
			return refusalFolder
		}
	}
	// The way back needs the image; it must be there before anything goes.
	if !h.podman(ctx, "image", "exists", c.Image) {
		h.step("downloading")
		if refusal := h.pull(ctx, c.Image, on.uid, on.gid); refusal != refusalNone {
			return refusal
		}
	}
	if h.keep(changeName(app), c, maxSettingsFile) != nil {
		return refusalEngineFailed
	}
	h.step("starting")
	if h.keepSettings(app, next) == nil && h.startSettings(ctx, app, c, want.Port) && h.healthy(ctx, want.Port, t.health) {
		return h.endChange(ctx, app, c, want.Port, next.LogMB)
	}
	return h.changeBack(ctx, app, c)
}

// startSettings makes the container with the values that are kept now.
func (h packageHost) startSettings(ctx context.Context, app string, c settingsChange, port int) bool {
	return h.startVersion(ctx, app, updateRecord{Port: port, LogMB: defaultLogMB, Folder: c.Folder}, c.Image)
}

// endChange closes a change that holds: a way back of an update uses the new
// port and log size, and a stopped app stays stopped.
func (h packageHost) endChange(ctx context.Context, app string, c settingsChange, port, logMB int) string {
	if r, err := h.readRecord(app); err == nil && r != nil {
		r.Port, r.LogMB = port, logMB
		if h.writeRecord(app, *r) != nil {
			return refusalEngineFailed
		}
	}
	if removeIfThere(filepath.Join(h.stateDir, changeName(app))) != nil {
		return refusalEngineFailed
	}
	if c.Stopped {
		name := "oarfish-" + app
		if !h.podman(ctx, "stop", name) || !h.startAtBoot(ctx, name, false) {
			return refusalEngineFailed
		}
	}
	return refusalNone
}

// changeBack starts the app with the values it had.
func (h packageHost) changeBack(ctx context.Context, app string, c settingsChange) string {
	// The deadline of the change may be what ended it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wayBackDeadline)
	defer cancel()
	if h.keepSettings(app, c.Old) != nil || !h.startSettings(ctx, app, c, c.OldPort) {
		return refusalUpdateFailed
	}
	if h.endChange(ctx, app, c, c.OldPort, c.Old.LogMB) != refusalNone {
		return refusalUpdateFailed
	}
	return refusalRolledBack
}

// recoverSettings finishes what a power cut left open: the old values return.
func (h packageHost) recoverSettings(ctx context.Context) {
	for app := range containerTemplates {
		b, err := readBounded(filepath.Join(h.stateDir, changeName(app)), maxSettingsFile)
		if err != nil {
			continue
		}
		var c settingsChange
		m := []string(nil)
		if json.Unmarshal(b, &c) == nil {
			m = reAppFolder.FindStringSubmatch(c.Folder + "/x")
		}
		if c.Step != stepRunning || !reImageRef.MatchString(c.Image) || !c.Old.valid() ||
			c.OldPort < firstPort || c.OldPort > lastPort || c.Folder != "" && (m == nil || m[1] != app) {
			continue
		}
		h.changeBack(ctx, app, c)
	}
}
