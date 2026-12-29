// containers.sizes (ADR 0019 A16): how much room each container of Podman
// takes: its image with what it wrote inside itself, and the folder of an app
// Oarfish set up. It is an operation and a class of its own, because adding up
// a large folder takes time and must not hold up the list or a step.
package main

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	opContainersSizes    = "containers.sizes"
	classContainersSizes = "containers-sizes"

	// sizesDeadline is below the time the broker waits; what is not added up
	// by then has no size.
	sizesDeadline = 18 * time.Second
	maxSizeKiB    = 1 << 40

	maxImageVersion = 40

	duTool = "/usr/bin/du"
)

// containerSize is the room of one container. An app with a part counts both.
type containerSize struct {
	ID string `json:"id"`
	// AppKiB: the image and what the container wrote inside itself.
	AppKiB int64 `json:"app_kib"`
	// DataKiB: the app's folder; absent when there is none or it could not be
	// added up in time.
	DataKiB *int64 `json:"data_kib,omitempty"`
	// Folder: where the app keeps its data, in the exact form of appFolders.
	Folder string `json:"folder,omitempty"`
	// ImageKiB and Version: the image alone, and the version it says it has.
	ImageKiB int64  `json:"image_kib,omitempty"`
	Version  string `json:"version,omitempty"`
	// PreviousKiB: the kept version before the last update, its image and copy.
	PreviousKiB *int64 `json:"previous_kib,omitempty"`
}

// reAppFolder is a folder below an app's own folder, as appFolders makes it.
var reAppFolder = regexp.MustCompile(`^(?:/srv|/mnt/[a-z][a-z0-9]{0,10})/` + appsFolder + `/([a-z][a-z-]{0,30})/[a-z]{1,20}$`)

func (h packageHost) containerSizes(ctx context.Context) ([]containerSize, string) {
	ctx, cancel := context.WithTimeout(ctx, sizesDeadline)
	defer cancel()
	out, code, err := h.run(ctx, podmanTool, []string{"ps", "--all", "--no-trunc", "--size", "--format", "json"})
	if err != nil || code != 0 {
		return nil, refusalEngineFailed
	}
	rows, err := parsePodman(out)
	if err != nil {
		return nil, refusalEngineOutput
	}
	var in []struct {
		ID   string `json:"Id"`
		Size struct {
			Root int64 `json:"rootFsSize"`
			Own  int64 `json:"rwSize"`
		} `json:"Size"`
	}
	if json.Unmarshal(out, &in) != nil {
		return nil, refusalEngineOutput
	}
	used := map[string]int64{}
	for _, c := range in {
		// The size of the file system holds what the container wrote.
		used[c.ID] = min(max(c.Size.Root, c.Size.Own, 0)/1024, maxSizeKiB)
	}
	sizes := []containerSize{}
	for _, r := range rows[:min(len(rows), maxContainers)] {
		s := containerSize{ID: r.ID}
		for _, id := range r.allIDs() {
			s.AppKiB += used[id]
		}
		if len(containerTemplates[r.Template].folders) > 0 {
			s.Folder = h.dataFolder(ctx, r)
		}
		if r.Own != "" {
			if o, err := h.readOwn(r.Own); err == nil {
				if folder, ok := h.ownFolder(&o.Spec); ok {
					s.Folder = folder
				}
			}
		}
		if r.Template != "" || r.Own != "" {
			s.ImageKiB, s.Version = h.imageAbout(ctx, r.Image)
			// Not every image says it; the list does for the one it names.
			if t := containerTemplates[r.Template]; s.Version == "" && r.Image == t.image {
				s.Version = t.version
			}
		}
		sizes = append(sizes, s)
	}
	// Adding up takes the time that is left; every folder is known by now.
	for i := range sizes {
		if sizes[i].Folder != "" {
			sizes[i].DataKiB = h.dataSize(ctx, sizes[i].Folder)
		}
		if p := h.previousOf(rows[i]); p != nil {
			sizes[i].PreviousKiB = h.previousSize(ctx, p)
		}
	}
	return sizes, refusalNone
}

// imageAbout reads the size of an image and the version in its label, which is
// foreign text.
func (h packageHost) imageAbout(ctx context.Context, image string) (int64, string) {
	out, code, err := h.run(ctx, podmanTool, []string{"image", "inspect", "--format", `{{.Size}} {{index .Labels "org.opencontainers.image.version"}}`, "--", image})
	if err != nil || code != 0 || len(out) > maxContainerOutput {
		return 0, ""
	}
	size, version, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	n, err := strconv.ParseInt(size, 10, 64)
	if err != nil || n < 0 {
		return 0, ""
	}
	return min(n/1024, maxSizeKiB), engineText(version, maxImageVersion)
}

// dataFolder is the folder of an app. The path comes from the engine and is
// used only in the exact form appFolders makes for this template.
func (h packageHost) dataFolder(ctx context.Context, r containerRow) string {
	out, code, err := h.run(ctx, podmanTool, []string{"inspect", "--type", "container", "--format", "{{range .Mounts}}{{println .Source}}{{end}}", r.ID})
	if err != nil || code != 0 || len(out) > maxContainerOutput {
		return ""
	}
	// An image may declare a folder that Oarfish does not fill, as Paperless-ngx
	// does: the engine gives it a volume of its own, in no fixed order.
	for line := range strings.Lines(string(out)) {
		source := strings.TrimSuffix(line, "\n")
		if m := reAppFolder.FindStringSubmatch(source); m != nil && m[1] == r.Template {
			return path.Dir(source)
		}
	}
	return ""
}

// dataSize adds up the folder of an app. The files belong to the ids of its
// containers: only the engine's own user namespace reads them all.
func (h packageHost) dataSize(ctx context.Context, folder string) *int64 {
	// du ends with 1 when a file went away while it was reading; the sum stands.
	out, code, err := h.run(ctx, podmanTool, []string{"unshare", duTool, "--summarize", "--block-size=1K", "--one-file-system", "--", folder})
	if err != nil || code > 1 || ctx.Err() != nil {
		return nil
	}
	number, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\t")
	n, err := strconv.ParseInt(number, 10, 64)
	if err != nil || n < 0 || n > maxSizeKiB {
		return nil
	}
	return &n
}
