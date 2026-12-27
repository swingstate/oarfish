// containers.images and containers.image_remove (ADR 0019 A18): the images
// Podman keeps, who uses each, and removing one that nothing uses. Nothing is
// removed with force, so an image of a container stays.
package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

const (
	opContainersImages      = "containers.images"
	opContainersImageRemove = "containers.image_remove"

	maxImages    = 64
	maxImageName = 200
)

type imageRow struct {
	ID string `json:"id"`
	// Name: the repository, with its tag when it has one; foreign text.
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	SizeKiB int64  `json:"size_kib"`
	// Used: the containers made from it.
	Used []string `json:"used,omitempty"`
	// Kept: it is the version before an app's last update.
	Kept bool `json:"kept,omitempty"`
}

// listImages reads the images and marks those a container or a way back needs.
// What cannot be read refuses: an image must never look free by mistake.
func (h packageHost) listImages(ctx context.Context) ([]imageRow, string) {
	out, code, err := h.run(ctx, podmanTool, []string{"images", "--no-trunc", "--format", "json"})
	if err != nil || code != 0 {
		return nil, refusalEngineFailed
	}
	var in []struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		Size   int64             `json:"Size"`
		Labels map[string]string `json:"Labels"`
	}
	if len(out) > maxContainerOutput || json.Unmarshal(out, &in) != nil {
		return nil, refusalEngineOutput
	}
	out, code, err = h.run(ctx, podmanTool, []string{"ps", "--all", "--no-trunc", "--format", "json"})
	if err != nil || code != 0 {
		return nil, refusalEngineFailed
	}
	containers, err := parsePodman(out)
	if err != nil {
		return nil, refusalEngineOutput
	}
	var made []struct {
		ID      string `json:"Id"`
		ImageID string `json:"ImageID"`
	}
	if json.Unmarshal(out, &made) != nil {
		return nil, refusalEngineOutput
	}
	used := map[string][]string{}
	for _, c := range made {
		image := strings.TrimPrefix(c.ImageID, "sha256:")
		if reContainerID.MatchString(c.ID) && len(used[image]) < maxContainers {
			used[image] = append(used[image], c.ID)
		}
	}
	kept := map[string]bool{}
	for _, r := range containers {
		p := h.previousOf(r)
		if p == nil {
			continue
		}
		out, code, err := h.run(ctx, podmanTool, []string{"image", "inspect", "--format", "{{.Id}}", p.image})
		// An image someone removed by hand is in no list to keep.
		if err == nil && code == 0 {
			kept[strings.TrimPrefix(strings.TrimSpace(string(out)), "sha256:")] = true
		}
	}
	rows := []imageRow{}
	for _, i := range in {
		id := strings.TrimPrefix(i.ID, "sha256:")
		if !reContainerID.MatchString(id) || slices.ContainsFunc(rows, func(r imageRow) bool { return r.ID == id }) {
			continue
		}
		row := imageRow{ID: id, SizeKiB: min(max(i.Size, 0)/1024, maxSizeKiB), Used: used[id], Kept: kept[id],
			Version: engineText(i.Labels["org.opencontainers.image.version"], maxImageVersion)}
		if len(i.Names) > 0 {
			name, _, _ := strings.Cut(i.Names[0], "@")
			row.Name = engineText(name, maxImageName)
		}
		rows = append(rows, row)
		if len(rows) == maxImages {
			break
		}
	}
	return rows, refusalNone
}

// removeImage removes one image that nothing needs, looked at again now.
func (h packageHost) removeImage(ctx context.Context, id string) string {
	rows, refusal := h.listImages(ctx)
	if refusal != refusalNone {
		return refusal
	}
	i := slices.IndexFunc(rows, func(r imageRow) bool { return r.ID == id })
	switch {
	case i < 0:
		return refusalContainerGone
	case len(rows[i].Used) > 0 || rows[i].Kept:
		return "host_changed"
	}
	if h.podman(ctx, "image", "rm", "--", id) {
		return refusalNone
	}
	// An image with several names goes only after they are taken off.
	if h.podman(ctx, "untag", id) && h.podman(ctx, "image", "rm", "--", id) {
		return refusalNone
	}
	return refusalEngineFailed
}
