//go:build linux

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// The writing side of Files (ADR 0017 A3; step F3). It runs in the class
// files-write and does what the reading classes never do: create, rename, move,
// copy and delete below the fixed roots. Four rules shape all of it.
//
//  1. Never as root. The directory that is changed is opened first, as root,
//     with the walk of F-3. Its owner is read from the open descriptor, and the
//     process becomes that user and group (no other group) and drops every
//     capability before any entry is created or removed (A3.2). Nothing is
//     looked up by a path afterwards: every step is relative to an open
//     descriptor and never follows a link.
//  2. One ownerIdentity per operation. A move needs both folders to have the same
//     owner; a copy runs as the owner of the target folder; a delete as the
//     owner of the folder that holds the entries.
//  3. Counted before changed. A copy, a move and a delete count what they
//     touch first. The count may not exceed what the dialog showed (expect),
//     and nothing changes when it does.
//  4. Nothing hidden, nothing secret, nothing that is a mount, and nothing is
//     replaced without the word replace (A3.4).

// The limits of A3.3.
const (
	maxChangeEntries = 10_000
	maxChangeBytes   = 8 << 30
	keepFree         = 256 << 20 // stays free for an upload or a copy
	freeCheckEvery   = 64 << 20
	// flushEvery: the page cache of a copy counts against MemoryMax= of the unit
	// where the kernel enforces it; what is written is pushed out and dropped.
	flushEvery      = 8 << 20
	copyPiece       = 64 << 10
	trashName       = ".oarfish-trash"
	tempPrefix      = ".oarfish-"
	maxTrashPercent = 20
)

// The refusals of a change, in addition to those of Files.
const (
	filesWriteNotAllowed = "files_write_not_allowed"
	filesExists          = "files_exists"
	filesIsDirectory     = "files_is_directory"
	filesOwnerDiffers    = "files_owner_differs"
	filesIsMount         = "files_is_mount"
	filesInvalidTarget   = "files_invalid_target"
	filesTooMany         = "files_too_many"
	filesChanged         = "files_changed"
	filesNoSpace         = "files_no_space"
	filesNeedsPermanent  = "files_needs_permanent"
	filesWouldLose       = "files_would_lose"
	filesCancelled       = "files_cancelled"
	filesWriteFailed     = "files_write_failed"
)

// The actions of a change.
const (
	actionCount  = "count"
	actionMkdir  = "mkdir"
	actionRename = "rename"
	actionMove   = "move"
	actionCopy   = "copy"
	actionDelete = "delete"

	actionTrashList  = "trash_list"
	actionRestore    = "restore"
	actionTrashEmpty = "trash_empty"
	actionUpload     = "upload"
	actionSave       = "save"
	actionSymlink    = "symlink"
	actionChmod      = "chmod"
	actionPack       = "pack"
	actionUnpack     = "unpack"
)

// changeResult is what an operation did.
type changeResult struct {
	Entries int   // entries made, moved, copied or removed
	Skipped int   // links, special files and foreign mounts left out
	Bytes   int64 // of the content
	Trashed bool  // delete: the entries went into the trash
	// Elsewhere: restore, the entries that did not get their old place or name.
	Elsewhere int
	// Name is the name that is taken, with files_exists: the second question
	// names it.
	Name string
}

// ownerIdentity is how the process becomes the owner of a folder. Production drops
// every capability; a test records the call.
type ownerIdentity interface {
	become(uid, gid int) error
}

// writer is the engine of one operation.
type writer struct {
	h         *hostFiles
	ident     ownerIdentity
	progress  func(done, total int, bytes int64)
	cancelled func() bool
	now       func() time.Time
	nonce     func() string
	// renames: a move between these two folders is a rename. Tests force the
	// other way, which needs a second drive.
	renames func(src, dst *folder) bool
	items   func([]trashEntry) // the trash list
	// Of an upload: ready says that the checks passed and the content may
	// come; body is where it comes from.
	ready func() bool
	body  io.Reader
}

func newWriter(h *hostFiles, ident ownerIdentity) *writer {
	return &writer{h: h, ident: ident, now: time.Now, cancelled: func() bool { return false },
		progress: func(int, int, int64) {}, items: func([]trashEntry) {},
		renames: func(src, dst *folder) bool { return src.mntID == dst.mntID }, nonce: func() string {
			var b [4]byte
			_, _ = rand.Read(b[:])
			return hex.EncodeToString(b[:])
		}}
}

// ---- names -----------------------------------------------------------------------

// validNewName is the rule for a name that is made (A3.4): a valid element, no
// leading or trailing space, not hidden and not a secret. The refusal is the
// code that says why.
func validNewName(name string) string {
	switch {
	case !validElement(name), name != strings.TrimSpace(name):
		return filesPathInvalid
	case hiddenName(name):
		return filesBlocked
	case secretName(name):
		return filesBlocked
	}
	return ""
}

// validSource is the rule for an entry that is changed: a valid element that is
// neither hidden nor secret.
func validSource(name string) string {
	if !validElement(name) {
		return filesPathInvalid
	}
	if hiddenName(name) || secretName(name) {
		return filesBlocked
	}
	return ""
}

// ---- opening the folders ---------------------------------------------------------

// folder is an open directory with what the rules need to know of it.
type folder struct {
	fd       int
	uid, gid int
	dev      device
	mntID    uint64
	at       string // the path below the root; set for the folder of a trash
	// host is the path as the mount table names it. The walk followed no link,
	// and the program could not read it from /proc once it has dropped its
	// rights.
	host string
}

func (f *folder) close() {
	if f.fd >= 0 {
		syscall.Close(f.fd)
		f.fd = -1
	}
}

func rootNamed(id string) (fileRoot, bool) {
	i := slices.IndexFunc(fileRoots, func(r fileRoot) bool { return r.id == id })
	if i < 0 {
		return fileRoot{}, false
	}
	return fileRoots[i], true
}

// openFolder walks to a folder and reads its owner. A folder of root is not
// writable through Oarfish (A3.2).
func (w *writer) openFolder(rootID, path string) (*folder, string) {
	root, ok := rootNamed(rootID)
	if !ok {
		return nil, filesRootUnknown
	}
	el, code := checkPath(path)
	if code != "" {
		return nil, code
	}
	for _, e := range el {
		if hiddenName(e) {
			return nil, filesBlocked // nothing hidden is a place of a change
		}
	}
	fd, code := w.h.walk(root, el)
	if code != "" {
		return nil, code
	}
	st, err := statx(fd, "", atEmptyPath)
	if err != nil {
		syscall.Close(fd)
		return nil, filesWriteFailed
	}
	if len(el) == 0 {
		syscall.Close(fd)
		return nil, filesWriteNotAllowed // a root itself is never a place of a change
	}
	return &folder{fd: fd, uid: int(st.UID), gid: int(st.GID), dev: st.device(), mntID: st.MntID, host: root.path + "/" + strings.Join(el, "/")}, ""
}

// folderChain is every folder from below the root down to path.
func (w *writer) folderChain(rootID, path string) ([]statxBuf, string) {
	root, ok := rootNamed(rootID)
	if !ok {
		return nil, filesRootUnknown
	}
	el, code := checkPath(path)
	if code != "" {
		return nil, code
	}
	var chain []statxBuf
	for i := 1; i <= len(el); i++ {
		fd, code := w.h.walk(root, el[:i])
		if code != "" {
			return nil, code
		}
		st, err := statx(fd, "", atEmptyPath)
		syscall.Close(fd)
		if err != nil {
			return nil, filesWriteFailed
		}
		chain = append(chain, st)
	}
	return chain, ""
}

// ---- small system calls -----------------------------------------------------------

const (
	renameNoReplace = 1 << 0

	sFmt = syscall.S_IFMT
)

func renameat2(oldDir int, oldName string, newDir int, newName string, flags uint) error {
	o, err := syscall.BytePtrFromString(oldName)
	if err != nil {
		return err
	}
	n, err := syscall.BytePtrFromString(newName)
	if err != nil {
		return err
	}
	for {
		_, _, e := syscall.Syscall6(sysRenameat2, uintptr(oldDir), uintptr(unsafe.Pointer(o)), uintptr(newDir), uintptr(unsafe.Pointer(n)), uintptr(flags), 0)
		if e == syscall.EINTR {
			continue
		}
		// NFS knows no flags of a rename.
		if e == syscall.EINVAL && flags == renameNoReplace {
			return renameNoFlags(oldDir, oldName, newDir, newName)
		}
		if e != 0 {
			return e
		}
		return nil
	}
}

// renameNoFlags is a rename that replaces nothing, without the kernel's flag. A
// file is linked and unlinked, which cannot replace; a folder cannot be linked
// and is renamed after a look, and a rename never replaces a folder with
// something in it.
func renameNoFlags(oldDir int, oldName string, newDir int, newName string) error {
	if _, err := statx(newDir, newName, atNoFollow); err == nil {
		return syscall.EEXIST
	} else if !errors.Is(err, syscall.ENOENT) {
		return err
	}
	o, err := syscall.BytePtrFromString(oldName)
	if err != nil {
		return err
	}
	n, err := syscall.BytePtrFromString(newName)
	if err != nil {
		return err
	}
	_, _, e := syscall.Syscall6(syscall.SYS_LINKAT, uintptr(oldDir), uintptr(unsafe.Pointer(o)), uintptr(newDir), uintptr(unsafe.Pointer(n)), 0, 0)
	if e == 0 {
		return syscall.Unlinkat(oldDir, oldName)
	}
	// A plain rename can replace a file; only a folder takes this way.
	if st, err := statx(oldDir, oldName, atNoFollow); err != nil || st.Mode&sFmt != syscall.S_IFDIR {
		return e
	}
	return syscall.Renameat(oldDir, oldName, newDir, newName)
}

func unlinkat(dir int, name string, flags int) error {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	for {
		_, _, e := syscall.Syscall(syscall.SYS_UNLINKAT, uintptr(dir), uintptr(unsafe.Pointer(p)), uintptr(flags))
		if e == syscall.EINTR {
			continue
		}
		if e != 0 {
			return e
		}
		return nil
	}
}

const atRemoveDir = 0x200

// setTimes sets the time of last change of an open file, keeping the access time.
func setTimes(fd int, sec int64, nsec uint32) {
	ts := [2]syscall.Timespec{{Nsec: (1 << 30) - 2}, {Sec: sec, Nsec: int64(nsec)}} // UTIME_OMIT, then the time
	_, _, _ = syscall.Syscall6(syscall.SYS_UTIMENSAT, uintptr(fd), 0, uintptr(unsafe.Pointer(&ts[0])), 0, 0, 0)
}

func fsFree(fd int) (free, total int64) {
	var s syscall.Statfs_t
	if err := syscall.Fstatfs(fd, &s); err != nil {
		return 0, 0
	}
	return int64(s.Bavail) * int64(s.Bsize), int64(s.Blocks) * int64(s.Bsize)
}

// dropWritten writes the copy so far to the drive and gives the cached pages of
// both files back. A failed write fails the copy here: the kernel reports it
// once, so a later fsync of the same file would not.
func dropWritten(in, out int) error {
	const dontNeed = 4 // POSIX_FADV_DONTNEED
	if err := syscall.Fdatasync(out); err != nil {
		return err
	}
	for _, fd := range []int{in, out} {
		_, _, _ = syscall.Syscall6(syscall.SYS_FADVISE64, uintptr(fd), 0, 0, dontNeed, 0, 0)
	}
	return nil
}

// syncDirectory makes the names of a folder safe on the drive.
func syncDirectory(dir int) error {
	fd, err := openat2(dir, ".", syscall.O_RDONLY|syscall.O_DIRECTORY, resolveStep|resolveNoXdev)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	return syscall.Fsync(fd)
}

// stamp is what an entry was when it was copied.
type stamp struct {
	major, minor, links, nsec, cnsec uint32
	ino, size                        uint64
	sec, csec                        int64
}

func stampOf(st statxBuf) stamp {
	return stamp{major: st.DevMajor, minor: st.DevMinor, links: st.Nlink, ino: st.Ino, size: st.Size,
		sec: st.MtimeSec, nsec: st.MtimeNsec, csec: st.CtimeSec, cnsec: st.CtimeNsec}
}

// same: a is what was copied and b is what is there now. A file with a second
// name changes its time of status when that name is removed, so that time and
// the count of names are not compared for it.
func (a stamp) same(b stamp) bool {
	if a.links > 1 {
		a.links, b.links, a.csec, b.csec, a.cnsec, b.cnsec = 0, 0, 0, 0, 0, 0
	}
	return a == b
}

func sameEntry(a, b statxBuf) bool {
	return a.DevMajor == b.DevMajor && a.DevMinor == b.DevMinor && a.Ino == b.Ino
}

// refusalOfWrite maps the error of a change.
func refusalOfWrite(err error) string {
	switch {
	case errors.Is(err, syscall.ENOENT):
		return filesNotFound
	case errors.Is(err, syscall.EEXIST), errors.Is(err, syscall.ENOTEMPTY):
		return filesExists
	case errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM), errors.Is(err, syscall.EROFS):
		return filesWriteNotAllowed
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return filesNoSpace
	case errors.Is(err, syscall.EXDEV):
		return filesInvalidTarget
	case errors.Is(err, syscall.EISDIR):
		return filesIsDirectory
	}
	return filesWriteFailed
}

// entryKind reads one entry without following a link.
func entryKind(dir int, name string) (statxBuf, error) { return statx(dir, name, atNoFollow) }

// ---- counting -------------------------------------------------------------------

// tally is the result of counting what a change touches.
type tally struct {
	entries, skipped int
	mounts           int // of the skipped ones, other drives
	bytes            int64
}

func (t *tally) tooMuch() bool {
	return t.entries+t.skipped > maxChangeEntries || t.bytes > maxChangeBytes
}

// openDirectory opens a directory below dir for reading, on the same file system.
func openDirectory(dir int, name string) (int, error) {
	return openat2(dir, name, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, resolveStep|resolveNoXdev)
}

func readNames(fd int) ([]string, error) {
	dup, err := syscall.Dup(fd)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(dup), "directory")
	defer f.Close()
	var all []string
	for {
		names, err := f.Readdirnames(256)
		all = append(all, names...)
		if len(all) > maxChangeEntries+1 {
			return all, nil // far more than allowed; the caller counts it as too many
		}
		if errors.Is(err, io.EOF) {
			return all, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// count adds the entry name of dir and, for a directory, everything below it.
// A link, a special file and a foreign mount are skipped and counted as such.
func (w *writer) count(dir int, name string, here uint64, t *tally) string {
	if w.cancelled() {
		return filesCancelled
	}
	st, err := entryKind(dir, name)
	if err != nil {
		return refusalOfWrite(err)
	}
	if st.MntID != here {
		t.skipped++
		t.mounts++
		return ""
	}
	switch st.Mode & sFmt {
	case syscall.S_IFREG:
		t.entries++
		t.bytes += int64(st.Size)
	case syscall.S_IFDIR:
		t.entries++
		sub, err := openDirectory(dir, name)
		if err != nil {
			return refusalOfWrite(err)
		}
		defer syscall.Close(sub)
		names, err := readNames(sub)
		if err != nil {
			return filesWriteFailed
		}
		for _, n := range names {
			if code := w.count(sub, n, here, t); code != "" {
				return code
			}
			if t.tooMuch() {
				return filesTooMany
			}
		}
	default:
		t.skipped++
	}
	if t.tooMuch() {
		return filesTooMany
	}
	return ""
}

// countNames counts the selection of a folder.
func (w *writer) countNames(f *folder, names []string) (tally, string) {
	var t tally
	for _, n := range names {
		if code := w.count(f.fd, n, f.mntID, &t); code != "" {
			return t, code
		}
	}
	return t, ""
}

// ---- become the owner ------------------------------------------------------------

func (w *writer) becomeOwner(f *folder) string {
	if f.uid == 0 || f.gid == 0 {
		return filesWriteNotAllowed
	}
	if w.ident.become(f.uid, f.gid) != nil {
		return filesWriteFailed
	}
	return ""
}

// ---- leftovers --------------------------------------------------------------------

// leftover is the name of a temporary file or folder of a change.
func leftover(name string) bool {
	id, ok := strings.CutPrefix(name, tempPrefix)
	id = strings.TrimSuffix(id, "-old")
	_, err := hex.DecodeString(id)
	return ok && len(id) == 8 && err == nil && id == strings.ToLower(id)
}

// sweep removes what a change that was killed left in the folder. One change
// runs at a time, so none of it is in use. A temporary name never holds the only
// copy of anything: it is a copy, an upload, an archive, or a second name.
func (w *writer) sweep(f *folder) {
	dir, err := openDirectory(f.fd, ".")
	if err != nil {
		return
	}
	defer syscall.Close(dir)
	names, err := readNames(dir)
	if err != nil {
		return
	}
	for _, n := range names {
		if !leftover(n) {
			continue
		}
		st, err := entryKind(f.fd, n)
		if err != nil || int(st.UID) != f.uid || st.MntID != f.mntID {
			continue
		}
		// A share can be in use by another machine: only what has rested a day.
		if m, ok := w.h.mount(f.mntID); ok && slices.Contains(shareTypes, m.fstype) && w.now().Unix()-st.CtimeSec < 24*3600 {
			continue
		}
		quiet := *w
		quiet.cancelled = func() bool { return false }
		quiet.progress = func(int, int, int64) {}
		_ = (&remover{w: &quiet, here: f.mntID}).entry(f.fd, n)
	}
}

// ---- the operations ------------------------------------------------------------

// change runs one action of a request. It returns the code for the result file
// ("none" when nothing was refused) and what was done.
func (w *writer) change(root, path string, c changeWork) (string, changeResult) {
	var res changeResult
	fail := func(code string) (string, changeResult) { return code, res }
	if c.TrashPercent < 0 || c.TrashPercent > maxTrashPercent || len(c.Names) > 200 {
		return fail(filesPathInvalid)
	}
	for _, n := range c.Names {
		if code := validSource(n); code != "" {
			return fail(code)
		}
	}
	if len(c.Names) != len(slices.Compact(sortedCopy(c.Names))) {
		return fail(filesPathInvalid) // the same name twice
	}
	switch c.Action {
	case actionMkdir:
		return w.mkdir(root, path, c)
	case actionRename:
		return w.rename(root, path, c)
	case actionMove, actionCopy:
		return w.moveOrCopy(root, path, c)
	case actionDelete:
		return w.remove(root, path, c)
	case actionCount:
		return w.countOnly(root, path, c)
	case actionTrashList:
		return w.trashList(root, path)
	case actionRestore:
		return w.restore(root, path, c.Names)
	case actionTrashEmpty:
		return w.trashEmpty(root, path)
	case actionUpload, actionSave:
		return w.upload(root, path, c)
	case actionSymlink:
		return w.symlink(root, path, c)
	case actionChmod:
		return w.chmod(root, path, c)
	case actionPack:
		return w.pack(root, path, c)
	case actionUnpack:
		return w.unpack(root, path, c)
	}
	return fail(filesPathInvalid)
}

func sortedCopy(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

func (w *writer) mkdir(root, path string, c changeWork) (string, changeResult) {
	var res changeResult
	if code := validNewName(c.Name); code != "" {
		return code, res
	}
	f, code := w.openFolder(root, path)
	if code != "" {
		return code, res
	}
	defer f.close()
	if code := w.becomeOwner(f); code != "" {
		return code, res
	}
	if err := syscall.Mkdirat(f.fd, c.Name, 0o755); err != nil {
		return refusalOfWrite(err), res
	}
	// The mask of the unit does not apply. The mode is set on the opened folder:
	// by name it would follow a link put there in between.
	if made, err := openDirectory(f.fd, c.Name); err == nil {
		_ = syscall.Fchmod(made, 0o755)
		syscall.Close(made)
	}
	res.Entries = 1
	return "none", res
}

func (w *writer) rename(root, path string, c changeWork) (string, changeResult) {
	var res changeResult
	if len(c.Names) != 1 {
		return filesPathInvalid, res
	}
	if code := validNewName(c.NewName); code != "" {
		return code, res
	}
	f, code := w.openFolder(root, path)
	if code != "" {
		return code, res
	}
	defer f.close()
	if code := w.becomeOwner(f); code != "" {
		return code, res
	}
	if code := w.placeEntry(f, c.Names[0], f, c.NewName, c.Replace); code != "" {
		if code == filesExists {
			res.Name = c.NewName
		}
		return code, res
	}
	res.Entries = 1
	return "none", res
}

// placeEntry moves one entry within a file system with a rename. A name that is
// taken refuses, unless replace is set and both are files.
func (w *writer) placeEntry(src *folder, name string, dst *folder, newName string, replace bool) string {
	st, err := entryKind(src.fd, name)
	if err != nil {
		return refusalOfWrite(err)
	}
	if w.h.isMount(src.fd, name) || st.Mode&sFmt == syscall.S_IFDIR && w.h.holdsMount(src, name) {
		return filesIsMount
	}
	flags := uint(renameNoReplace)
	if replace {
		dt, derr := entryKind(dst.fd, newName)
		switch {
		case derr == nil && (dt.Mode&sFmt == syscall.S_IFDIR || st.Mode&sFmt == syscall.S_IFDIR):
			return filesIsDirectory // a folder is never replaced and never replaces
		case derr == nil:
			flags = 0
		case !errors.Is(derr, syscall.ENOENT):
			return refusalOfWrite(derr)
		}
	}
	if err := renameat2(src.fd, name, dst.fd, newName, flags); err != nil {
		return refusalOfWrite(err)
	}
	return ""
}

// holdsMount: something is mounted below the folder name of dir. A rename would
// take it along, into the trash too.
func (h *hostFiles) holdsMount(dir *folder, name string) bool {
	below := strings.TrimSuffix(dir.host, "/") + "/" + name + "/"
	for _, m := range h.mounts {
		if strings.HasPrefix(m.point, below) {
			return true
		}
	}
	return false
}

// isMount: the entry is the top of another mount.
func (h *hostFiles) isMount(dir int, name string) bool {
	st, err := statx(dir, name, atNoFollow)
	if err != nil {
		return !errors.Is(err, syscall.ENOENT) // what cannot be read is left alone
	}
	parent, err := statx(dir, "", atEmptyPath)
	return err == nil && st.MntID != parent.MntID
}

func (w *writer) countOnly(root, path string, c changeWork) (string, changeResult) {
	var res changeResult
	f, code := w.openFolderForRead(root, path)
	if code != "" {
		return code, res
	}
	defer f.close()
	// Counting needs no more rights than the change that follows. A folder of
	// root is counted too and refused by the change.
	if f.uid != 0 && f.gid != 0 {
		if code := w.becomeOwner(f); code != "" {
			return code, res
		}
	}
	t, code := w.countNames(f, c.Names)
	res.Entries, res.Skipped, res.Bytes = t.entries, t.skipped, t.bytes
	if code != "" {
		return code, res
	}
	return "none", res
}

// openFolderForRead is openFolder under the name of its use: counting changes
// nothing, so a folder of root may be counted.
func (w *writer) openFolderForRead(root, path string) (*folder, string) {
	f, code := w.openFolder(root, path)
	return f, code
}

func (w *writer) moveOrCopy(root, path string, c changeWork) (string, changeResult) {
	var res changeResult
	if len(c.Names) == 0 {
		return filesPathInvalid, res
	}
	src, code := w.openFolder(root, path)
	if code != "" {
		return code, res
	}
	defer src.close()
	dst, code := w.openFolder(c.DestRoot, c.DestPath)
	if code != "" {
		return code, res
	}
	defer dst.close()
	// A folder into itself or into what it holds.
	if root == c.DestRoot {
		for _, n := range c.Names {
			own := n
			if path != "" {
				own = path + "/" + n
			}
			if c.DestPath == own || strings.HasPrefix(c.DestPath, own+"/") {
				return filesInvalidTarget, res
			}
		}
	}
	// The same folder under a second mount is the same folder.
	from, err1 := statx(src.fd, "", atEmptyPath)
	to, err2 := statx(dst.fd, "", atEmptyPath)
	if err1 != nil || err2 != nil {
		return filesWriteFailed, res
	}
	if root == c.DestRoot && path == c.DestPath || sameEntry(from, to) {
		return filesInvalidTarget, res
	}
	if c.Action == actionMove && src.uid != dst.uid {
		return filesOwnerDiffers, res
	}
	// Nor does a second mount let a folder go into itself: no folder above the
	// target may be one of the selection.
	above, code := w.folderChain(c.DestRoot, c.DestPath)
	if code != "" {
		return code, res
	}
	if code := w.becomeOwner(dst); code != "" {
		return code, res
	}
	for _, n := range c.Names {
		st, err := entryKind(src.fd, n)
		if err != nil {
			return refusalOfWrite(err), res
		}
		if slices.ContainsFunc(above, func(a statxBuf) bool { return sameEntry(a, st) }) {
			return filesInvalidTarget, res
		}
	}
	// What is there already, and the counts.
	for _, n := range c.Names {
		dt, err := entryKind(dst.fd, n)
		switch {
		case err == nil && !c.Replace:
			res.Name = n
			return filesExists, res
		case err == nil:
			st, serr := entryKind(src.fd, n)
			if serr != nil {
				return refusalOfWrite(serr), res
			}
			if dt.Mode&sFmt == syscall.S_IFDIR || st.Mode&sFmt == syscall.S_IFDIR {
				return filesIsDirectory, res
			}
		case !errors.Is(err, syscall.ENOENT):
			return refusalOfWrite(err), res
		}
	}
	t, code := w.countNames(src, c.Names)
	if code != "" {
		return code, res
	}
	if t.entries+t.skipped > c.Expect {
		return filesChanged, res
	}
	if c.Action == actionMove {
		if t.mounts > 0 {
			return filesIsMount, res
		}
		if w.renames(src, dst) {
			return w.moveSameDevice(src, dst, c, t)
		}
		if t.skipped > 0 {
			return filesWouldLose, res // a copy would leave them behind
		}
	}
	if free, _ := fsFree(dst.fd); free < t.bytes+keepFree {
		return filesNoSpace, res
	}
	w.sweep(dst)
	cp := &copier{w: w, total: t.entries, seen: map[string]stamp{}, free: func() int64 { f, _ := fsFree(dst.fd); return f }}
	for _, n := range c.Names {
		if code := cp.entry(src.fd, n, dst.fd, n, src.mntID, c.Replace); code != "" {
			res = cp.result()
			return code, res
		}
	}
	res = cp.result()
	if c.Action == actionMove {
		// Copied: now remove the original, as one more step of the same operation,
		// and only what was copied and is still as it was.
		if cp.skipped > 0 {
			return filesWouldLose, res
		}
		if err := syncDirectory(dst.fd); err != nil {
			return refusalOfWrite(err), res
		}
		for _, n := range c.Names {
			rm := &remover{w: w, total: t.entries, here: src.mntID, only: cp.seen}
			if code := rm.entry(src.fd, n); code != "" {
				res.Skipped += rm.skipped
				return code, res
			}
			res.Skipped += rm.skipped
		}
	}
	return "none", res
}

func (w *writer) moveSameDevice(src, dst *folder, c changeWork, t tally) (string, changeResult) {
	var res changeResult
	for _, n := range c.Names {
		if w.cancelled() {
			return filesCancelled, res
		}
		if code := w.placeEntry(src, n, dst, n, c.Replace); code != "" {
			return code, res
		}
		res.Entries++
		w.progress(res.Entries, len(c.Names), 0)
	}
	res.Entries = t.entries
	res.Skipped = t.skipped
	res.Bytes = t.bytes
	return "none", res
}

// ---- copying --------------------------------------------------------------------

type copier struct {
	w       *writer
	total   int
	done    int
	skipped int
	bytes   int64
	since   int64 // bytes since the last check of the free space
	free    func() int64
	at      string           // the folder being copied, below the selection
	seen    map[string]stamp // what was copied, as it was
}

func (c *copier) result() changeResult {
	return changeResult{Entries: c.done, Skipped: c.skipped, Bytes: c.bytes}
}

func (c *copier) tick() { c.w.progress(c.done, c.total, c.bytes) }

// entry copies one entry of src to the name in dst; replace is allowed for the
// top level files only.
func (c *copier) entry(src int, name string, dst int, newName string, here uint64, replace bool) string {
	if c.w.cancelled() {
		return filesCancelled
	}
	// The limits hold during the copy too: what was counted can have grown.
	if c.done+c.skipped >= maxChangeEntries {
		return filesTooMany
	}
	st, err := entryKind(src, name)
	if err != nil {
		return refusalOfWrite(err)
	}
	if st.MntID != here {
		c.skipped++
		return ""
	}
	above := c.at
	c.at += "/" + name
	defer func() { c.at = above }()
	if c.seen != nil {
		c.seen[c.at] = stampOf(st)
	}
	switch st.Mode & sFmt {
	case syscall.S_IFREG:
		if code := c.file(src, name, dst, newName, st, replace); code != "" {
			return code
		}
	case syscall.S_IFDIR:
		if code := c.directory(src, name, dst, newName, st, here); code != "" {
			return code
		}
	default:
		c.skipped++
		return ""
	}
	c.done++
	c.tick()
	return ""
}

func modeOf(st statxBuf) uint32 {
	return uint32(st.Mode) & 0o777 // no set-user-id, set-group-id or sticky bit
}

func (c *copier) directory(src int, name string, dst int, newName string, st statxBuf, here uint64) string {
	if err := syscall.Mkdirat(dst, newName, 0o700); err != nil {
		return refusalOfWrite(err)
	}
	made, err := openat2(dst, newName, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, resolveStep|resolveNoXdev)
	if err != nil {
		return refusalOfWrite(err)
	}
	defer syscall.Close(made)
	from, err := openDirectory(src, name)
	if err != nil {
		return refusalOfWrite(err)
	}
	defer syscall.Close(from)
	names, err := readNames(from)
	if err != nil {
		return filesWriteFailed
	}
	for _, n := range names {
		if code := c.entry(from, n, made, n, here, false); code != "" {
			return code
		}
	}
	if err := syscall.Fchmod(made, modeOf(st)|0o700); err != nil && !errors.Is(err, syscall.EPERM) {
		return refusalOfWrite(err)
	}
	if modeOf(st)&0o700 != 0o700 {
		_ = syscall.Fchmod(made, modeOf(st))
	}
	setTimes(made, st.MtimeSec, st.MtimeNsec)
	if err := syscall.Fsync(made); err != nil {
		return refusalOfWrite(err)
	}
	return ""
}

func (c *copier) file(src int, name string, dst int, newName string, st statxBuf, replace bool) string {
	in, err := openat2(src, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, resolveStep|resolveNoXdev)
	if err != nil {
		return refusalOfWrite(err)
	}
	defer syscall.Close(in)
	if now, err := statx(in, "", atEmptyPath); err != nil || now.Mode&sFmt != syscall.S_IFREG {
		return filesChanged
	}
	tmp := tempPrefix + c.w.nonce()
	out, err := syscall.Openat(dst, tmp, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return refusalOfWrite(err)
	}
	cleanup := func() { _ = syscall.Close(out); _ = unlinkat(dst, tmp, 0) }
	buf := make([]byte, copyPiece)
	unflushed := 0
	for {
		if c.w.cancelled() {
			cleanup()
			return filesCancelled
		}
		n, rerr := syscall.Read(in, buf)
		if rerr != nil {
			if errors.Is(rerr, syscall.EINTR) || errors.Is(rerr, syscall.EAGAIN) {
				continue
			}
			cleanup()
			return filesWriteFailed
		}
		if n == 0 {
			break
		}
		for off := 0; off < n; {
			m, werr := syscall.Write(out, buf[off:n])
			if werr != nil {
				if errors.Is(werr, syscall.EINTR) {
					continue
				}
				cleanup()
				return refusalOfWrite(werr)
			}
			off += m
		}
		c.bytes += int64(n)
		c.since += int64(n)
		if c.bytes > maxChangeBytes {
			cleanup()
			return filesTooMany
		}
		if unflushed += n; unflushed >= flushEvery {
			unflushed = 0
			if err := dropWritten(in, out); err != nil {
				cleanup()
				return refusalOfWrite(err)
			}
			c.tick() // the caller throttles; a large file shows that it moves
		}
		if c.since >= freeCheckEvery {
			c.since = 0
			if c.free != nil && c.free() < keepFree/2 {
				cleanup()
				return filesNoSpace
			}
		}
	}
	if after, err := statx(in, "", atEmptyPath); err != nil || !stampOf(st).same(stampOf(after)) {
		cleanup()
		return filesChanged // written to while it was copied
	}
	if err := syscall.Fsync(out); err != nil {
		cleanup()
		return refusalOfWrite(err)
	}
	if err := syscall.Fchmod(out, modeOf(st)); err != nil {
		cleanup()
		return refusalOfWrite(err)
	}
	setTimes(out, st.MtimeSec, st.MtimeNsec)
	flags := uint(renameNoReplace)
	if replace {
		flags = 0
	}
	if err := renameat2(dst, tmp, dst, newName, flags); err != nil {
		cleanup()
		return refusalOfWrite(err)
	}
	_ = syscall.Close(out)
	return ""
}

// ---- removing -------------------------------------------------------------------

type remover struct {
	w       *writer
	total   int
	done    int
	skipped int
	bytes   int64
	here    uint64
	only    map[string]stamp // a move: nothing else may be removed
	at      string
}

// entry removes one entry; a directory is emptied first. A link is removed as
// a link, never followed. A foreign mount is left alone.
func (r *remover) entry(dir int, name string) string {
	if r.w.cancelled() {
		return filesCancelled
	}
	st, err := entryKind(dir, name)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return ""
		}
		return refusalOfWrite(err)
	}
	if st.MntID != r.here {
		r.skipped++
		return filesIsMount
	}
	above := r.at
	r.at += "/" + name
	defer func() { r.at = above }()
	if r.only != nil {
		was, copied := r.only[r.at]
		isDir := st.Mode&sFmt == syscall.S_IFDIR
		if !copied || isDir && (was.ino != st.Ino || was.major != st.DevMajor || was.minor != st.DevMinor) || !isDir && !was.same(stampOf(st)) {
			return filesChanged // new or written to since the copy: it stays
		}
	}
	if st.Mode&sFmt != syscall.S_IFDIR {
		if err := unlinkat(dir, name, 0); err != nil {
			return refusalOfWrite(err)
		}
		r.done++
		r.bytes += int64(st.Size)
		r.w.progress(r.done, r.total, r.bytes)
		return ""
	}
	sub, err := openDirectory(dir, name)
	if err != nil {
		return refusalOfWrite(err)
	}
	names, rerr := readNames(sub)
	if rerr != nil {
		syscall.Close(sub)
		return filesWriteFailed
	}
	for _, n := range names {
		if code := r.entry(sub, n); code != "" {
			syscall.Close(sub)
			return code
		}
	}
	syscall.Close(sub)
	if err := unlinkat(dir, name, atRemoveDir); err != nil {
		if errors.Is(err, syscall.ENOTEMPTY) {
			return filesChanged // something was added meanwhile
		}
		return refusalOfWrite(err)
	}
	r.done++
	r.w.progress(r.done, r.total, r.bytes)
	return ""
}

// ---- delete and the trash -------------------------------------------------------

// trashMeta is the record beside a trashed entry (A3.5).
type trashMeta struct {
	V       int    `json:"v"`
	Root    string `json:"root"`
	Dir     string `json:"dir"`
	Name    string `json:"name"`
	Time    int64  `json:"time"`
	Bytes   int64  `json:"bytes"`
	Entries int    `json:"entries"`
}

func (w *writer) remove(root, path string, c changeWork) (string, changeResult) {
	var res changeResult
	if len(c.Names) == 0 {
		return filesPathInvalid, res
	}
	f, code := w.openFolder(root, path)
	if code != "" {
		return code, res
	}
	defer f.close()
	// The top folder of the entry's place is where its trash is (A3.5).
	var top *folder
	if !c.Permanent && c.TrashPercent > 0 {
		top, _ = w.trashTop(root, path, f)
		if top != nil {
			defer top.close()
		}
	}
	if code := w.becomeOwner(f); code != "" {
		return code, res
	}
	t, code := w.countNames(f, c.Names)
	if code != "" {
		return code, res
	}
	if t.entries+t.skipped > c.Expect {
		return filesChanged, res
	}
	// Mount points are never removed, nor is a folder that holds one.
	if t.mounts > 0 {
		return filesIsMount, res
	}
	for _, n := range c.Names {
		if w.h.isMount(f.fd, n) {
			return filesIsMount, res
		}
	}
	if c.Permanent {
		return w.removeForGood(f, c.Names, t)
	}
	if c.TrashPercent == 0 {
		return filesNeedsPermanent, res // no trash: deleting for good is asked for
	}
	tr, code := w.trashFor(top, f, root, path, t, c.TrashPercent)
	if code != "" {
		return code, res
	}
	defer tr.close()
	now := w.now()
	for _, n := range c.Names {
		if w.cancelled() {
			return filesCancelled, res
		}
		st, err := entryKind(f.fd, n)
		if err != nil {
			return refusalOfWrite(err), res
		}
		var share tally
		if st.Mode&sFmt == syscall.S_IFDIR || st.Mode&sFmt == syscall.S_IFREG {
			if code := w.count(f.fd, n, f.mntID, &share); code != "" {
				return code, res
			}
		}
		if code := tr.put(f, n, trashMeta{V: 1, Root: root, Dir: path, Name: n, Time: now.Unix(), Bytes: share.bytes, Entries: share.entries}); code != "" {
			return code, res
		}
		res.Entries++
		w.progress(res.Entries, len(c.Names), 0)
	}
	res.Entries, res.Skipped, res.Bytes, res.Trashed = t.entries, t.skipped, t.bytes, true
	return "none", res
}

func (w *writer) removeForGood(f *folder, names []string, t tally) (string, changeResult) {
	var res changeResult
	rm := &remover{w: w, total: t.entries, here: f.mntID}
	for _, n := range names {
		if code := rm.entry(f.fd, n); code != "" {
			res.Entries, res.Skipped, res.Bytes = rm.done, rm.skipped, rm.bytes
			return code, res
		}
	}
	res.Entries, res.Skipped, res.Bytes = rm.done, rm.skipped, rm.bytes
	return "none", res
}

// trash is the folder .oarfish-trash of one top folder.
type trash struct {
	w  *writer
	fd int
}

func (t *trash) close() {
	if t.fd >= 0 {
		syscall.Close(t.fd)
		t.fd = -1
	}
}

// trashFor opens or makes the trash for entries of folder f. top is the top
// folder of the place (the home directory of the owner, or the top of a drive).
// The refusal files_needs_permanent says: this cannot go in the trash, ask for
// the second confirmation.
func (w *writer) trashFor(top, f *folder, root, path string, t tally, percent int) (*trash, string) {
	if top == nil || top.uid != f.uid || top.dev != f.dev {
		return nil, filesNeedsPermanent
	}
	if err := syscall.Mkdirat(top.fd, trashName, 0o700); err != nil && !errors.Is(err, syscall.EEXIST) {
		return nil, filesNeedsPermanent
	}
	fd, err := openat2(top.fd, trashName, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, resolveStep|resolveNoXdev)
	if err != nil {
		return nil, filesNeedsPermanent
	}
	st, err := statx(fd, "", atEmptyPath)
	if err != nil || int(st.UID) != f.uid || st.device() != f.dev {
		syscall.Close(fd)
		return nil, filesNeedsPermanent
	}
	free, total := fsFree(fd)
	limit := total / 100 * int64(percent)
	if t.bytes > limit {
		syscall.Close(fd)
		return nil, filesNeedsPermanent
	}
	tr := &trash{w: w, fd: fd}
	// Make room: the oldest entries go first, until the new ones fit under the
	// limit and the file system keeps its reserve free.
	items, used := tr.items()
	for _, it := range items {
		if used+t.bytes <= limit && free >= keepFree {
			break
		}
		if tr.purge(it.id) {
			used -= it.bytes
			free, _ = fsFree(fd)
		}
	}
	if used+t.bytes > limit {
		syscall.Close(fd)
		return nil, filesNeedsPermanent
	}
	return tr, ""
}

type trashItem struct {
	id    string
	bytes int64
}

// items lists the entries of the trash, oldest first, and their total size.
func (t *trash) items() ([]trashItem, int64) {
	names, err := readNames(t.fd)
	if err != nil {
		return nil, 0
	}
	slices.Sort(names)
	var out []trashItem
	var used int64
	for _, n := range names {
		if !validTrashID(n) {
			continue
		}
		it := trashItem{id: n}
		if m, ok := t.meta(n); ok {
			it.bytes = m.Bytes
		}
		used += it.bytes
		out = append(out, it)
	}
	return out, used
}

func validTrashID(id string) bool {
	if len(id) != 22 || id[13] != '-' {
		return false
	}
	for i, c := range id {
		if i == 13 {
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (t *trash) meta(id string) (trashMeta, bool) {
	dir, err := openat2(t.fd, id, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, resolveStep|resolveNoXdev)
	if err != nil {
		return trashMeta{}, false
	}
	defer syscall.Close(dir)
	// A pipe under this name must not hold the program.
	fd, err := openat2(dir, "meta", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, resolveStep|resolveNoXdev)
	if err != nil {
		return trashMeta{}, false
	}
	f := os.NewFile(uintptr(fd), "meta")
	defer f.Close()
	if st, err := statx(fd, "", atEmptyPath); err != nil || st.Mode&sFmt != syscall.S_IFREG {
		return trashMeta{}, false
	}
	var m trashMeta
	data, err := io.ReadAll(io.LimitReader(f, 4<<10))
	if err != nil || json.Unmarshal(data, &m) != nil || m.V != 1 {
		return trashMeta{}, false
	}
	return m, true
}

// purge removes one item of the trash for good.
func (t *trash) purge(id string) bool {
	st, err := statx(t.fd, id, atNoFollow)
	if err != nil {
		return false
	}
	rm := &remover{w: t.w, here: st.MntID}
	return rm.entry(t.fd, id) == ""
}

// put moves one entry into the trash: a folder named by the time and a random
// part holds the entry under the name "item" and the record "meta".
func (t *trash) put(from *folder, name string, m trashMeta) string {
	id := fmt.Sprintf("%013d-%08s", t.w.now().UnixMilli(), t.w.nonce())
	if !validTrashID(id) {
		return filesWriteFailed
	}
	if err := syscall.Mkdirat(t.fd, id, 0o700); err != nil {
		return filesNeedsPermanent
	}
	dir, err := openat2(t.fd, id, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, resolveStep|resolveNoXdev)
	if err != nil {
		_ = unlinkat(t.fd, id, atRemoveDir)
		return filesNeedsPermanent
	}
	defer syscall.Close(dir)
	data, _ := json.Marshal(m)
	mf, err := syscall.Openat(dir, "meta", syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		_ = unlinkat(t.fd, id, atRemoveDir)
		return filesNeedsPermanent
	}
	_, werr := syscall.Write(mf, data)
	_ = syscall.Close(mf)
	if werr != nil {
		_ = unlinkat(dir, "meta", 0)
		_ = unlinkat(t.fd, id, atRemoveDir)
		return refusalOfWrite(werr)
	}
	if err := renameat2(from.fd, name, dir, "item", renameNoReplace); err != nil {
		_ = unlinkat(dir, "meta", 0)
		_ = unlinkat(t.fd, id, atRemoveDir)
		if errors.Is(err, syscall.EXDEV) {
			return filesNeedsPermanent
		}
		return refusalOfWrite(err)
	}
	return ""
}

// ---- the ownerIdentity ----------------------------------------------------------------

// dropToOwner is the production ownerIdentity: no group but the owner's, the owner's
// user id, no capability, no new privileges, and the way back shut (A3.2).
type dropToOwner struct{}

func (dropToOwner) become(uid, gid int) error {
	if uid <= 0 || gid < 0 {
		return errors.New("not a user")
	}
	if err := syscall.Setgroups([]int{}); err != nil {
		return err
	}
	if err := syscall.Setgid(gid); err != nil {
		return err
	}
	if err := syscall.Setuid(uid); err != nil {
		return err
	}
	if _, _, e := syscall.AllThreadsSyscall(syscall.SYS_PRCTL, 38 /* PR_SET_NO_NEW_PRIVS */, 1, 0); e == syscall.ENOTSUP { // a test build with cgo
		if _, _, e = syscall.RawSyscall(syscall.SYS_PRCTL, 38, 1, 0); e != 0 {
			return e
		}
	} else if e != 0 {
		return e
	}
	return verifyUnprivileged(uid, gid)
}

// verifyUnprivileged checks the state after the change: the ids are the owner's,
// no capability is held, and root cannot be had again.
func verifyUnprivileged(uid, gid int) error {
	if syscall.Getuid() != uid || syscall.Geteuid() != uid || syscall.Getgid() != gid || syscall.Getegid() != gid {
		return errors.New("ids differ")
	}
	var hdr = struct {
		version uint32
		pid     int32
	}{version: 0x20080522}
	var data [2]struct{ effective, permitted, inheritable uint32 }
	if _, _, e := syscall.RawSyscall(syscall.SYS_CAPGET, uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(&data[0])), 0); e != 0 {
		return e
	}
	for _, d := range data {
		if d.effective != 0 || d.permitted != 0 {
			return errors.New("capabilities held")
		}
	}
	if syscall.Setuid(0) == nil {
		return errors.New("root again")
	}
	if g, err := syscall.Getgroups(); err != nil || len(g) != 0 {
		return errors.New("groups")
	}
	return nil
}

// ---- the request of a write ------------------------------------------------------

// filesWriteRequest runs one writing operation of a request and returns the
// code for the result file. The stream carries a header, progress frames and
// an end frame with the counts; a stream that breaks cancels the work.
func filesWriteRequest(req request, open func() (io.WriteCloser, error)) string {
	out, err := open()
	if err != nil {
		return filesClientGone
	}
	defer out.Close()
	refuse := func(code string) string {
		if writeJSONFrame(out, frameHeader, streamHeader{V: 1, CorrelationID: req.CorrelationID, Op: req.Op, Code: code}) != nil {
			return filesClientGone
		}
		return code
	}
	action, ok := filesWriteActions[req.Op]
	if !ok || req.Change == nil || req.Change.Action != "" {
		return refuse(filesPathInvalid)
	}
	c := *req.Change
	c.Action = action
	// An upload answers its header only after its checks.
	header := func(code string) bool {
		return writeJSONFrame(out, frameHeader, streamHeader{V: 1, CorrelationID: req.CorrelationID, Op: req.Op, Code: code}) == nil
	}
	takesBody := action == actionUpload || action == actionSave
	answered := !takesBody
	if answered && !header("success") {
		return filesClientGone
	}
	h := productionFiles().(*hostFiles)
	h.shares = req.Shares
	w := newWriter(h, dropToOwner{})
	gone := false
	var last time.Time
	w.progress = func(done, total int, bytes int64) {
		if now := time.Now(); now.Sub(last) < 250*time.Millisecond {
			return
		} else {
			last = now
		}
		if writeJSONFrame(out, frameProgress, streamProgress{Done: done, Total: total, Bytes: bytes}) != nil {
			gone = true
		}
	}
	var looked time.Time
	w.cancelled = func() bool {
		// The service ends a change by closing its side of the socket; look at it
		// now and then, so that a copy of one large file stops too.
		if st, ok := out.(stream); ok && !gone && time.Since(looked) > 100*time.Millisecond {
			looked = time.Now()
			var b [1]byte
			if n, _, err := syscall.Recvfrom(int(st), b[:], syscall.MSG_PEEK|syscall.MSG_DONTWAIT); n == 0 && err == nil {
				gone = true
			}
		}
		return gone
	}
	w.items = func(chunk []trashEntry) {
		if writeJSONFrame(out, frameData, chunk) != nil {
			gone = true
		}
	}
	if takesBody {
		in, ok := out.(io.Reader)
		if !ok {
			return refuse(filesWriteFailed)
		}
		w.body = in
		w.ready = func() bool { answered = true; return header("success") }
		w.cancelled = func() bool { return gone } // the end of the input is not an end of the work
	}
	code, res := w.change(req.Root, req.Path, c)
	if !answered {
		return refuse(code)
	}
	if gone {
		return filesClientGone
	}
	end := streamEnd{Code: code, Entries: res.Entries, Skipped: res.Skipped, Bytes: res.Bytes, Trashed: res.Trashed,
		Elsewhere: res.Elsewhere, Name: res.Name}
	if code == "none" {
		end.Code = "success"
	}
	if writeJSONFrame(out, frameEnd, end) != nil {
		return filesClientGone
	}
	return code
}
