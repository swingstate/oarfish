// Updating an app of the list, with the way back (ADR 0023 B). The new image is
// downloaded while the old app runs; then the app stops, its folders of the
// kind state are copied, and the new version is started. Where it does not
// answer, the copy goes back and the old version is started from its digest.
// A record written before the app stops lets the next operation finish the way
// back after a power cut. Everything in the app's folder is done as the
// engine's user inside its user namespace.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/applist"
)

const (
	// The new version did not work and the old one runs again.
	refusalRolledBack = "update_rolled_back"
	// Neither version runs; the copy of the data is kept.
	refusalUpdateFailed = "update_failed"
	// LibreChat has no local account yet; create one before changing versions.
	refusalAccountRequired = "account_required"

	// copyFolder, in the app's folder, holds the state from before the last
	// update. No container mounts it.
	copyFolder = ".before-update"

	cpTool = "/usr/bin/cp"
	rmTool = "/usr/bin/rm"

	updateFreeGB  = 2
	defaultLogMB  = 5
	maxRecordSize = 4 << 10

	// stepCopying: the old app may be stopped, its data is as it was and the
	// copy may be half. stepRunning: the copy is whole and the new version may
	// have changed the data.
	stepCopying = "copying"
	stepRunning = "running"
	stepDone    = "done"
)

// reImageRef is an image by its digest, the only form an update starts.
var reImageRef = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:-]{0,200}@sha256:[0-9a-f]{64}$`)

// updateRecord is what an update of one app needs for its way back.
type updateRecord struct {
	Step   string `json:"step"`
	Port   int    `json:"port"`
	LogMB  int    `json:"log_mb"`
	Folder string `json:"folder,omitempty"`
	// Old is empty in a record that is done and has no version to go back to.
	Old string `json:"old_image"`
	New string `json:"new_image"`
	// Auto: nobody clicked; a power cut then holds the new version back.
	Auto bool `json:"auto,omitempty"`
}

func (h packageHost) recordPath(app string) string {
	return filepath.Join(h.stateDir, appsDir, "installed", app+".json")
}

func (h packageHost) writeRecord(app string, r updateRecord) error {
	p := h.recordPath(app)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(p+".new", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(p+".new", p)
}

// readRecord answers nil for an app without a record. A record that cannot be
// read or does not have the fixed form is an error: nothing is guessed.
func (h packageHost) readRecord(app string) (*updateRecord, error) {
	b, err := readBounded(h.recordPath(app), maxRecordSize)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r updateRecord
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	m := reAppFolder.FindStringSubmatch(r.Folder + "/x")
	if r.Step != stepCopying && r.Step != stepRunning && r.Step != stepDone || r.Port < firstPort || r.Port > lastPort ||
		!slices.Contains(logSizesMB, r.LogMB) || !reImageRef.MatchString(r.Old) && (r.Old != "" || r.Step != stepDone) || !reImageRef.MatchString(r.New) ||
		r.Folder != "" && (m == nil || m[1] != app) {
		return nil, errors.New("the record of " + app + " is not valid")
	}
	return &r, nil
}

// podman runs one step and reports whether it ended well.
func (h packageHost) podman(ctx context.Context, args ...string) bool {
	_, code, err := h.run(ctx, podmanTool, args)
	return err == nil && code == 0
}

// containerNames are the app's container and then its parts, the one whose
// network the others use last: this is the order to stop them in, and its
// reverse the order to start them in.
func containerNames(app string) []string {
	names := []string{"oarfish-" + app}
	for _, p := range slices.Backward(containerTemplates[app].parts) {
		names = append(names, "oarfish-"+app+"-"+p.name)
	}
	return names
}

// stateFolders are the folders an update copies, the part's folder included.
func stateFolders(app string) []string {
	t := containerTemplates[app]
	out := slices.Clone(t.state)
	for _, p := range t.parts {
		out = append(out, p.folder.sub)
	}
	return out
}

// rowForUpdate finishes what an earlier update left open and answers the
// container, when it is one Oarfish set up.
func (h packageHost) rowForUpdate(ctx context.Context, id string) (containerRow, string) {
	if !reContainerID.MatchString(id) {
		return containerRow{}, refusalContainerGone
	}
	if refusal := h.recoverUpdates(ctx); refusal != refusalNone {
		return containerRow{}, refusal
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return containerRow{}, refusal
	}
	i := slices.IndexFunc(rows, func(r containerRow) bool { return r.ID == id })
	if i < 0 || rows[i].Own == "" && (rows[i].Template == "" || rows[i].Name != "oarfish-"+rows[i].Template) {
		return containerRow{}, refusalContainerGone
	}
	return rows[i], refusalNone
}

// updateContainer puts the version of the list in the place of the one that
// runs. free and memory are checked as for a deploy.
func (h packageHost) updateContainer(ctx context.Context, id string, on deployHost) string {
	row, refusal := h.rowForUpdate(ctx, id)
	if refusal != refusalNone {
		return refusal
	}
	if row.Own != "" {
		return h.updateOwn(ctx, row, on)
	}
	return h.updateApp(ctx, row, on, false)
}

// updateApp changes an app of the list to the version of the list.
func (h packageHost) updateApp(ctx context.Context, row containerRow, on deployHost, auto bool) string {
	app := row.Template
	t, known := containerTemplates[app]
	switch {
	case !known || t.blocked:
		return refusalEngineFailed
	case row.Image == t.image:
		return refusalExists
	case !reImageRef.MatchString(row.Image) || row.Port < firstPort || row.Port > lastPort:
		return refusalEngineOutput
	case on.memoryMB < uint64(t.minMemoryMB):
		return refusalSmall
	case on.freeBytes < updateFreeGB<<30:
		return refusalNoSpace
	case !on.memoryLimit:
		return refusalNoMemoryLimit
	}
	if refusal := h.librechatUpdateRefusal(ctx, app); refusal != refusalNone {
		return refusal
	}
	if refusal := h.keptFolders(ctx, app); refusal != refusalNone {
		return refusal
	}
	r := updateRecord{Step: stepCopying, Port: row.Port, LogMB: defaultLogMB, Old: row.Image, New: t.image, Auto: auto}
	// A record of an earlier update knows the person's log size.
	if old, err := h.readRecord(app); err == nil && old != nil {
		r.LogMB = old.LogMB
	}
	if len(t.folders) > 0 {
		if r.Folder = h.dataFolder(ctx, row); r.Folder == "" {
			return refusalFolder
		}
	}
	// A click tries again whatever was held back.
	if !auto && removeIfThere(h.refusedPath(app)) != nil {
		return refusalEngineFailed
	}
	h.step("downloading")
	if refusal := h.pull(ctx, t.image, on.uid, on.gid); refusal != refusalNone {
		return refusal
	}
	// The version before this one gives way, then there must be room for the
	// new copy.
	if p := h.previousOf(row); p != nil {
		if refusal := h.forgetPrevious(ctx, app, p); refusal != refusalNone {
			return refusal
		}
	}
	if r.Folder != "" {
		if !h.dropCopy(ctx, r.Folder) {
			return refusalFolder
		}
		if refusal := h.roomFor(ctx, r.Folder, stateFolders(app)); refusal != refusalNone {
			return refusal
		}
	}
	if h.writeRecord(app, r) != nil {
		return refusalEngineFailed
	}
	h.step("copying")
	// failed holds the version back after a way back or a broken update.
	failed := func(refusal string) string {
		if refusal == refusalRolledBack || refusal == refusalUpdateFailed {
			h.refuseVersion(app, r.New)
		}
		return refusal
	}
	if !h.copyState(ctx, app, r.Folder) {
		// Nothing is changed yet: the old containers start again.
		return failed(h.restartOld(ctx, app, r))
	}
	r.Step = stepRunning
	if h.writeRecord(app, r) != nil {
		return failed(h.restartOld(ctx, app, r))
	}
	h.step("starting")
	if h.startVersion(ctx, app, r, r.New) && h.healthy(ctx, r.Port, t.health) {
		r.Step = stepDone
		if h.writeRecord(app, r) != nil {
			return refusalEngineFailed
		}
		return refusalNone
	}
	return failed(h.wayBack(ctx, app, r))
}

// roomFor refuses an update whose copy of the folders would not fit.
func (h packageHost) roomFor(ctx context.Context, folder string, subs []string) string {
	need := int64(0)
	for _, sub := range subs {
		n := h.dataSize(ctx, folder+"/"+sub)
		if n == nil {
			return refusalFolder
		}
		need += *n
	}
	if h.free == nil {
		return refusalNoSpace
	}
	free, ok := h.free(h.path(folder))
	if !ok || free/1024 < uint64(need)+100<<10 {
		return refusalNoSpace
	}
	return refusalNone
}

// copyState stops the app and copies its state folders.
func (h packageHost) copyState(ctx context.Context, app, folder string) bool {
	for _, name := range containerNames(app) {
		if !h.podman(ctx, "stop", name) {
			return false
		}
	}
	return h.copyFolders(ctx, folder, stateFolders(app))
}

// copyFolders copies folders of an app into its copy folder.
func (h packageHost) copyFolders(ctx context.Context, folder string, subs []string) bool {
	if len(subs) == 0 {
		return true
	}
	// The app's folder belongs to the engine's user.
	if !h.podman(ctx, "unshare", "/usr/bin/mkdir", "--", folder+"/"+copyFolder) {
		return false
	}
	for _, sub := range subs {
		if !h.podman(ctx, "unshare", cpTool, "-a", "--", folder+"/"+sub, folder+"/"+copyFolder+"/"+sub) {
			return false
		}
	}
	return true
}

// restartOld starts the containers that were only stopped. Recovery gets a
// fresh bound even when the operation that interrupted the copy was cancelled.
func (h packageHost) restartOld(ctx context.Context, app string, r updateRecord) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wayBackDeadline)
	defer cancel()
	for _, name := range slices.Backward(containerNames(app)) {
		if !h.startKept(ctx, name) {
			return refusalUpdateFailed
		}
	}
	if os.Remove(h.recordPath(app)) != nil {
		return refusalUpdateFailed
	}
	return refusalRolledBack
}

// startVersion replaces the app's container by one of the image. The parts keep
// their containers and start again. LibreChat's account is checked before the
// caller stops the database; this function must not query the stopped database.
func (h packageHost) startVersion(ctx context.Context, app string, r updateRecord, image string) bool {
	names := containerNames(app)
	if !h.podman(ctx, "rm", "--force", "--ignore", names[0]) {
		return false
	}
	for _, part := range slices.Backward(names[1:]) {
		if !h.startKept(ctx, part) {
			return false
		}
	}
	t := containerTemplates[app]
	// Port 53 is looked at here: until now the old container held it.
	dnsBind := ""
	if t.dns {
		var free bool
		if dnsBind, free = h.dnsBind(h.lanAddress()); !free {
			return false
		}
	}
	choice := deployChoice{Template: app, Port: r.Port, LogMB: r.LogMB}
	if h.stickGranted(app) {
		choice.Stick = "kept"
	}
	drop, ok := h.withSettings(app, &choice)
	if !ok {
		return false
	}
	defer drop()
	args := deployArgs(choice, r.Folder, dnsBind)
	// The image stands before the command that replaces its own.
	args[len(args)-1-len(t.args)] = image
	return h.podman(ctx, args...)
}

// recoverUpdates finishes what a power cut or the end of the unit left open:
// an app whose record is not done gets its old version back. LibreChat errors
// are returned so an empty installation keeps its exact account_required refusal.
func (h packageHost) recoverUpdates(ctx context.Context) string {
	h.recoverOwn(ctx)
	h.recoverSettings(ctx)
	for app := range containerTemplates {
		r, err := h.readRecord(app)
		if err != nil || r == nil {
			continue
		}
		if app == "librechat" && r.Step != stepDone {
			if refusal := h.librechatRecoveryRefusal(ctx); refusal != refusalNone {
				return refusal
			}
		}
		// A power cut during an automatic run: not again by itself. The note
		// comes before the way back, which drops the record.
		if r.Auto && r.Step != stepDone {
			h.refuseVersion(app, r.New)
		}
		refusal := refusalNone
		switch r.Step {
		case stepCopying:
			refusal = h.restartOld(ctx, app, *r)
		case stepRunning:
			refusal = h.wayBack(ctx, app, *r)
		}
		if app == "librechat" && r.Step != stepDone && refusal != refusalRolledBack {
			return refusal
		}
	}
	return refusalNone
}

// wayBack puts the copy of the state back and starts the old version.
func (h packageHost) wayBack(ctx context.Context, app string, r updateRecord) string {
	// The deadline of the update may be what ended it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wayBackDeadline)
	defer cancel()
	if !h.podman(ctx, "rm", "--force", "--ignore", "oarfish-"+app) {
		return refusalUpdateFailed
	}
	for _, name := range containerNames(app)[1:] {
		if !h.podman(ctx, "stop", name) {
			return refusalUpdateFailed
		}
	}
	if !h.foldersBack(ctx, r.Folder, stateFolders(app)) {
		return refusalUpdateFailed
	}
	if !h.startVersion(ctx, app, r, r.Old) {
		return refusalUpdateFailed
	}
	if os.Remove(h.recordPath(app)) != nil {
		return refusalUpdateFailed
	}
	return refusalRolledBack
}

// foldersBack puts the copies in the place of the folders.
func (h packageHost) foldersBack(ctx context.Context, folder string, subs []string) bool {
	for _, sub := range subs {
		from := folder + "/" + copyFolder + "/" + sub
		// Nothing is removed before the copy is there to take its place.
		if !h.podman(ctx, "unshare", testTool, "-d", from) ||
			!h.podman(ctx, "unshare", rmTool, "-rf", "--one-file-system", "--", folder+"/"+sub) ||
			!h.podman(ctx, "unshare", cpTool, "-a", "--", from, folder+"/"+sub) {
			return false
		}
	}
	return true
}

const wayBackDeadline = 3 * time.Minute

// healthy waits until the app's page answers, within the time of its entry.
func (h packageHost) healthy(ctx context.Context, port int, check applist.Health) bool {
	if h.answersHTTP == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(check.Seconds)*time.Second)
	defer cancel()
	pause := h.pause
	if pause == 0 {
		pause = 2 * time.Second
	}
	path := "/" + strings.TrimPrefix(check.Path, "/")
	for {
		if h.answersHTTP(ctx, port, path) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pause):
		}
	}
}

// answeredStatus reads the start of an HTTP answer, "HTTP/1.1 200".
func answeredStatus(start string) bool {
	version, status, ok := strings.Cut(start, " ")
	code, err := strconv.Atoi(status)
	return ok && err == nil && strings.HasPrefix(version, "HTTP/1.") && (code >= 200 && code < 400 || code == 401)
}
