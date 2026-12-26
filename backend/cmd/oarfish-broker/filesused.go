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
)

// usedFolder: Open says that only the folder itself has to stay.
type usedFolder struct {
	Path string `json:"path"`
	Open bool   `json:"open"`
}

// usedFolders is the record. While Changing is set, or without a record, every
// folder below oarfish-apps counts as used.
type usedFolders struct {
	Changing bool         `json:"changing"`
	Folders  []usedFolder `json:"folders"`
}

// usedHere is the member used of the answer to files.list: all of the folder's
// entries, or those named.
type usedHere struct {
	All   bool     `json:"all"`
	Names []string `json:"names"`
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

// holds reports whether p has to stay where it is: it is a used folder, a used
// folder is below it, or it is in one whose content is the container's.
func (u usedFolders) holds(p string) bool {
	if u.Changing && reAnyAppFolder.MatchString(p) {
		return true
	}
	nearest := usedFolder{Open: true}
	for _, f := range u.Folders {
		if f.Path == p || strings.HasPrefix(f.Path, p+"/") {
			return true
		}
		if strings.HasPrefix(p, f.Path+"/") && len(f.Path) > len(nearest.Path) {
			nearest = f
		}
	}
	return !nearest.Open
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
func (u usedFolders) here(dir string) *usedHere {
	// No entry can have this name: it stands for any other one.
	if u.holds(dir + "/\x00") {
		return &usedHere{All: true, Names: []string{}}
	}
	names, size := []string{}, 0
	note := func(name string) {
		if !slices.Contains(names, name) {
			names = append(names, name)
			size += len(name)
		}
	}
	for _, f := range u.Folders {
		if rest, ok := strings.CutPrefix(f.Path, dir+"/"); ok {
			name, _, _ := strings.Cut(rest, "/")
			note(name)
		}
	}
	if u.Changing && !slices.Contains(names, "oarfish-apps") && reAnyAppFolder.MatchString(dir+"/oarfish-apps") {
		note("oarfish-apps")
	}
	switch {
	case len(names) == 0:
		return nil
	case size > maxUsedNames:
		return &usedHere{All: true, Names: []string{}}
	}
	return &usedHere{Names: names}
}
