package main

import (
	"errors"
	"io"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

func ownerOf(fi os.FileInfo) int {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return -1
}

// asUser runs f on a thread of its own that has the ids of the user, no group
// but the user's, no capability and no new privileges. The kernel keeps these
// per thread, so the rest of the program can still write the result. The thread
// is never given back: it ends with its goroutine.
func asUser(uid, gid int, f func()) error {
	if uid <= 0 || gid <= 0 {
		return errors.New("not a user")
	}
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // and no unlock
		err := dropThread(uint32(uid), uint32(gid))
		if err == nil {
			f()
		}
		done <- err
	}()
	return <-done
}

func dropThread(uid, gid uint32) error {
	u, g := uintptr(uid), uintptr(gid)
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETGROUPS, 0, 0, 0); e != 0 {
		return e
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESGID, g, g, g); e != 0 {
		return e
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESUID, u, u, u); e != 0 {
		return e
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, 38 /* PR_SET_NO_NEW_PRIVS */, 1, 0); e != 0 {
		return e
	}
	// What holds is read back, of this thread.
	ru, _, _ := syscall.RawSyscall(syscall.SYS_GETEUID, 0, 0, 0)
	rg, _, _ := syscall.RawSyscall(syscall.SYS_GETEGID, 0, 0, 0)
	if ru != u || rg != g {
		return errors.New("ids differ")
	}
	hdr := struct {
		version uint32
		pid     int32
	}{version: 0x20080522}
	var caps [2]struct{ effective, permitted, inheritable uint32 }
	if _, _, e := syscall.RawSyscall(syscall.SYS_CAPGET, uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(&caps[0])), 0); e != 0 {
		return e
	}
	for _, c := range caps {
		if c.effective != 0 || c.permitted != 0 {
			return errors.New("capabilities held")
		}
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESUID, 0, 0, 0); e == 0 {
		return errors.New("root again")
	}
	return nil
}

// keysDir is the open folder .ssh of the user.
type keysDir struct{ fd, uid int }

// openKeys opens .ssh below a home directory without following a link. Both
// have to belong to the user and must not be writable for others, or the SSH
// server would not read the keys. A missing folder is nil, or is made.
// checkOwner is off only in tests that have no second user.
func openKeys(home string, u accountUser, checkOwner, create bool) (*keysDir, string) {
	const flags = syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	uid := u.UID
	if !checkOwner {
		uid = -1
	}
	hfd, err := syscall.Open(home, flags, 0)
	if err != nil {
		return nil, refusalAccountHome
	}
	defer syscall.Close(hfd)
	if !safeDir(hfd, uid) {
		return nil, refusalAccountHome
	}
	fd, err := syscall.Openat(hfd, keysFolder, flags, 0)
	if err == syscall.ENOENT {
		if !create {
			return nil, refusalNone
		}
		if syscall.Mkdirat(hfd, keysFolder, 0o700) != nil {
			return nil, refusalAccountHome
		}
		fd, err = syscall.Openat(hfd, keysFolder, flags, 0)
	}
	if err != nil {
		return nil, refusalAccountHome
	}
	if !safeDir(fd, uid) {
		syscall.Close(fd)
		return nil, refusalAccountHome
	}
	return &keysDir{fd, uid}, refusalNone
}

func safeDir(fd, uid int) bool {
	var st syscall.Stat_t
	return syscall.Fstat(fd, &st) == nil && (uid < 0 || int(st.Uid) == uid) && st.Mode&0o022 == 0
}

func (d *keysDir) Close() { syscall.Close(d.fd) }

// read reads a file of the folder; a missing one is empty.
func (d *keysDir) read(name string) ([]byte, bool) {
	fd, err := syscall.Openat(d.fd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err == syscall.ENOENT {
		return nil, true
	}
	if err != nil {
		return nil, false
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var st syscall.Stat_t
	if syscall.Fstat(fd, &st) != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG || d.uid >= 0 && int(st.Uid) != d.uid || st.Mode&0o022 != 0 {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxKeysFile+1))
	return data, err == nil && len(data) <= maxKeysFile
}

// write replaces authorized_keys: a new file, on the card before it takes the
// name.
func (d *keysDir) write(data []byte) bool {
	_ = syscall.Unlinkat(d.fd, keysTemp) // of a run that was cut short
	fd, err := syscall.Openat(d.fd, keysTemp, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return false
	}
	f := os.NewFile(uintptr(fd), keysTemp)
	_, werr := f.Write(data)
	merr := syscall.Fchmod(fd, 0o600)
	serr := f.Sync()
	cerr := f.Close()
	if errors.Join(werr, merr, serr, cerr) != nil || syscall.Renameat(d.fd, keysTemp, d.fd, keysFileName) != nil {
		_ = syscall.Unlinkat(d.fd, keysTemp)
		return false
	}
	return syscall.Fsync(d.fd) == nil
}
