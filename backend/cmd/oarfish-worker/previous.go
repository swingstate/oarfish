// The version before the last good update (ADR 0023 B2). Its image and the copy
// of the app's state stay until the next update; until then a person can go
// back to it, which loses what changed since, or delete it to win room.
package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	opContainersUpdateBack   = "containers.update_back"
	opContainersUpdateForget = "containers.update_forget"
	opContainersRemoveData   = "containers.remove_data"
)

// isUpdateOp: the steps on an app that run like an update: an update, the two
// steps on the version before it, and removing the app with its data.
func isUpdateOp(op string) bool {
	return op == opContainersUpdate || op == opContainersAutoUpdate || op == opContainersUpdateBack || op == opContainersUpdateForget || op == opContainersRemoveData || op == opContainersSettingsSet
}

// ownBefore is the version of an own container before its last update.
type ownBefore struct {
	Spec  owncontainer.Spec `json:"spec"`
	Image string            `json:"image"` // by its digest
}

// previous is the version a container can go back to; exactly one of the two
// records is set.
type previous struct {
	app    *updateRecord
	own    *ownRecord
	image  string
	folder string // "" when nothing was copied
	subs   []string
}

// previousOf answers nil when there is no version to go back to.
func (h packageHost) previousOf(row containerRow) *previous {
	if row.Own != "" {
		r, err := h.readOwn(row.Own)
		if err != nil || r.Step != stepDone || r.Prev == nil {
			return nil
		}
		folder, ok := h.ownFolder(&r.Prev.Spec)
		if !ok {
			return nil
		}
		return &previous{own: r, image: r.Prev.Image, folder: folder, subs: ownSubs(&r.Prev.Spec)}
	}
	if _, known := containerTemplates[row.Template]; !known || row.Name != "oarfish-"+row.Template {
		return nil
	}
	r, err := h.readRecord(row.Template)
	if err != nil || r == nil || r.Step != stepDone || r.Old == "" || r.New != row.Image {
		return nil
	}
	return &previous{app: r, image: r.Old, folder: r.Folder, subs: stateFolders(row.Template)}
}

// markPrevious marks the containers that can go back.
func (h packageHost) markPrevious(rows []containerRow) {
	for i, r := range rows {
		rows[i].Previous = h.previousOf(r) != nil
	}
}

// previousSize adds up the copy and the image of the version before. Parts the
// image shares with another one count too, so it is the most that gets free.
func (h packageHost) previousSize(ctx context.Context, p *previous) *int64 {
	out, code, err := h.run(ctx, podmanTool, []string{"image", "inspect", "--format", "{{.Size}}", p.image})
	bytes, errN := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil || errN != nil || code != 0 || bytes < 0 {
		return nil
	}
	sum := bytes / 1024
	if p.folder != "" && len(p.subs) > 0 {
		n := h.dataSize(ctx, p.folder+"/"+copyFolder)
		if n == nil {
			return nil
		}
		sum += *n
	}
	sum = min(sum, maxSizeKiB)
	return &sum
}

// forgetPrevious takes the version before out of the record, then removes its
// copy and its image. The record comes first: a power cut in between may leave
// files, but never a way back to half a copy.
func (h packageHost) forgetPrevious(ctx context.Context, app string, p *previous) string {
	var err error
	if p.own != nil {
		r := *p.own
		r.Prev = nil
		err = h.keepOwn(r)
	} else {
		r := *p.app
		r.Old = ""
		err = h.writeRecord(app, r)
	}
	if err != nil {
		return refusalEngineFailed
	}
	if !h.dropCopy(ctx, p.folder) {
		return refusalFolder
	}
	h.dropImage(ctx, p.image)
	return refusalNone
}

// dropCopy removes the copy in the folder of an app.
func (h packageHost) dropCopy(ctx context.Context, folder string) bool {
	return folder == "" || h.podman(ctx, "unshare", rmTool, "-rf", "--one-file-system", "--", folder+"/"+copyFolder)
}

// previousStep carries the two operations on the version before.
func (h packageHost) previousStep(ctx context.Context, op, id string, on deployHost) string {
	row, refusal := h.rowForUpdate(ctx, id)
	if refusal != refusalNone {
		return refusal
	}
	p := h.previousOf(row)
	if p == nil {
		return refusalContainerGone
	}
	if op == opContainersUpdateForget {
		h.step("removing")
		return h.forgetPrevious(ctx, row.Template, p)
	}
	// Check while the old database still runs, before a pull or a record change.
	if refusal := h.librechatUpdateRefusal(ctx, row.Template); refusal != refusalNone {
		return refusal
	}
	if !on.memoryLimit {
		return refusalNoMemoryLimit
	}
	// Everything the way back needs is looked at while the app still runs.
	for _, sub := range p.subs {
		if !h.podman(ctx, "unshare", testTool, "-d", p.folder+"/"+copyFolder+"/"+sub) {
			return refusalFolder
		}
	}
	if len(p.subs) > 0 {
		if refusal := h.roomFor(ctx, p.folder+"/"+copyFolder, p.subs); refusal != refusalNone {
			return refusal
		}
	}
	if !h.podman(ctx, "image", "exists", p.image) {
		// Someone removed it by hand.
		refusal := refusalNone
		if p.own != nil {
			_, _, refusal = h.fetchOwn(ctx, p.image, p.own.Prev.Spec.MinFreeGB, on.uid, on.gid)
		} else {
			refusal = h.pull(ctx, p.image, on.uid, on.gid)
		}
		if refusal != refusalNone {
			return refusal
		}
	}
	h.step("starting")
	if p.own != nil {
		return h.ownBack(ctx, p, on)
	}
	return h.appBack(ctx, row.Template, p)
}

// appBack changes an app to the version before. From the record on, a power
// cut ends in that version too: recoverUpdates finishes it.
func (h packageHost) appBack(ctx context.Context, app string, p *previous) string {
	if refusal := h.keptFolders(ctx, app); refusal != refusalNone {
		return refusal
	}
	r := *p.app
	// Gone back on purpose: the version left is not installed by itself again.
	h.refuseVersion(app, r.New)
	r.Step, r.Auto = stepRunning, false
	if h.writeRecord(app, r) != nil {
		return refusalEngineFailed
	}
	if refusal := h.wayBack(ctx, app, r); refusal != refusalRolledBack {
		return refusal
	}
	if !h.healthy(ctx, r.Port, containerTemplates[app].health) {
		return refusalUpdateFailed
	}
	// The record stays for the size of the log; there is no version before.
	left := r
	left.Step, left.New, left.Old = stepDone, r.Old, ""
	if h.writeRecord(app, left) != nil {
		return refusalEngineFailed
	}
	h.dropCopy(ctx, p.folder)
	h.dropImage(ctx, r.New)
	return refusalNone
}

func (h packageHost) ownBack(ctx context.Context, p *previous, on deployHost) string {
	now := p.own
	if refusal := h.givenFolders(ctx, &now.Prev.Spec); refusal != refusalNone {
		return refusal
	}
	r := ownRecord{Spec: now.Prev.Spec, Image: now.Prev.Image, Step: stepRunning}
	if h.keepOwn(r) != nil {
		return refusalEngineFailed
	}
	if h.ownWayBack(ctx, r, on.uid, on.gid) != refusalRolledBack || !h.steady(ctx, r.Spec.Container(), nil) {
		return refusalUpdateFailed
	}
	h.dropCopy(ctx, p.folder)
	h.dropImage(ctx, now.Image)
	return refusalNone
}

// dropRecord forgets a removed app; it has no way back, so the image of the
// version before goes too. The app's folder stays.
func (h packageHost) dropRecord(ctx context.Context, row containerRow) {
	p := h.previousOf(row)
	if row.Own != "" {
		_ = os.Remove(filepath.Join(h.stateDir, ownRecordName(row.Own)))
	} else {
		_ = os.Remove(h.recordPath(row.Template))
		_ = os.Remove(h.autoPath(row.Template))
		_ = os.Remove(h.refusedPath(row.Template))
		_ = os.Remove(filepath.Join(h.stateDir, settingsName(row.Template)))
		_ = os.Remove(filepath.Join(h.stateDir, changeName(row.Template)))
	}
	if p != nil {
		h.dropImage(ctx, p.image)
	}
}
