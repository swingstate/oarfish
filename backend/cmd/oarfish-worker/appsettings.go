// The settings of an app that is set up (ADR 0019 A30): port, memory, the size
// of its log, variables and existing folders of the person. A change makes the container anew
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
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	opContainersSettings    = "containers.settings"
	opContainersSettingsSet = "containers.settings_set"

	maxSettingsFile = 32 << 10

	refusalVarLocked = "variable_locked"
	// A folder of the person would cover one the app keeps its data in.
	refusalFolderLocked = "folder_locked"
	// A folder of the person is not where it was chosen.
	refusalGivenGone = "folder_missing"
)

// keptSettings are the values of one app that are not in its container alone.
type keptSettings struct {
	// Port: kept for the backup only; 0 where it was never written.
	Port   int               `json:"port,omitempty"`
	Memory int               `json:"memory"`
	LogMB  int               `json:"log_mb"`
	Env    []appsettings.Var `json:"env,omitempty"`
	// Folders are existing folders below a drive.
	Folders []owncontainer.Folder `json:"folders,omitempty"`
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
	// Parts are the images of the further containers, as they run.
	Parts map[string]string `json:"parts,omitempty"`
	// OldHost and NewHost: the address of an app that is set up for one.
	OldHost string `json:"old_host,omitempty"`
	NewHost string `json:"new_host,omitempty"`
}

func settingsName(app string) string { return filepath.Join(appsDir, "settings", app+".json") }
func changeName(app string) string   { return filepath.Join(appsDir, "changes", app+".json") }

func (s keptSettings) valid() bool {
	return (s.Port == 0 || s.Port >= firstPort && s.Port <= lastPort) && slices.Contains(appsettings.Memory, s.Memory) && slices.Contains(logSizesMB, s.LogMB) && appsettings.ValidVars(s.Env) && appsettings.ValidFolders(s.Folders)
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

// settable says whether the settings of an app can be changed (own containers
// follow).
func settable(app string) bool {
	t, ok := containerTemplates[app]
	return ok && !t.blocked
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
	add := func(names ...string) {
		for _, n := range names {
			if n != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	add(t.userEnv, t.passwordEnv)
	if t.https {
		add("IP_HEADER", "IP_HEADER_TRUSTED_PROXIES")
	}
	// Pi-hole: it has to answer the devices of the router.
	if t.secretAfter != "" {
		add("FTLCONF_dns_listeningMode")
	}
	// The keys of an app with parts, and where it finds them.
	if t.secrets != nil {
		for _, line := range t.secrets(appKeys{}) {
			name, _, _ := strings.Cut(line, "=")
			add(name)
		}
	}
	if len(t.parts) > 0 {
		for _, e := range t.env {
			if name, _, _ := strings.Cut(e, "="); slices.Contains(partEnv, name) {
				add(name)
			}
		}
	}
	// SafeBucket: its address, its keys, its storage and its first account.
	// The sign-in providers may be extended.
	if app == "safebucket" {
		for _, line := range strings.Split(safebucketEnv(deployChoice{}, appKeys{}), "\n") {
			name, _, _ := strings.Cut(line, "=")
			if strings.HasPrefix(name, "APP__") && name != "APP__MFA_REQUIRED" && name != "APP__TRASH_RETENTION_DAYS" &&
				name != "APP__MAX_UPLOAD_SIZE" && name != "APP__STATIC_FILES__ENABLED" ||
				strings.HasPrefix(name, "STORAGE__") || strings.HasPrefix(name, "DATABASE__") {
				add(name)
			}
		}
	}
	return out
}

// partEnv are the names of the list that point an app to its further
// containers or close its registration.
var partEnv = []string{"HOST", "MONGO_URI", "ALLOW_REGISTRATION", "DB_HOSTNAME", "REDIS_HOSTNAME", "REDIS_SERVER_HOST",
	"USERMAP_UID", "USERMAP_GID", "PAPERLESS_ADMIN_USER"}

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
	c.memory, c.LogMB, c.given = s.Memory, s.LogMB, s.Folders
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

// givenOf checks the folders a person gave an app: none takes the place of a
// folder of the app or lies above one, and each is there and can be used. It is
// asked before the old container goes.
func (h packageHost) givenOf(ctx context.Context, app string, folders []owncontainer.Folder) string {
	for _, m := range containerTemplates[app].folders {
		if slices.ContainsFunc(folders, func(f owncontainer.Folder) bool {
			return strings.HasPrefix(strings.TrimSuffix(m.inside, "/")+"/", f.Inside+"/")
		}) {
			return refusalFolderLocked
		}
	}
	refusal := h.givenFolders(ctx, &owncontainer.Spec{Folders: folders})
	if refusal == refusalFolder {
		return refusalGivenGone
	}
	return refusal
}

// keptFolders checks the folders an app has before a new version takes them.
func (h packageHost) keptFolders(ctx context.Context, app string) string {
	s, err := h.readSettings(app)
	if err != nil {
		return refusalEngineOutput
	}
	if s == nil {
		return refusalNone
	}
	return h.givenOf(ctx, app, s.Folders)
}

// hostOf reads the address SafeBucket is set up for.
func (h packageHost) hostOf(folder string) string {
	b, err := readBounded(h.path(folder+"/app.env"), maxSettingsFile)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "APP__API_URL=http://"); ok {
			if i := strings.LastIndexByte(v, ':'); i > 0 && reAppHost.MatchString(v[:i]) {
				return v[:i]
			}
		}
	}
	return ""
}

// readdress writes the address lines of SafeBucket's file anew and lets the
// page at that address, and only it, reach the store. Keys and account stay.
func (h packageHost) readdress(ctx context.Context, folder, host string, port int) bool {
	b, err := readBounded(h.path(folder+"/app.env"), maxSettingsFile)
	if err != nil {
		return false
	}
	web := "http://" + host + ":" + strconv.Itoa(port)
	set := map[string]string{"APP__API_URL": web, "APP__WEB_URL": web, "APP__ALLOWED_ORIGINS": web,
		"STORAGE__RUSTFS__EXTERNAL_ENDPOINT": "http://" + host + ":9000"}
	lines := strings.Split(string(b), "\n")
	for i, line := range lines {
		name, _, _ := strings.Cut(line, "=")
		if v, ok := set[name]; ok {
			lines[i] = name + "=" + v
		}
	}
	on := h.deployFacts(deployChoice{})
	return h.privateFile(folder+"/app.env", strings.Join(lines, "\n"), on.uid, on.gid) == nil &&
		h.makeBucket(ctx, "oarfish-safebucket-store", web) == nil
}

// partImages are the images the further containers run.
func (h packageHost) partImages(ctx context.Context, app string) (map[string]string, bool) {
	out := map[string]string{}
	for _, p := range containerTemplates[app].parts {
		b, code, err := h.run(ctx, podmanTool, []string{"inspect", "--type", "container", "--format", "{{.ImageName}}", "oarfish-" + app + "-" + p.name})
		image := strings.TrimSpace(string(b))
		if err != nil || code != 0 || !reImageRef.MatchString(image) {
			return nil, false
		}
		out[p.name] = image
	}
	return out, true
}

// remakeParts makes the further containers anew. The first one holds the
// network of all, so a new port means new containers for each; their folders
// and files stay.
func (h packageHost) remakeParts(ctx context.Context, app string, c settingsChange, port, logMB int) bool {
	t := containerTemplates[app]
	names := containerNames(app)
	for _, name := range names {
		if !h.podman(ctx, "rm", "--force", "--ignore", name) {
			return false
		}
	}
	choice := deployChoice{Template: app, Port: port, LogMB: logMB}
	for i, p := range t.parts {
		args := partArgs(choice, c.Folder, i)
		// The image that ran, not the one this program came with.
		args[len(args)-1-len(p.args)] = c.Parts[p.name]
		if !h.podman(ctx, args...) {
			return false
		}
	}
	return true
}

// currentSettings are the values the app runs with.
func (h packageHost) currentSettings(ctx context.Context, row containerRow) (keptSettings, string) {
	s, err := h.readSettings(row.Template)
	if err != nil {
		return keptSettings{}, refusalEngineOutput
	}
	if s != nil {
		s.Port = row.Port
		return *s, refusalNone
	}
	return keptSettings{Port: row.Port, Memory: 1, LogMB: h.logSizeOf(ctx, row.Template, row.Name)}, refusalNone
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
		HardwareMB: int(on.memoryMB), LogMB: s.LogMB, Env: []appsettings.ViewVar{}, Locked: lockedEnv(row.Template),
		Folders: append([]owncontainer.Folder{}, s.Folders...)}
	if v.Locked == nil {
		v.Locked = []string{}
	}
	if row.Template == "safebucket" {
		folder := h.dataFolder(ctx, row)
		if v.Host = h.hostOf(folder); folder == "" || v.Host == "" {
			return nil, refusalFolder
		}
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
	next := keptSettings{Port: want.Port, Memory: want.Memory, LogMB: want.LogMB, Folders: old.Folders}
	if want.Folders != nil {
		next.Folders = *want.Folders
	}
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
	folder := ""
	if len(t.folders) > 0 {
		if folder = h.dataFolder(ctx, row); folder == "" {
			return refusalFolder
		}
	}
	oldHost, newHost := "", ""
	if app == "safebucket" {
		if oldHost = h.hostOf(folder); oldHost == "" {
			return refusalFolder
		}
		if newHost = want.Host; newHost == "" {
			newHost = oldHost
		}
	} else if want.Host != "" {
		return refusalEngineFailed
	}
	switch {
	case newHost == oldHost && want.Port == row.Port && next.Memory == old.Memory && next.LogMB == old.LogMB && slices.Equal(next.Env, old.Env) && slices.Equal(next.Folders, old.Folders):
		return refusalExists
	case next.Memory > 1 && on.memoryMB < uint64(t.memoryMB*next.Memory):
		return refusalSmall
	case want.Port != row.Port && h.portBusy(want.Port):
		return refusalPortInUse
	case !on.memoryLimit:
		return refusalNoMemoryLimit
	}
	if refusal := h.givenOf(ctx, app, next.Folders); refusal != refusalNone {
		return refusal
	}
	c := settingsChange{Step: stepRunning, Image: row.Image, OldPort: row.Port, NewPort: want.Port, Old: old, Stopped: row.State != "running",
		Folder: folder, OldHost: oldHost, NewHost: newHost}
	if len(t.parts) > 0 {
		var ok bool
		if c.Parts, ok = h.partImages(ctx, app); !ok {
			return refusalEngineOutput
		}
		// A stopped app has stopped parts; the check needs them.
		for _, name := range slices.Backward(containerNames(app)[1:]) {
			if !h.startKept(ctx, name) {
				return refusalEngineFailed
			}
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
	if h.keepSettings(app, next) == nil && h.startSettings(ctx, app, c, want.Port, newHost, next.LogMB, c.NewPort != c.OldPort) && h.healthy(ctx, want.Port, t.health) {
		return h.endChange(ctx, app, c, want.Port, next.LogMB)
	}
	return h.changeBack(ctx, app, c)
}

// startSettings makes the containers with the values that are kept now.
func (h packageHost) startSettings(ctx context.Context, app string, c settingsChange, port int, host string, logMB int, moved bool) bool {
	if len(containerTemplates[app].parts) > 0 && moved && !h.remakeParts(ctx, app, c, port, logMB) {
		return false
	}
	// The rule of the store is written once the store runs.
	if app == "safebucket" && (moved || c.OldHost != c.NewHost) && !h.readdress(ctx, c.Folder, host, port) {
		return false
	}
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
		for _, name := range containerNames(app) {
			if !h.podman(ctx, "stop", name) || !h.startAtBoot(ctx, name, false) {
				return refusalEngineFailed
			}
		}
	}
	return refusalNone
}

// changeBack starts the app with the values it had.
func (h packageHost) changeBack(ctx context.Context, app string, c settingsChange) string {
	// The deadline of the change may be what ended it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wayBackDeadline)
	defer cancel()
	if h.keepSettings(app, c.Old) != nil || !h.startSettings(ctx, app, c, c.OldPort, c.OldHost, c.Old.LogMB, c.NewPort != c.OldPort) {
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
		if !appsettings.ValidHost(c.OldHost) || !appsettings.ValidHost(c.NewHost) ||
			slices.ContainsFunc(containerTemplates[app].parts, func(p partTemplate) bool { return !reImageRef.MatchString(c.Parts[p.name]) }) {
			continue
		}
		h.changeBack(ctx, app, c)
	}
}
