//go:build linux

package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"syscall"
)

// The trash of a place (ADR 0017 A3.5): list, restore, empty. All three start
// at the first folder of the place, as its owner. The records in the trash are
// files of that owner and are not trusted: a restore goes only where a change
// could go anyway.

const (
	maxTrashListed  = 200
	trashFrameItems = 20 // one data frame stays below 64 KiB
	restoreTries    = 9
)

// trashEntry is one item of the trash as the page is told of it.
type trashEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Dir     string `json:"dir"`
	Time    int64  `json:"time"`
	Bytes   int64  `json:"bytes"`
	Entries int    `json:"entries"`
}

// trashTop opens the folder that holds the trash for entries of f, the folder at
// path: the highest folder above it, below the root, that is on the same mount
// and has the same owner. That is the home directory of a user, the top of a
// drive, or a user's own folder on either.
func (w *writer) trashTop(root, path string, f *folder) (*folder, string) {
	el, code := checkPath(path)
	if code != "" {
		return nil, code
	}
	for i := 1; i <= len(el); i++ {
		top, code := w.openFolder(root, strings.Join(el[:i], "/"))
		if code != "" {
			return nil, code
		}
		if top.mntID == f.mntID && top.uid == f.uid {
			top.at = strings.Join(el[:i], "/")
			return top, ""
		}
		top.close()
	}
	return nil, filesWriteNotAllowed // a root has no trash of its own
}

// openTop opens the folder with the trash of the place of path.
func (w *writer) openTop(root, path string) (*folder, string) {
	f, code := w.openFolder(root, path)
	if code != "" {
		return nil, code
	}
	defer f.close()
	return w.trashTop(root, path, f)
}

// openTrash opens the trash below top without making it; nil with no code means
// that there is none.
func (w *writer) openTrash(top *folder) (*trash, string) {
	fd, err := openat2(top.fd, trashName, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, resolveStep|resolveNoXdev)
	if errors.Is(err, syscall.ENOENT) {
		return nil, ""
	}
	if err != nil {
		return nil, refusalOfWrite(err)
	}
	st, err := statx(fd, "", atEmptyPath)
	if err != nil || int(st.UID) != top.uid {
		syscall.Close(fd)
		return nil, filesWriteNotAllowed
	}
	return &trash{w: w, fd: fd}, ""
}

// trashList sends the newest items first.
func (w *writer) trashList(root, path string) (string, changeResult) {
	var res changeResult
	top, code := w.openTop(root, path)
	if code != "" {
		return code, res
	}
	defer top.close()
	if code := w.becomeOwner(top); code != "" {
		return code, res
	}
	tr, code := w.openTrash(top)
	if tr == nil {
		if code != "" {
			return code, res
		}
		return "none", res
	}
	defer tr.close()
	items, _ := tr.items()
	slices.Reverse(items)
	var out []trashEntry
	for _, it := range items {
		m, ok := tr.meta(it.id)
		if !ok || !validElement(m.Name) || secretName(m.Name) {
			continue
		}
		out = append(out, trashEntry{ID: it.id, Name: m.Name, Dir: m.Dir, Time: m.Time, Bytes: m.Bytes, Entries: m.Entries})
		res.Entries++
		res.Bytes += m.Bytes
		if len(out) == maxTrashListed {
			break
		}
	}
	for chunk := range slices.Chunk(out, trashFrameItems) {
		w.items(chunk)
	}
	return "none", res
}

func (w *writer) trashEmpty(root, path string) (string, changeResult) {
	var res changeResult
	top, code := w.openTop(root, path)
	if code != "" {
		return code, res
	}
	defer top.close()
	if code := w.becomeOwner(top); code != "" {
		return code, res
	}
	tr, code := w.openTrash(top)
	if tr == nil {
		if code != "" {
			return code, res
		}
		return "none", res
	}
	defer tr.close()
	items, _ := tr.items()
	for i, it := range items {
		if w.cancelled() {
			return filesCancelled, res
		}
		if !tr.purge(it.id) {
			return filesWriteFailed, res
		}
		res.Entries++
		res.Bytes += it.bytes
		w.progress(i+1, len(items), res.Bytes)
	}
	return "none", res
}

type restoreItem struct {
	id, name string
	to       *folder
	moved    bool // not to where it was
}

// restore puts items back. Every folder is opened before the change of
// identity, because no path can be looked up after it.
func (w *writer) restore(root, path string, ids []string) (string, changeResult) {
	var res changeResult
	top, code := w.openTop(root, path)
	if code != "" {
		return code, res
	}
	defer top.close()
	tr, code := w.openTrash(top)
	if tr == nil {
		if code != "" {
			return code, res
		}
		return filesNotFound, res
	}
	defer tr.close()
	var work []restoreItem
	defer func() {
		for _, it := range work {
			if it.to != top {
				it.to.close()
			}
		}
	}()
	for _, id := range ids {
		if !validTrashID(id) {
			return filesPathInvalid, res
		}
		m, ok := tr.meta(id)
		if !ok {
			return filesNotFound, res
		}
		if code := validSource(m.Name); code != "" {
			return code, res
		}
		it := restoreItem{id: id, name: m.Name, to: top, moved: true}
		if _, code := checkPath(m.Dir); code == "" && m.Root == root && (m.Dir == top.at || strings.HasPrefix(m.Dir, top.at+"/")) {
			if f, code := w.openFolder(root, m.Dir); code == "" {
				if f.uid == top.uid && f.mntID == top.mntID {
					it.to, it.moved = f, false
				} else {
					f.close()
				}
			}
		}
		work = append(work, it)
	}
	if code := w.becomeOwner(top); code != "" {
		return code, res
	}
	for _, it := range work {
		if w.cancelled() {
			return filesCancelled, res
		}
		dir, err := openat2(tr.fd, it.id, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, resolveStep|resolveNoXdev)
		if err != nil {
			return refusalOfWrite(err), res
		}
		name, err := it.name, error(nil)
		for n := 2; ; n++ {
			err = renameat2(dir, "item", it.to.fd, name, renameNoReplace)
			if !errors.Is(err, syscall.EEXIST) || n > restoreTries {
				break
			}
			name = numbered(it.name, n)
		}
		if err == nil {
			_ = unlinkat(dir, "meta", 0)
		}
		syscall.Close(dir)
		if err != nil {
			return refusalOfWrite(err), res
		}
		_ = unlinkat(tr.fd, it.id, atRemoveDir)
		res.Entries++
		if it.moved || name != it.name {
			res.Elsewhere++
		}
		w.progress(res.Entries, len(work), 0)
	}
	return "none", res
}

// numbered is "name (n).ext", cut to the length a name may have.
func numbered(name string, n int) string {
	ext := ""
	for i := len(name) - 1; i > 0 && len(name)-i <= 16; i-- {
		if name[i] == '.' {
			name, ext = name[:i], name[i:]
			break
		}
	}
	suffix := fmt.Sprintf(" (%d)%s", n, ext)
	for len(name)+len(suffix) > 255 {
		r := []rune(name)
		name = string(r[:len(r)-1])
	}
	return name + suffix
}
