// Automatic updates of apps of the signed list (ADR 0031 M7). The consent of a
// person and the version that is not to be tried again are stored here, by
// root, beside the records of ADR 0023 B: the service cannot set either, and
// it cannot name an image. An automatic update is the update a person starts,
// with the same way back.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	opContainersAutoSet    = "containers.auto_set"
	opContainersAutoUpdate = "containers.auto_update"

	// No consent of a person is stored for this app.
	refusalAutoNotAllowed = "auto_not_allowed"
	// This version was taken back or did not work; a person decides.
	refusalVersionRefused = "version_refused"
	// An app that does not run is left alone.
	refusalAppStopped = "app_stopped"
)

func (h packageHost) autoPath(app string) string {
	return filepath.Join(h.stateDir, appsDir, "auto", app+".json")
}

func (h packageHost) refusedPath(app string) string {
	return filepath.Join(h.stateDir, appsDir, "refused", app+".json")
}

// writeSynced replaces a small file of root so that a power cut leaves the old
// content or the new one.
func writeSynced(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path+".new", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// autoAllowed says whether a person consented. Only the file's presence with
// its fixed content counts.
func (h packageHost) autoAllowed(app string) bool {
	b, err := readBounded(h.autoPath(app), maxRecordSize)
	return err == nil && string(b) == `{"auto":true}`
}

// refusedImage is the version of an app that is not tried again, "" for none.
// A record that cannot be read refuses every version: nothing is guessed.
func (h packageHost) refusedImage(app string) (string, bool) {
	b, err := readBounded(h.refusedPath(app), maxRecordSize)
	if errors.Is(err, fs.ErrNotExist) {
		return "", true
	}
	var r struct {
		Image string `json:"image"`
	}
	if err != nil || json.Unmarshal(b, &r) != nil || !reImageRef.MatchString(r.Image) {
		return "", false
	}
	return r.Image, true
}

func (h packageHost) refuseVersion(app, image string) {
	b, err := json.Marshal(map[string]string{"image": image})
	if err == nil {
		err = writeSynced(h.refusedPath(app), b)
	}
	if err != nil && h.autoAllowed(app) {
		// Without the note the same version would be tried every night.
		_ = os.Remove(h.autoPath(app))
	}
}

// setAuto stores or removes the consent for an app of the list.
func (h packageHost) setAuto(ctx context.Context, id string, on bool) string {
	row, refusal := h.rowForUpdate(ctx, id)
	if refusal != refusalNone {
		return refusal
	}
	if _, known := containerTemplates[row.Template]; !known || row.Own != "" {
		return refusalContainerGone
	}
	var err error
	if on {
		err = writeSynced(h.autoPath(row.Template), []byte(`{"auto":true}`))
	} else {
		err = removeIfThere(h.autoPath(row.Template))
	}
	if err != nil {
		return refusalEngineFailed
	}
	return refusalNone
}

// autoUpdate is the update nobody clicked: only with a stored consent, for an
// app of the list that runs, to another version of the list that did not fail
// before.
func (h packageHost) autoUpdate(ctx context.Context, id string, on deployHost) string {
	row, refusal := h.rowForUpdate(ctx, id)
	if refusal != refusalNone {
		return refusal
	}
	t, known := containerTemplates[row.Template]
	if !known || row.Own != "" || !h.autoAllowed(row.Template) {
		return refusalAutoNotAllowed
	}
	if row.Image == t.image {
		return refusalExists
	}
	if refused, ok := h.refusedImage(row.Template); !ok || refused == t.image {
		return refusalVersionRefused
	}
	if row.State != "running" {
		return refusalAppStopped
	}
	return h.updateApp(ctx, row, on, true)
}

// markAuto tells the rows what a person allowed and what is held back.
func (h packageHost) markAuto(rows []containerRow) {
	for i, r := range rows {
		t, known := containerTemplates[r.Template]
		if !known || r.Own != "" || r.Name != "oarfish-"+r.Template {
			continue
		}
		rows[i].Auto = h.autoAllowed(r.Template)
		refused, ok := h.refusedImage(r.Template)
		rows[i].Held = r.Image != t.image && (!ok || refused == t.image)
	}
}
