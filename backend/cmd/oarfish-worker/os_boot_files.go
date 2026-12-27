package main

// The start files of Raspberry Pi OS (D-C173): kept before an update, checked
// after it.

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// spareBootBytes stays free on the boot partition for the new files.
const spareBootBytes = 100 << 20

// sameContent is sameFile, and true for two empty files.
func sameContent(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA == nil && errB == nil && ia.Size() == 0 && ib.Size() == 0 {
		return true
	}
	return sameFile(a, b)
}

// sameFile is true when both files are there, have content and are equal.
func sameFile(a, b string) bool {
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer fb.Close()
	ia, errA := fa.Stat()
	ib, errB := fb.Stat()
	if errA != nil || errB != nil || ia.Size() == 0 || ia.Size() != ib.Size() {
		return false
	}
	x, y := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, err := io.ReadFull(fa, x)
		m, _ := io.ReadFull(fb, y)
		if !bytes.Equal(x[:n], y[:m]) {
			return false
		}
		if err != nil {
			return err == io.EOF || err == io.ErrUnexpectedEOF
		}
	}
}

// startsRunningKernel is true when the next start takes the kernel that runs.
func (h osHost) startsRunningKernel() bool {
	release, ok := h.text("/proc/sys/kernel/osrelease")
	return ok && filepath.Base(release) == release &&
		sameFile(h.path(bootDir+"kernel8.img"), h.path("/boot/vmlinuz-"+release))
}

// bootFilesComplete checks what the hooks of raspi-firmware left: the kernel
// and start image of a newly unpacked kernel, or else those of the running one
// where its kernel is still in place.
func (h osHost) bootFilesComplete(installed []osPackage) bool {
	for _, f := range []string{"kernel8.img", "initramfs8"} {
		if fi, err := os.Stat(h.path(bootDir + f)); err != nil || fi.Size() == 0 {
			return false
		}
	}
	for _, p := range installed {
		version, image := strings.CutPrefix(p.Name, "linux-image-")
		if !image || !strings.HasSuffix(version, "-rpi-v8") || filepath.Base(version) != version {
			continue
		}
		if _, err := os.Stat(h.path("/boot/vmlinuz-" + version)); err != nil {
			continue // not unpacked, so no hook has copied it
		}
		return sameFile(h.path(bootDir+"kernel8.img"), h.path("/boot/vmlinuz-"+version)) &&
			sameFile(h.path(bootDir+"initramfs8"), h.path("/boot/initrd.img-"+version))
	}
	release, ok := h.text("/proc/sys/kernel/osrelease")
	return !ok || !h.startsRunningKernel() ||
		sameFile(h.path(bootDir+"initramfs8"), h.path("/boot/initrd.img-"+filepath.Base(release)))
}

// bootFiles lists the files of the boot partition that a start reads: those in
// its root and the overlays.
func bootFiles(dir string) (names []string, size uint64, ok bool) {
	for _, sub := range []string{"", "overlays"} {
		entries, err := os.ReadDir(filepath.Join(dir, sub))
		if err != nil {
			return nil, 0, false
		}
		for _, e := range entries {
			if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() {
				names = append(names, filepath.Join(sub, e.Name()))
				size += uint64(fi.Size())
			}
		}
	}
	return names, size, true
}

func copyBootFile(from, to string) bool {
	in, err := os.Open(from)
	if err != nil {
		return false
	}
	defer in.Close()
	tmp := to + ".oarfish-tmp"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return false
	}
	_, err = io.Copy(out, in)
	if syncErr := out.Sync(); err == nil {
		err = syncErr
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil || os.Rename(tmp, to) != nil {
		os.Remove(tmp)
		return false
	}
	return true
}

// keepBootFiles copies the start files to their folder. Only files that start
// the running kernel are taken: after an update without a restart, the folder
// keeps what is known to start.
func (h osHost) keepBootFiles() string {
	dir, kept := h.path(bootDir), h.path(keptDir)
	if !h.startsRunningKernel() {
		return refusalNone
	}
	names, size, ok := bootFiles(dir)
	free, known := h.free(dir)
	if !ok || !known {
		return refusalHostUnknown
	}
	if _, old, there := bootFiles(kept); there {
		free += old
	}
	if free < size+spareBootBytes {
		return refusalNoSpace
	}
	// Built beside and then renamed, so a power cut leaves a whole folder.
	next := kept + ".new"
	if os.RemoveAll(next) != nil || os.MkdirAll(filepath.Join(next, "overlays"), 0o755) != nil {
		return refusalHostUnknown
	}
	for _, n := range names {
		if !copyBootFile(filepath.Join(dir, n), filepath.Join(next, n)) {
			os.RemoveAll(next)
			return refusalHostUnknown
		}
	}
	if os.RemoveAll(kept) != nil || os.Rename(next, kept) != nil {
		return refusalHostUnknown
	}
	return refusalNone
}

// restoreBootFiles puts the kept start files back. changed says whether any of
// them differed.
func (h osHost) restoreBootFiles() (changed, ok bool) {
	dir, kept := h.path(bootDir), h.path(keptDir)
	names, _, ok := bootFiles(kept)
	if !ok || len(names) == 0 {
		return false, false
	}
	for _, n := range names {
		from, to := filepath.Join(kept, n), filepath.Join(dir, n)
		if sameContent(from, to) {
			continue
		}
		changed = true
		if !copyBootFile(from, to) {
			return changed, false
		}
	}
	return changed, true
}
