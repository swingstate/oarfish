// containers.remove_data (ADR 0019 A20): an app goes together with its folder.
// Only the folder Oarfish made for the app is deleted; a folder of a drive that
// a person chose for an own container stays.
package main

import (
	"context"
	"path"
	"slices"
	"strings"
)

// refusalDataKept: the app is gone, its folder is still there.
const refusalDataKept = "app_data_kept"

func (h packageHost) removeWithData(ctx context.Context, id string) string {
	if !reContainerID.MatchString(id) {
		return refusalContainerGone
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal
	}
	i := slices.IndexFunc(rows, func(r containerRow) bool { return r.ID == id })
	if i < 0 {
		return refusalContainerGone
	}
	folder, ok := h.dataToDelete(ctx, rows[i])
	// Nothing is removed while the data cannot be reached.
	if !ok {
		return refusalFolder
	}
	if refusal := h.removeContainer(ctx, id); refusal != refusalNone {
		return refusal
	}
	if folder != "" && !h.podman(ctx, "unshare", rmTool, "-rf", "--one-file-system", "--", folder) {
		return refusalDataKept
	}
	return refusalNone
}

// dataToDelete is the folder of an app, "" when it has none. false: it has one
// that cannot be told or is not there now.
func (h packageHost) dataToDelete(ctx context.Context, r containerRow) (string, bool) {
	var folder string
	switch {
	case r.Own != "":
		o, err := h.readOwn(r.Own)
		if err != nil {
			return "", false
		}
		f, ok := h.ownFolder(&o.Spec)
		return f, ok
	case len(containerTemplates[r.Template].folders) == 0:
		return "", true
	default:
		folder = h.dataFolder(ctx, r)
	}
	if folder == "" {
		return "", false
	}
	// <base>/oarfish-apps/<app>: the drive of the base has to be mounted.
	base := path.Dir(path.Dir(folder))
	place := ""
	if base != systemAppBase {
		place = strings.TrimPrefix(base, mountRoot+"/")
	}
	got, ok := h.appBase(place)
	return folder, ok && got == base
}
