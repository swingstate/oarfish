package main

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The folders that containers use (ADR 0017 A5). Files deletes, renames and
// moves nothing that would take such a folder away from its container, nor what
// is in it, unless the content is the person's own. The worker of the
// containers writes the record; the broker decides, before a worker of Files is
// started. The page gets the same answer with a listing, to offer nothing that
// would be refused.
const (
	usedFoldersFile = "folders.json"
	maxUsedFolders  = 256 << 10
	// maxUsedNames: the bytes of the names in one answer, which has 8 KiB.
	maxUsedNames = 4 << 10
	// maxUsedBy: the page names three apps at most, and says that there are more.
	maxUsedBy = 4
)

// usedFolder: Open says that only the folder itself has to stay, Apps who uses
// it.
type usedFolder struct {
	Path string   `json:"path"`
	Open bool     `json:"open"`
	Apps []string `json:"apps"`
}

// usedFolders is the record. While Changing is set, or without a record, every
// folder below oarfish-apps counts as used.
type usedFolders struct {
	Changing bool         `json:"changing"`
	Folders  []usedFolder `json:"folders"`
}

// usedEntry is one element of the member used of the answer to files.list: an
// entry of the folder, or with an empty name every entry, and the apps that use
// it. No app: it is not known which.
type usedEntry struct {
	Name string   `json:"name"`
	By   []string `json:"by"`
}

var reAnyAppFolder = regexp.MustCompile(`^(?:/srv|/mnt/[^/]+)/oarfish-apps(?:/|$)`)

// takesAway: the operations that a used folder does not allow.
func takesAway(op string) bool {
	return op == opFilesDelete || op == opFilesRename || op == opFilesMove
}

// podmanManaged: only then are there containers the record speaks of. A ledger
// that cannot be read does not open anything.
func (b *broker) podmanManaged() bool {
	b.ledgerMu.Lock()
	defer b.ledgerMu.Unlock()
	entries, err := b.readLedger()
	if err != nil {
		return true
	}
	i := packageEntry(entries, podmanRef)
	return i >= 0 && entries[i].State == string(hostManaged)
}

// readUsedFolders answers false when there is no record that can be read.
func (b *broker) readUsedFolders() (usedFolders, bool) {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, appsDir, usedFoldersFile), maxUsedFolders)
	var u usedFolders
	if err != nil || json.Unmarshal(data, &u) != nil {
		return usedFolders{Changing: true}, false
	}
	return u, true
}

// usedFoldersNow is the record for a change. Without one, as after the update
// that brought it, the containers are listed once, which writes it.
func (b *broker) usedFoldersNow(req request) usedFolders {
	if !b.podmanManaged() {
		return usedFolders{}
	}
	u, ok := b.readUsedFolders()
	if !ok && !b.packageRunning() {
		if _, refusal := b.runContainers(request{Op: opContainersList, Engine: podmanRef, CorrelationID: req.CorrelationID}); refusal == "" {
			u, _ = b.readUsedFolders()
		}
	}
	return u
}

// holds reports whether p has to stay where it is, and for whom: it is a used
// folder, a used folder is below it, or it is in one whose content is the
// container's.
func (u usedFolders) holds(p string) (bool, []string) {
	held, by := u.Changing && reAnyAppFolder.MatchString(p), []string{}
	nearest := usedFolder{Open: true}
	note := func(f usedFolder) {
		held = true
		for _, a := range f.Apps {
			if len(by) < maxUsedBy && len(a) <= maxNameBytes && !slices.Contains(by, a) {
				by = append(by, a)
			}
		}
	}
	for _, f := range u.Folders {
		if f.Path == p || strings.HasPrefix(f.Path, p+"/") {
			note(f)
		}
		if strings.HasPrefix(p, f.Path+"/") && len(f.Path) > len(nearest.Path) {
			nearest = f
		}
	}
	if !nearest.Open {
		note(nearest)
	}
	return held, by
}

// hostPath is a place of Files as the system names it. The worker follows no
// link on the way, so there is no second name for it.
func hostPath(root, rel string) string {
	i := slices.IndexFunc(filesRoots, func(r filesRoot) bool { return r.ID == root })
	if i < 0 {
		return ""
	}
	if rel == "" {
		return filesRoots[i].Path
	}
	return filesRoots[i].Path + "/" + rel
}

// here is what a listing of dir says; nil when nothing in it is used.
func (u usedFolders) here(dir string) []usedEntry {
	// No entry can have this name: it stands for any other one.
	if held, by := u.holds(dir + "/\x00"); held {
		return []usedEntry{{By: by}}
	}
	names := []string{}
	for _, f := range u.Folders {
		if rest, ok := strings.CutPrefix(f.Path, dir+"/"); ok {
			name, _, _ := strings.Cut(rest, "/")
			names = append(names, name)
		}
	}
	if u.Changing && reAnyAppFolder.MatchString(dir+"/oarfish-apps") {
		names = append(names, "oarfish-apps")
	}
	slices.Sort(names)
	var out []usedEntry
	size := 0
	for _, name := range slices.Compact(names) {
		_, by := u.holds(dir + "/" + name)
		out = append(out, usedEntry{Name: name, By: by})
		size += len(name) + len(strings.Join(by, "")) + 32
	}
	if size > maxUsedNames {
		return []usedEntry{{By: []string{}}}
	}
	return out
}
