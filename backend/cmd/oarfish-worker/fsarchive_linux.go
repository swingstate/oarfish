//go:build linux

package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Pack and unpack (A3.14), with the standard library only. An archive is made
// under a temporary name. It is unpacked into a new folder under a temporary
// name, never into an existing one. Links, special files, hidden entries,
// secret names and names that leave the folder are left out and counted.

const (
	maxRatio = 100
	// ratioFloor: a small archive may always hold this much.
	ratioFloor   = 16 << 20
	filesBomb    = "files_archive_bomb"
	filesArchive = "files_archive_invalid"
)

// archiveKind is the format of a name, and the name without its ending.
func archiveKind(name string) (kind, stem string) {
	lower := strings.ToLower(name)
	for _, e := range []struct{ end, kind string }{{".tar.gz", "tgz"}, {".tgz", "tgz"}, {".tar", "tar"}, {".zip", "zip"}} {
		if strings.HasSuffix(lower, e.end) && len(name) > len(e.end) {
			return e.kind, name[:len(name)-len(e.end)]
		}
	}
	return "", ""
}

// flushed writes to a file and keeps the page cache small (MemoryMax=).
type flushed struct {
	w        *writer
	f        *os.File
	since    int
	bytes    int64
	nextFree int64
}

func (o *flushed) Write(p []byte) (int, error) {
	if o.w.cancelled() {
		return 0, errCancelled
	}
	n, err := o.f.Write(p)
	o.bytes += int64(n)
	if o.since += n; err == nil && o.since >= flushEvery {
		o.since = 0
		err = dropWritten(-1, int(o.f.Fd()))
	}
	if err == nil && o.bytes >= o.nextFree {
		o.nextFree = o.bytes + freeCheckEvery
		if free, _ := fsFree(int(o.f.Fd())); free < keepFree/2 {
			err = syscall.ENOSPC
		}
	}
	return n, err
}

var errCancelled = errors.New("cancelled")

func refusalOfArchive(err error) string {
	var errno syscall.Errno
	switch {
	case errors.Is(err, errCancelled):
		return filesCancelled
	case errors.As(err, &errno):
		return refusalOfWrite(err)
	}
	return filesArchive
}

// packer adds entries to one archive.
type packer struct {
	w                    *writer
	zip                  *zip.Writer
	tar                  *tar.Writer
	done, skipped, total int
	bytes                int64
}

func (p *packer) entry(dir int, name, inside string, here uint64) string {
	if p.w.cancelled() {
		return filesCancelled
	}
	if hiddenName(name) || secretName(name) || !validElement(name) {
		p.skipped++
		return ""
	}
	st, err := entryKind(dir, name)
	if err != nil {
		return refusalOfWrite(err)
	}
	kind := st.Mode & sFmt
	if st.MntID != here || kind != syscall.S_IFDIR && kind != syscall.S_IFREG {
		p.skipped++
		return ""
	}
	when := time.Unix(st.MtimeSec, 0)
	mode := int64(0o644)
	if kind == syscall.S_IFDIR || st.Mode&0o111 != 0 {
		mode = 0o755
	}
	if kind == syscall.S_IFDIR {
		sub, err := openDirectory(dir, name)
		if err != nil {
			return refusalOfWrite(err)
		}
		defer syscall.Close(sub)
		if p.zip != nil {
			_, err = p.zip.CreateHeader(&zip.FileHeader{Name: inside + "/", Modified: when})
		} else {
			err = p.tar.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: inside + "/", Mode: mode, ModTime: when})
		}
		if err != nil {
			return refusalOfArchive(err)
		}
		p.done++
		names, err := readNames(sub)
		if err != nil {
			return filesWriteFailed
		}
		for _, n := range names {
			if code := p.entry(sub, n, inside+"/"+n, here); code != "" {
				return code
			}
		}
		return ""
	}
	fd, err := openat2(dir, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, resolveStep|resolveNoXdev)
	if err != nil {
		return refusalOfWrite(err)
	}
	in := os.NewFile(uintptr(fd), name)
	defer in.Close()
	if now, err := statx(fd, "", atEmptyPath); err != nil || now.Mode&sFmt != syscall.S_IFREG || now.Size != st.Size {
		return filesChanged
	}
	var out io.Writer
	if p.zip != nil {
		h := &zip.FileHeader{Name: inside, Method: zip.Deflate, Modified: when}
		h.SetMode(os.FileMode(mode))
		out, err = p.zip.CreateHeader(h)
	} else {
		out, err = p.tar, p.tar.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: inside, Size: int64(st.Size), Mode: mode, ModTime: when})
	}
	if err != nil {
		return refusalOfArchive(err)
	}
	n, err := io.CopyN(out, in, int64(st.Size))
	p.bytes += n
	const dontNeed = 4
	_, _, _ = syscall.Syscall6(syscall.SYS_FADVISE64, uintptr(fd), 0, 0, dontNeed, 0, 0)
	if errors.Is(err, io.EOF) {
		return filesChanged // shorter than it was
	}
	if err != nil {
		return refusalOfArchive(err)
	}
	p.done++
	p.w.progress(p.done, p.total, p.bytes)
	return ""
}

func (w *writer) pack(rootID, rel string, c changeWork) (string, changeResult) {
	var res changeResult
	kind, _ := archiveKind(c.Name)
	if code := validNewName(c.Name); code != "" {
		return code, res
	}
	if len(c.Names) == 0 || kind == "" {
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
	if _, err := entryKind(f.fd, c.Name); err == nil {
		res.Name = c.Name
		return filesExists, res
	}
	t, code := w.countNames(f, c.Names)
	if code != "" {
		return code, res
	}
	if t.entries+t.skipped > c.Expect {
		return filesChanged, res
	}
	if free, _ := fsFree(f.fd); free < t.bytes+keepFree {
		return filesNoSpace, res
	}
	w.sweep(f)
	tmp := tempPrefix + w.nonce()
	fd, err := syscall.Openat(f.fd, tmp, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return refusalOfWrite(err), res
	}
	out := &flushed{w: w, f: os.NewFile(uintptr(fd), tmp)}
	kept := false
	defer func() {
		_ = out.f.Close()
		if !kept {
			_ = unlinkat(f.fd, tmp, 0)
		}
	}()
	p := &packer{w: w, total: t.entries}
	var gz *gzip.Writer
	switch kind {
	case "zip":
		p.zip = zip.NewWriter(out)
	case "tgz":
		gz = gzip.NewWriter(out)
		p.tar = tar.NewWriter(gz)
	default:
		p.tar = tar.NewWriter(out)
	}
	for _, n := range c.Names {
		if code := p.entry(f.fd, n, n, f.mntID); code != "" {
			return code, res
		}
	}
	if p.zip != nil {
		err = p.zip.Close()
	} else if err = p.tar.Close(); err == nil && gz != nil {
		err = gz.Close()
	}
	if err == nil {
		err = out.f.Sync()
	}
	if err == nil {
		err = out.f.Chmod(0o644)
	}
	if err == nil {
		err = renameat2(f.fd, tmp, f.fd, c.Name, renameNoReplace)
	}
	if err != nil {
		return refusalOfArchive(err), res
	}
	kept = true
	res.Entries, res.Skipped, res.Bytes = p.done, p.skipped, p.bytes
	return "none", res
}

// unpacker writes the entries of one archive below the folder top.
type unpacker struct {
	w             *writer
	top           int
	entries, seen int
	skipped       int
	bytes, max    int64
}

// parts is the path of an entry of an archive, or false for one that is left out.
func parts(name string) ([]string, bool) {
	el := strings.Split(strings.TrimSuffix(strings.TrimPrefix(name, "./"), "/"), "/")
	if len(el) > maxElements {
		return nil, false
	}
	for _, e := range el {
		if validNewName(e) != "" {
			return nil, false
		}
	}
	return el, true
}

// folderFor opens the folders of el below the top, making what is missing.
func (u *unpacker) folderFor(el []string) (int, string) {
	at, err := syscall.Dup(u.top)
	if err != nil {
		return -1, filesWriteFailed
	}
	for _, e := range el {
		err := syscall.Mkdirat(at, e, 0o755)
		if err == nil {
			u.entries++
		} else if !errors.Is(err, syscall.EEXIST) {
			syscall.Close(at)
			return -1, refusalOfWrite(err)
		}
		next, err := openDirectory(at, e)
		syscall.Close(at)
		if err != nil {
			return -1, filesArchive // a file stands where a folder is needed
		}
		at = next
		_ = syscall.Fchmod(at, 0o755)
	}
	return at, ""
}

// add writes one entry; content is nil for a folder.
func (u *unpacker) add(name string, isDir, runs bool, when time.Time, content func() (io.ReadCloser, error)) string {
	if u.w.cancelled() {
		return filesCancelled
	}
	// Every entry counts, the left out ones too: an archive cannot go on for ever.
	if u.seen++; u.seen > maxChangeEntries || u.entries >= maxChangeEntries {
		return filesTooMany
	}
	el, ok := parts(name)
	if !ok {
		u.skipped++
		return ""
	}
	folder := el
	if !isDir {
		folder = el[:len(el)-1]
	}
	dir, code := u.folderFor(folder)
	if code != "" {
		return code
	}
	defer syscall.Close(dir)
	if isDir {
		return ""
	}
	fd, err := syscall.Openat(dir, el[len(el)-1], syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if errors.Is(err, syscall.EEXIST) {
		u.skipped++ // the same name twice in the archive
		return ""
	}
	if err != nil {
		return refusalOfWrite(err)
	}
	out := &flushed{w: u.w, f: os.NewFile(uintptr(fd), name)}
	defer out.f.Close()
	in, err := content()
	if err != nil {
		return refusalOfArchive(err)
	}
	defer in.Close()
	n, err := io.Copy(out, io.LimitReader(in, u.max-u.bytes+1))
	if u.bytes += n; u.bytes > u.max {
		return filesBomb
	}
	if err != nil {
		return refusalOfArchive(err)
	}
	mode := uint32(0o644)
	if runs {
		mode = 0o755
	}
	if err := syscall.Fchmod(fd, mode); err != nil {
		return refusalOfWrite(err)
	}
	if !when.IsZero() {
		setTimes(fd, when.Unix(), 0)
	}
	if err := out.f.Sync(); err != nil {
		return refusalOfWrite(err)
	}
	u.entries++
	u.w.progress(u.entries, 0, u.bytes)
	return ""
}

func (u *unpacker) read(kind string, in *os.File, size int64) string {
	if kind == "zip" {
		z, err := zip.NewReader(in, size)
		if err != nil {
			return filesArchive
		}
		for _, e := range z.File {
			m := e.Mode()
			if !m.IsRegular() && !m.IsDir() {
				u.skipped++
				continue
			}
			if code := u.add(e.Name, m.IsDir(), m&0o111 != 0, e.Modified, e.Open); code != "" {
				return code
			}
		}
		return ""
	}
	var from io.Reader = in
	if kind == "tgz" {
		gz, err := gzip.NewReader(in)
		if err != nil {
			return filesArchive
		}
		from = gz
	}
	// Left out entries are read too: all that comes out of a packed stream counts.
	limited := &io.LimitedReader{R: from, N: u.max + 64<<20}
	t := tar.NewReader(limited)
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) && limited.N > 0 {
			return ""
		}
		if limited.N <= 0 {
			return filesBomb
		}
		if err != nil {
			return filesArchive
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			u.skipped++
			continue
		}
		if code := u.add(h.Name, h.Typeflag == tar.TypeDir, h.Mode&0o111 != 0, h.ModTime, func() (io.ReadCloser, error) { return io.NopCloser(t), nil }); code != "" {
			if limited.N <= 0 {
				return filesBomb
			}
			return code
		}
	}
}

// freeName is name, or name with a number, that nothing has yet.
func freeName(dir int, name string) (string, bool) {
	for i := 1; i <= 100; i++ {
		at := name
		if i > 1 {
			at = name + " (" + strconv.Itoa(i) + ")"
		}
		if _, err := entryKind(dir, at); errors.Is(err, syscall.ENOENT) {
			return at, true
		}
	}
	return "", false
}

func (w *writer) unpack(rootID, rel string, c changeWork) (string, changeResult) {
	var res changeResult
	if len(c.Names) != 1 {
		return filesPathInvalid, res
	}
	kind, stem := archiveKind(c.Names[0])
	if kind == "" || validNewName(stem) != "" {
		return filesArchive, res
	}
	f, code := w.openFolder(rootID, rel)
	if code != "" {
		return code, res
	}
	defer f.close()
	if code := w.becomeOwner(f); code != "" {
		return code, res
	}
	fd, err := openat2(f.fd, c.Names[0], syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, resolveStep|resolveNoXdev)
	if err != nil {
		return refusalOfWrite(err), res
	}
	in := os.NewFile(uintptr(fd), c.Names[0])
	defer in.Close()
	st, err := statx(fd, "", atEmptyPath)
	if err != nil || st.Mode&sFmt != syscall.S_IFREG {
		return filesArchive, res
	}
	w.sweep(f)
	tmp := tempPrefix + w.nonce()
	if err := syscall.Mkdirat(f.fd, tmp, 0o700); err != nil {
		return refusalOfWrite(err), res
	}
	kept := false
	defer func() {
		if !kept {
			// What was half unpacked goes, whether it was stopped or not.
			clean := *w
			clean.cancelled = func() bool { return false }
			clean.progress = func(int, int, int64) {}
			_ = (&remover{w: &clean, here: f.mntID}).entry(f.fd, tmp)
		}
	}()
	top, err := openDirectory(f.fd, tmp)
	if err != nil {
		return refusalOfWrite(err), res
	}
	defer syscall.Close(top)
	free, _ := fsFree(f.fd)
	max := min(int64(maxChangeBytes), int64(st.Size)*maxRatio+ratioFloor, max(free-keepFree, 0))
	u := &unpacker{w: w, top: top, max: max}
	if code := u.read(kind, in, int64(st.Size)); code != "" {
		if code == filesBomb && max == free-keepFree {
			code = filesNoSpace
		}
		return code, res
	}
	if err := syscall.Fchmod(top, 0o755); err != nil {
		return refusalOfWrite(err), res
	}
	name, ok := freeName(f.fd, stem)
	if !ok {
		return filesExists, res
	}
	if err := renameat2(f.fd, tmp, f.fd, name, renameNoReplace); err != nil {
		return refusalOfWrite(err), res
	}
	kept = true
	res.Entries, res.Skipped, res.Bytes = u.entries, u.skipped, u.bytes
	return "none", res
}
