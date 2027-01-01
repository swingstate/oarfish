// The folders the containers of Podman use (ADR 0017 A5). The broker reads this
// record before Files deletes, renames or moves something. It is written after
// every change of the containers and by the list when the containers are others
// than those recorded, so a list normally asks the engine nothing more.
package main

import (
	"context"
	"encoding/json"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	usedFoldersFile = "folders.json"
	maxUsedFolders  = 256 << 10
	usedDeadline    = 10 * time.Second
)

// usedFolder is one folder on the hardware that a container uses. Open: what is
// in it belongs to the person (music, films, a folder they chose), so only the
// folder itself has to stay. Apps are the names of those that use it.
type usedFolder struct {
	Path string   `json:"path"`
	Open bool     `json:"open,omitempty"`
	Apps []string `json:"apps"`
}

// usedFolders is the record. Changing: containers are being changed, or were
// when the power went, and the folders may be incomplete.
type usedFolders struct {
	Changing bool         `json:"changing,omitempty"`
	IDs      []string     `json:"ids"`
	Folders  []usedFolder `json:"folders"`
}

func usedFoldersName() string { return filepath.Join(appsDir, usedFoldersFile) }

func (h packageHost) readUsedFolders() (usedFolders, bool) {
	var u usedFolders
	b, err := readBounded(filepath.Join(h.stateDir, usedFoldersName()), maxUsedFolders)
	return u, err == nil && json.Unmarshal(b, &u) == nil
}

// changesContainers: every operation but those known to make and remove none.
func changesContainers(op string) bool {
	switch op {
	case opContainersList, opContainersSizes, opContainersOwnCheck, opContainersImages, opContainersImageRemove, opContainersUse, opContainersInspect, opContainersLogs:
		return false
	}
	return !isLifecycleOp(op) && !isOwnStream(op)
}

// foldersChanging marks the record; what it names stays in it.
func (h packageHost) foldersChanging() {
	u, ok := h.readUsedFolders()
	if ok && u.Changing {
		return
	}
	u.Changing = true
	_ = h.keep(usedFoldersName(), u, maxUsedFolders)
}

// foldersChanged writes the record anew after a change. The change may have
// used up its own time. A failure leaves the mark for the next list.
func (h packageHost) foldersChanged() {
	ctx, cancel := context.WithTimeout(context.Background(), usedDeadline)
	defer cancel()
	if rows, _, refusal := h.listContainers(ctx, engineRef); refusal == refusalNone {
		h.noteFolders(ctx, rows)
	}
}

// noteFolders brings the record up to date with the containers of a list.
func (h packageHost) noteFolders(ctx context.Context, rows []containerRow) {
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r.allIDs()...)
	}
	slices.Sort(ids)
	if u, ok := h.readUsedFolders(); ok && !u.Changing && slices.Equal(u.IDs, ids) {
		return
	}
	folders := []usedFolder{}
	if len(ids) > 0 {
		args := []string{"inspect", "--type", "container", "--format", `{{$name := .Name}}{{range .Mounts}}{{if eq .Type "bind"}}{{println $name .Source}}{{end}}{{end}}`}
		out, code, err := h.run(ctx, podmanTool, append(args, ids...))
		if err != nil || code != 0 || len(out) > maxContainerOutput {
			h.foldersChanging()
			return
		}
		folders = usedFoldersOf(string(out))
	}
	if h.keep(usedFoldersName(), usedFolders{IDs: ids, Folders: folders}, maxUsedFolders) != nil {
		h.foldersChanging()
	}
}

// usedFoldersOf reads one mount a line: the name of the container, which has no
// space, and the source. Only what Files can reach counts.
func usedFoldersOf(out string) []usedFolder {
	folders := []usedFolder{}
	add := func(f usedFolder) {
		if i := slices.IndexFunc(folders, func(g usedFolder) bool { return g.Path == f.Path }); i >= 0 {
			folders[i].Open = folders[i].Open && f.Open
			if !slices.Contains(folders[i].Apps, f.Apps[0]) {
				folders[i].Apps = append(folders[i].Apps, f.Apps[0])
			}
			return
		}
		folders = append(folders, f)
	}
	for line := range strings.Lines(out) {
		name, p, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		by := []string{appLabel(name)}
		if !utf8.ValidString(p) || path.Clean(p) != p ||
			!slices.ContainsFunc([]string{"/home/", "/media/", "/mnt/", "/srv/"}, func(r string) bool { return strings.HasPrefix(p, r) }) {
			continue
		}
		app, sub, ok := appFolderParts(p)
		if !ok {
			add(usedFolder{Path: p, Open: true, Apps: by})
			continue
		}
		// The app's folder holds more than what is mounted: its password file
		// and the copy of the version before.
		add(usedFolder{Path: app, Apps: by})
		if sub != "" {
			add(usedFolder{Path: p, Open: isContentFolder(path.Base(app), sub), Apps: by})
		}
	}
	return folders
}

// appLabel is what a person knows a container by: the id of the app, also for
// its further containers, the name they gave an own one, else its own name.
func appLabel(name string) string {
	if own, ok := strings.CutPrefix(name, owncontainer.Prefix); ok {
		return engineText(own, maxContainerName)
	}
	app, ours := strings.CutPrefix(name, "oarfish-")
	if ours {
		for id, t := range containerTemplates {
			if slices.ContainsFunc(t.parts, func(p partTemplate) bool { return app == id+"-"+p.name }) {
				return id
			}
		}
	}
	return engineText(app, maxContainerName)
}

// appFolderParts splits <base>/oarfish-apps/<app>/<sub> into the app's folder
// and what follows it.
func appFolderParts(p string) (app, sub string, ok bool) {
	base, rest, found := strings.Cut(p, "/"+appsFolder+"/")
	drive, onDrive := strings.CutPrefix(base, mountRoot+"/")
	if !found || base != systemAppBase && (!onDrive || strings.Contains(drive, "/")) {
		return "", "", false
	}
	name, sub, _ := strings.Cut(rest, "/")
	return base + "/" + appsFolder + "/" + name, sub, true
}

// isContentFolder: the app list says that a person puts files into this one.
func isContentFolder(app, sub string) bool {
	t := containerTemplates[app]
	return slices.ContainsFunc(t.folders, func(m appMount) bool { return m.sub == sub }) && !slices.Contains(stateFolders(app), sub)
}
