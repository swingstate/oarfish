//go:build linux

package main

import (
	"errors"
	"path"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

// The further changes of A3.14: a link and the mode of an own entry. The rules
// of fswrite_linux.go hold: never as root, everything relative to an open folder.

const maxLinkTarget = 1024

func symlinkat(target string, dir int, name string) error {
	t, err := syscall.BytePtrFromString(target)
	if err != nil {
		return err
	}
	n, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	if _, _, e := syscall.Syscall(syscall.SYS_SYMLINKAT, uintptr(unsafe.Pointer(t)), uintptr(dir), uintptr(unsafe.Pointer(n))); e != 0 {
		return e
	}
	return nil
}

func linkat(oldDir int, oldName string, newDir int, newName string) error {
	o, err := syscall.BytePtrFromString(oldName)
	if err != nil {
		return err
	}
	n, err := syscall.BytePtrFromString(newName)
	if err != nil {
		return err
	}
	if _, _, e := syscall.Syscall6(syscall.SYS_LINKAT, uintptr(oldDir), uintptr(unsafe.Pointer(o)), uintptr(newDir), uintptr(unsafe.Pointer(n)), 0, 0); e != 0 {
		return e
	}
	return nil
}

// linkTarget is the rule for the text of a link: no secret name, and no place
// of the block list. A relative text is read from the folder of the link.
func linkTarget(folder, target string) string {
	if target == "" || len(target) > maxLinkTarget || !utf8.ValidString(target) || strings.ContainsFunc(target, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return filesPathInvalid
	}
	for _, e := range strings.Split(target, "/") {
		if e != "." && e != ".." && secretName(e) {
			return filesBlocked
		}
	}
	at := target
	if !path.IsAbs(at) {
		at = path.Join(folder, at)
	}
	if blockedPlace(path.Clean(at)) {
		return filesBlocked
	}
	return ""
}

func (w *writer) symlink(rootID, rel string, c changeWork) (string, changeResult) {
	var res changeResult
	if code := validNewName(c.Name); code != "" {
		return code, res
	}
	root, ok := rootNamed(rootID)
	if !ok {
		return filesRootUnknown, res
	}
	if code := linkTarget(path.Join(root.path, rel), c.Target); code != "" {
		return code, res
	}
	f, code := w.openFolder(rootID, rel)
	if code != "" {
		return code, res
	}
	defer f.close()
	if code := w.becomeOwner(f); code != "" {
		return code, res
	}
	if err := symlinkat(c.Target, f.fd, c.Name); err != nil {
		if errors.Is(err, syscall.EEXIST) {
			res.Name = c.Name
		}
		return refusalOfWrite(err), res
	}
	res.Entries = 1
	return "none", res
}

// chmodder sets permission bits. Below the chosen entries (recursive) a file
// keeps its right to run as it is: only a right that the new mode also has
// stays, none is added.
type chmodder struct {
	w                    *writer
	mode                 uint32
	recursive            bool
	uid                  int
	done, skipped, total int
}

func (m *chmodder) entry(dir int, name string, here uint64, below bool) string {
	if m.w.cancelled() {
		return filesCancelled
	}
	// Hidden and secret entries are never changed (A3.14).
	if hiddenName(name) || secretName(name) {
		m.skipped++
		return ""
	}
	st, err := entryKind(dir, name)
	if err != nil {
		return refusalOfWrite(err)
	}
	kind := st.Mode & sFmt
	if st.MntID != here || kind != syscall.S_IFDIR && kind != syscall.S_IFREG {
		m.skipped++
		return ""
	}
	if int(st.UID) != m.uid {
		return filesOwnerDiffers
	}
	const flags = syscall.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK | syscall.O_NOCTTY
	fd, err := openat2(dir, name, flags, resolveStep|resolveNoXdev)
	if errors.Is(err, syscall.EACCES) && kind == syscall.S_IFREG {
		fd, err = openat2(dir, name, syscall.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, resolveStep|resolveNoXdev)
	}
	// No right at all, not even for its owner: give it the right to read first.
	if errors.Is(err, syscall.EACCES) && allowRead(dir, name, st) == nil {
		fd, err = openat2(dir, name, flags, resolveStep|resolveNoXdev)
	}
	if err != nil {
		return refusalOfWrite(err)
	}
	defer syscall.Close(fd)
	now, err := statx(fd, "", atEmptyPath)
	if err != nil || !sameEntry(now, st) || int(now.UID) != m.uid {
		return filesChanged
	}
	mode := m.mode
	if below && kind == syscall.S_IFREG {
		mode = mode&0o666 | mode&uint32(now.Mode)&0o111
	}
	if kind == syscall.S_IFDIR && m.recursive {
		names, err := readNames(fd)
		if err != nil {
			return filesWriteFailed
		}
		// Open to its owner while what is inside is changed.
		if err := syscall.Fchmod(fd, uint32(now.Mode)&0o7777|0o700); err != nil {
			return refusalOfWrite(err)
		}
		for _, n := range names {
			if code := m.entry(fd, n, here, true); code != "" {
				_ = syscall.Fchmod(fd, uint32(now.Mode)&0o7777)
				return code
			}
		}
	}
	// The set-group-id bit of a folder stays; no special bit is ever set.
	if kind == syscall.S_IFDIR {
		mode |= uint32(now.Mode) & syscall.S_ISGID
	}
	if err := syscall.Fchmod(fd, mode); err != nil {
		return refusalOfWrite(err)
	}
	m.done++
	m.w.progress(m.done, m.total, 0)
	return ""
}

// allowRead adds the owner's right to read to an entry that cannot be opened.
// The entry is held by an O_PATH descriptor, so that no link is followed.
func allowRead(dir int, name string, was statxBuf) error {
	const oPath = 0x200000
	fd, err := openat2(dir, name, oPath|syscall.O_NOFOLLOW, resolveStep|resolveNoXdev)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	st, err := statx(fd, "", atEmptyPath)
	if err != nil || !sameEntry(st, was) || st.UID != was.UID {
		return syscall.EACCES
	}
	return syscall.Chmod("/proc/self/fd/"+strconv.Itoa(fd), uint32(st.Mode)&0o7777|0o400)
}

func (w *writer) chmod(rootID, rel string, c changeWork) (string, changeResult) {
	var res changeResult
	if len(c.Names) == 0 || c.Mode < 0 || c.Mode > 0o777 {
		return filesPathInvalid, res
	}
	f, code := w.openFolder(rootID, rel)
	if code != "" {
		return code, res
	}
	defer f.close()
	if code := w.becomeOwner(f); code != "" {
		return code, res
	}
	total := len(c.Names)
	if c.Recursive {
		t, code := w.countNames(f, c.Names)
		if code != "" {
			return code, res
		}
		if t.entries+t.skipped > c.Expect {
			return filesChanged, res
		}
		total = t.entries
	}
	m := &chmodder{w: w, mode: uint32(c.Mode), recursive: c.Recursive, uid: f.uid, total: total}
	for _, n := range c.Names {
		if code := m.entry(f.fd, n, f.mntID, false); code != "" {
			res.Entries, res.Skipped = m.done, m.skipped
			return code, res
		}
	}
	res.Entries, res.Skipped = m.done, m.skipped
	return "none", res
}
