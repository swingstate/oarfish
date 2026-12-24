//go:build linux

package main

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// The walk of ADR 0017 F-3: one name per step, each step one openat2 call
// relative to the descriptor of the step before. The kernel refuses "..", a
// link, a magic link and a mount atomically. The standard library has no
// wrapper for openat2 and statx, so both are called by number.

const (
	sysOpenat2 = 437 // the same on every architecture

	resolveNoXdev       = 0x01
	resolveNoMagiclinks = 0x02
	resolveNoSymlinks   = 0x04
	resolveBeneath      = 0x08

	oPath = 0x200000

	atEmptyPath   = 0x1000
	atNoFollow    = 0x100
	atNoAutomount = 0x800
	// atStatxDontSync: what the kernel has at hand, without asking a server.
	atStatxDontSync = 0x4000

	statxBasic = 0x7ff
	statxMntID = 0x1000

	// openAgain bounds the repeats of an openat2 call that the kernel gave up
	// with EAGAIN because something was renamed meanwhile.
	openAgain = 8

	// closeWaitSeconds bounds the wait for the service at the end of a stream.
	closeWaitSeconds = 5
)

// openHow is struct open_how.
type openHow struct{ flags, mode, resolve uint64 }

func openat2(dir int, name string, flags, resolve uint64) (int, error) {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return -1, err
	}
	how := openHow{flags: flags | syscall.O_CLOEXEC, resolve: resolve}
	for i := 0; ; i++ {
		fd, _, e := syscall.Syscall6(sysOpenat2, uintptr(dir), uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&how)), unsafe.Sizeof(how), 0, 0)
		switch {
		case e == 0:
			return int(fd), nil
		case (e == syscall.EAGAIN || e == syscall.EINTR) && i < openAgain:
			continue
		}
		return -1, e
	}
}

// statxBuf is the part of struct statx that is read (256 bytes).
type statxBuf struct {
	Mask      uint32
	_         uint32
	_         uint64
	Nlink     uint32
	UID       uint32
	GID       uint32
	Mode      uint16
	_         uint16
	Ino       uint64
	Size      uint64
	_         uint64
	_         uint64
	_         [32]byte // atime, btime
	CtimeSec  int64
	CtimeNsec uint32
	_         int32
	MtimeSec  int64
	MtimeNsec uint32
	_         int32
	_         uint32
	_         uint32
	DevMajor  uint32
	DevMinor  uint32
	MntID     uint64
	_         [104]byte
}

func statx(dir int, name string, flags int) (statxBuf, error) {
	var st statxBuf
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return st, err
	}
	_, _, e := syscall.Syscall6(sysStatx, uintptr(dir), uintptr(unsafe.Pointer(p)), uintptr(flags|atNoAutomount), statxBasic|statxMntID, uintptr(unsafe.Pointer(&st)), 0)
	if e != 0 {
		return st, e
	}
	if st.Mask&statxMntID == 0 {
		return st, syscall.ENOSYS // no mount rule without the mount
	}
	return st, nil
}

type device struct{ major, minor uint32 }

func (s statxBuf) device() device { return device{s.DevMajor, s.DevMinor} }

// diskTypes are the file systems of drives (F-2 layer 3). fuseblk is how a
// drive with NTFS appears where the driver runs outside the kernel.
// shareTypes are the file systems of a network share (ADR 0020).
var shareTypes = []string{"cifs", "smb3", "nfs4"}

var diskTypes = []string{"ext4", "ext3", "ext2", "vfat", "exfat", "btrfs", "xfs", "f2fs", "ntfs", "ntfs3", "fuseblk"}

type mountEntry struct {
	dev    device
	root   string
	fstype string
	point  string
}

// parseMounts reads mountinfo into a table by mount id. A line that is not
// of the form is left out, so its mount is not entered.
func parseMounts(r io.Reader) (map[uint64]mountEntry, error) {
	out := map[uint64]mountEntry{}
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 256<<10)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		dash := slices.Index(f, "-")
		if dash < 6 || dash+1 >= len(f) {
			continue
		}
		id, err := strconv.ParseUint(f[0], 10, 64)
		major, minor, ok := strings.Cut(f[2], ":")
		ma, err1 := strconv.ParseUint(major, 10, 32)
		mi, err2 := strconv.ParseUint(minor, 10, 32)
		if err != nil || !ok || err1 != nil || err2 != nil {
			continue
		}
		out[id] = mountEntry{dev: device{uint32(ma), uint32(mi)}, root: f[3], fstype: f[dash+1], point: f[4]}
	}
	return out, sc.Err()
}

// hostFiles is the fileSource of the device.
type hostFiles struct {
	mountinfo string
	// absent is a file that the sandbox must not show. Where it is there, the
	// worker sees the whole system and refuses to read (ADR 0017 A2).
	absent string
	// system are files on the partitions of the system: a drive below a root
	// is never one of their devices.
	system []string
	// mounted: a root must be a mount of its own, as the sandbox makes it. A
	// folder that is none is the empty place of a root the device lacks.
	mounted bool
	// shares are the mounted network shares, as the broker names them. A
	// share of that name at /mnt may be entered (ADR 0020).
	shares []string

	mounts    map[uint64]mountEntry
	mountsErr error
}

func (h *hostFiles) mount(id uint64) (mountEntry, bool) {
	if h.mounts == nil && h.mountsErr == nil {
		f, err := os.Open(h.mountinfo)
		if err != nil {
			h.mountsErr = err
			return mountEntry{}, false
		}
		defer f.Close()
		h.mounts, h.mountsErr = parseMounts(f)
	}
	m, ok := h.mounts[id]
	return m, ok && h.mountsErr == nil
}

func (h *hostFiles) systemDevice(d device) bool {
	for _, p := range h.system {
		st, err := statx(-100, p, 0)
		if err != nil || st.device() == d {
			return true // unknown counts as the system
		}
	}
	return false
}

// mayEnter is the mount rule (F-2 layer 3): a disk file system, shown whole,
// that is not a partition of the system.
func (h *hostFiles) mayEnter(st statxBuf) bool {
	m, ok := h.mount(st.MntID)
	return ok && m.root == "/" && (slices.Contains(diskTypes, m.fstype) && !h.systemDevice(st.device()) || h.isShare(m))
}

// isShare: the file system of a share, at the place of a share the broker
// named. A network file system anywhere else stays closed.
func (h *hostFiles) isShare(m mountEntry) bool {
	name, ok := strings.CutPrefix(m.point, "/mnt/")
	return ok && slices.Contains(shareTypes, m.fstype) && slices.Contains(h.shares, name)
}

// rootAllowed: the root itself is the place of its name on a partition of the
// system, or a drive. A folder of the system bound over it is neither.
func (h *hostFiles) rootAllowed(root fileRoot, st statxBuf) bool {
	if h.mayEnter(st) {
		return true
	}
	m, ok := h.mount(st.MntID)
	if !ok || !h.systemDevice(st.device()) {
		return false
	}
	return m.root == "/" && !h.mounted || strings.TrimPrefix(path.Base(m.root), "@") == path.Base(root.path)
}

// openRoot opens the root as a directory without following a link.
func (h *hostFiles) openRoot(root fileRoot) (int, statxBuf, string) {
	var st statxBuf
	if blockedPlace(root.path) {
		return -1, st, filesBlocked
	}
	if _, err := os.Lstat(h.absent); !errors.Is(err, os.ErrNotExist) {
		return -1, st, filesReadFailed
	}
	fd, err := openat2(-100, root.path, oPath|syscall.O_DIRECTORY, resolveNoSymlinks|resolveNoMagiclinks)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
			return -1, st, filesRootMissing
		}
		return -1, st, filesReadFailed
	}
	st, err = statx(fd, "", atEmptyPath)
	if err == nil && h.mounted {
		var top statxBuf
		if top, err = statx(-100, "/", 0); err == nil && top.MntID == st.MntID {
			syscall.Close(fd)
			return -1, st, filesRootMissing
		}
	}
	if err != nil || !h.rootAllowed(root, st) {
		syscall.Close(fd)
		if err != nil {
			return -1, st, filesReadFailed
		}
		return -1, st, filesRootMissing
	}
	return fd, st, ""
}

func (h *hostFiles) Exists(root fileRoot) bool {
	fd, _, code := h.openRoot(root)
	if code != "" {
		return false
	}
	syscall.Close(fd)
	return true
}

// refusalOf maps an error of a step.
func refusalOf(err error, wantDir bool) string {
	switch {
	case errors.Is(err, syscall.ENOENT):
		return filesNotFound
	case errors.Is(err, syscall.EXDEV):
		return filesBlocked
	case errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ENXIO), errors.Is(err, syscall.EISDIR):
		if wantDir {
			return filesNotADirectory
		}
		return filesNotAFile
	}
	return filesReadFailed
}

const resolveStep = resolveBeneath | resolveNoSymlinks | resolveNoMagiclinks

// enter opens the directory name below dir. A mount is entered only when the
// mount rule allows it.
func (h *hostFiles) enter(dir int, name string) (int, string) {
	fd, err := openat2(dir, name, oPath|syscall.O_DIRECTORY, resolveStep|resolveNoXdev)
	if err == nil {
		return fd, ""
	}
	if !errors.Is(err, syscall.EXDEV) {
		return -1, refusalOf(err, true)
	}
	if fd, err = openat2(dir, name, oPath|syscall.O_DIRECTORY, resolveStep); err != nil {
		return -1, refusalOf(err, true)
	}
	if st, err := statx(fd, "", atEmptyPath); err != nil || !h.mayEnter(st) {
		syscall.Close(fd)
		return -1, filesBlocked
	}
	return fd, ""
}

// walk opens the directory that elements name below the root.
func (h *hostFiles) walk(root fileRoot, elements []string) (int, string) {
	fd, _, code := h.openRoot(root)
	if code != "" {
		return -1, code
	}
	for _, name := range elements {
		// checkPath looked at the names already; the walk does not depend on it.
		if !validElement(name) || secretName(name) {
			syscall.Close(fd)
			return -1, filesBlocked
		}
		next, code := h.enter(fd, name)
		syscall.Close(fd)
		if code != "" {
			return -1, code
		}
		fd = next
	}
	return fd, ""
}

func (h *hostFiles) Page(root fileRoot, elements []string, p *page) ([]fileEntry, string) {
	at, code := h.walk(root, elements)
	if code != "" {
		return nil, code
	}
	defer syscall.Close(at)
	here, err := statx(at, "", atEmptyPath)
	if err != nil {
		return nil, filesReadFailed
	}
	fd, err := openat2(at, ".", syscall.O_RDONLY|syscall.O_DIRECTORY, resolveStep|resolveNoXdev)
	if err != nil {
		return nil, refusalOf(err, true)
	}
	d := os.NewFile(uintptr(fd), "directory")
	defer d.Close()
	for {
		names, err := d.Readdirnames(256)
		for _, n := range names {
			if !p.add(n) {
				return nil, filesDirectoryTooLarge
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, filesReadFailed
		}
	}
	entries := make([]fileEntry, 0, len(p.names))
	for _, n := range p.names {
		// A share is not asked for its attributes: a server that stopped
		// answering would hold up the whole list.
		flags := atNoFollow
		if slices.Contains(h.shares, n) {
			flags |= atStatxDontSync
		}
		st, err := statx(at, n, flags)
		if errors.Is(err, syscall.ENOENT) {
			continue // removed meanwhile
		}
		if err != nil {
			entries = append(entries, fileEntry{Name: n, Kind: "other"})
			continue
		}
		e := fileEntry{Name: n, Kind: "other", MTime: st.MtimeSec}
		foreign := st.MntID != here.MntID
		switch st.Mode & syscall.S_IFMT {
		case syscall.S_IFREG:
			if !foreign {
				e.Kind, e.Size = "file", int64(st.Size)
			}
		case syscall.S_IFDIR:
			if !foreign || h.mayEnter(st) {
				e.Kind = "directory"
			}
		case syscall.S_IFLNK:
			e.Kind = "link"
		}
		entries = append(entries, e)
	}
	return entries, ""
}

type hostFile struct {
	*os.File
	size, sec int64
	nsec      uint32
}

func (f *hostFile) Changed() bool {
	st, err := statx(int(f.Fd()), "", atEmptyPath)
	return err != nil || int64(st.Size) != f.size || st.MtimeSec != f.sec || st.MtimeNsec != f.nsec
}

// Open opens a regular file. The kind is read first, so that a device node, a
// socket or a FIFO is not opened; what was opened is checked again, because
// the name may stand for something else by then.
func (h *hostFiles) Open(root fileRoot, elements []string) (openedFile, int64, string) {
	if len(elements) == 0 {
		return nil, 0, filesNotAFile
	}
	last := elements[len(elements)-1]
	if secretName(last) || !validElement(last) {
		return nil, 0, filesBlocked
	}
	dir, code := h.walk(root, elements[:len(elements)-1])
	if code != "" {
		return nil, 0, code
	}
	defer syscall.Close(dir)
	st, err := statx(dir, last, atNoFollow)
	if err != nil {
		return nil, 0, refusalOf(err, false)
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return nil, 0, filesNotAFile
	}
	fd, err := openat2(dir, last, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, resolveStep|resolveNoXdev)
	if err != nil {
		return nil, 0, refusalOf(err, false)
	}
	st, err = statx(fd, "", atEmptyPath)
	if err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		syscall.Close(fd)
		return nil, 0, filesNotAFile
	}
	return &hostFile{File: os.NewFile(uintptr(fd), "file"), size: int64(st.Size), sec: st.MtimeSec, nsec: st.MtimeNsec}, int64(st.Size), ""
}

func (h *hostFiles) allowShares(names []string) { h.shares = names }

// productionFiles is the file system inside the sandbox of the class.
func productionFiles() fileSource {
	return &hostFiles{mountinfo: "/proc/self/mountinfo", absent: "/etc/passwd",
		system: []string{stateDir + "/" + resultsOut, "/opt/oarfish/components/active/oarfish-worker"}, mounted: true}
}

// inheritedStream is the socket that systemd connected and handed over
// (OpenFile= of the unit): descriptor 3, the first one after the standard
// three. The program reads no environment, so it asks the descriptor itself:
// anything that is no stream socket is refused.
func inheritedStream() (io.WriteCloser, error) {
	const fd = 3
	if t, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE); err != nil || t != syscall.SOCK_STREAM {
		return nil, errNoStream
	}
	syscall.CloseOnExec(fd)
	return stream(fd), nil
}

// stream is the connected socket. Its end is a handshake: the worker says that
// nothing follows and stays until the service has closed its side. The service
// compares the peer with the main process of the unit, and a worker that is
// done with a small file would be gone before it could.
type stream int

func (s stream) Write(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		m, err := syscall.Write(int(s), p[n:])
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return n, err
		}
		n += m
	}
	return n, nil
}

// Read takes the content of an upload; the end of the input is io.EOF.
func (s stream) Read(p []byte) (int, error) {
	for {
		n, err := syscall.Read(int(s), p)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, io.EOF
		}
		return n, nil
	}
}

func (s stream) Close() error {
	fd := int(s)
	if syscall.Shutdown(fd, syscall.SHUT_WR) == nil &&
		syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: closeWaitSeconds}) == nil {
		var b [1]byte
		for i := 0; i < 4; i++ { // the service sends nothing; a signal may cut a wait short
			if _, err := syscall.Read(fd, b[:]); !errors.Is(err, syscall.EINTR) {
				break
			}
		}
	}
	return syscall.Close(fd)
}

var errNoStream = errors.New("no stream")
