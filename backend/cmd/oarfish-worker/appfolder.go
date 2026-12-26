// The folders of an app (ADR 0019 A10): on the system card below /srv, on a
// drive Oarfish mounted below /mnt/<name>. They belong to the engine's user, so
// that the app, and the page Dateien with the rights of the owner, can write
// them. A drive's top folder belongs to a login account: every step is opened
// without following a link, and a folder that is already there is taken only
// when it belongs to the engine's user.
package main

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

const (
	// appsFolder is the one folder of all apps on a drive or the system card.
	appsFolder    = "oarfish-apps"
	systemAppBase = "/srv"

	refusalFolder = "app_folder_unusable"

	// probeFolder is made and removed again to see whether a place works.
	probeFolder = ".oarfish-check"
)

// placeTypes are the file systems that hold owners.
var placeTypes = []string{"ext4", "xfs", "btrfs"}

// appBase is the folder the apps go below for a place: "" is the system card,
// a name is the drive mounted at /mnt/<name>, writable and able to hold owners.
func (h packageHost) appBase(place string) (string, bool) {
	if place == "" {
		return systemAppBase, true
	}
	if !validVolumeName(place) {
		return "", false
	}
	data, err := readBounded(h.path("/proc/self/mountinfo"), maxMountTable)
	if err != nil {
		return "", false
	}
	point := mountRoot + "/" + place
	var found *mountLine
	for _, m := range parseMountTable(data) {
		if m.point == point {
			found = &m // the last mount of a place covers the others
		}
	}
	if found == nil || found.readOnly || !slices.Contains(placeTypes, found.fs) {
		return "", false
	}
	return point, true
}

// placeUsable reports whether a place takes folders now, before anything is
// downloaded for it. A drive that stopped answering is still mounted, and the
// folders last read are still in memory: only a change that reaches the drive
// tells.
func (h packageHost) placeUsable(place string, uid, gid int) bool {
	base, ok := h.appBase(place)
	if !ok {
		return false
	}
	dir, err := os.OpenFile(h.path(base), os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return false
	}
	defer dir.Close()
	top, err := ownFolder(dir, appsFolder, uid, gid, 0, 0)
	if err != nil {
		return false
	}
	defer top.Close()
	fd := int(top.Fd())
	if err := syscall.Mkdirat(fd, probeFolder, 0o700); err != nil && !errors.Is(err, syscall.EEXIST) {
		return false
	}
	synced := top.Sync()
	return unlinkat(fd, probeFolder, atRemoveDir) == nil && synced == nil
}

// appFolders makes <base>/oarfish-apps/<app>/<sub> for every sub and returns
// the path of the app's folder. owner is uid and gid of the engine's user.
func (h packageHost) appFolders(place, app string, subs []string, uid, gid int) (string, string) {
	base, ok := h.appBase(place)
	if !ok {
		return "", refusalFolder
	}
	dir, err := os.OpenFile(h.path(base), os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", refusalFolder
	}
	defer dir.Close()
	top, err := ownFolder(dir, appsFolder, uid, gid, 0, 0)
	if err != nil {
		return "", refusalFolder
	}
	defer top.Close()
	own, err := ownFolder(top, app, uid, gid, 0, 0)
	if err != nil {
		return "", refusalFolder
	}
	defer own.Close()
	// An image may give its folder to a user of its own, which is one of the
	// ids below the engine's user.
	first, count := h.subids()
	for _, sub := range subs {
		f, err := ownFolder(own, sub, uid, gid, first, count)
		if err != nil {
			return "", refusalFolder
		}
		f.Close()
	}
	return strings.Join([]string{base, appsFolder, app}, "/"), refusalNone
}

// subids is the range of ids of the engine's user; 0, 0 when there is none.
func (h packageHost) subids() (first, count int) {
	data, err := readBounded(h.path("/etc/subuid"), 1<<20)
	if err != nil {
		return 0, 0
	}
	for line := range strings.Lines(string(data)) {
		if p := strings.Split(strings.TrimRight(line, "\n"), ":"); len(p) == 3 && p[0] == engineUser {
			a, e1 := strconv.Atoi(p[1])
			b, e2 := strconv.Atoi(p[2])
			if e1 == nil && e2 == nil && a >= subidFirst && b > 0 {
				return a, b
			}
		}
	}
	return 0, 0
}

// ownFolder opens name below parent as a folder of uid, and makes it when it is
// not there. A link, a file and a folder of another account are refused; a
// folder just made is taken only while it is still empty and root's.
func ownFolder(parent *os.File, name string, uid, gid, first, count int) (*os.File, error) {
	made := true
	if err := syscall.Mkdirat(int(parent.Fd()), name, 0o755); errors.Is(err, syscall.EEXIST) {
		made = false
	} else if err != nil {
		return nil, err
	}
	fd, err := syscall.Openat(int(parent.Fd()), name, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		f.Close()
		return nil, errors.New("no owner")
	}
	if made {
		names, _ := f.Readdirnames(1)
		if int(st.Uid) != os.Geteuid() || len(names) != 0 {
			f.Close()
			return nil, errors.New("the folder changed: " + name)
		}
		// The mode of Mkdirat is cut by the umask of the unit. Set it first:
		// the unit has no CAP_FOWNER for a folder that is no longer root's.
		if err := f.Chmod(0o755); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Chown(uid, gid); err != nil {
			f.Close()
			return nil, err
		}
	} else if other := int(st.Uid); other != uid && (other < first || other >= first+count) {
		f.Close()
		return nil, errors.New("another owner: " + strconv.Itoa(int(st.Uid)))
	}
	return f, nil
}
