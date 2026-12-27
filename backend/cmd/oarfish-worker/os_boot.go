package main

// Where a new kernel is installed (ORB-OSU-003, ADR 0014, amendment on the
// class os). Ubuntu 26.04 on the Raspberry Pi 5 tries a new kernel once
// (piboot-try: new/ beside current/ on the boot partition) and starts the
// previous one again when that fails. Raspberry Pi OS on the reference board
// has no such way back; the kernel is installed there the way Raspberry Pi
// documents it, with apt, because the owner decided so (D-C173): the start
// files are kept in a folder first, for somebody with the card in a computer,
// and put back at once when the new ones do not belong together. Every other
// hardware shows the kernel only. Nothing here comes from a request.

import (
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

const (
	bootNone    = ""        // no way back here
	bootReady   = "ready"   // a new kernel would be tried
	bootWaiting = "waiting" // one waits for the restart
	bootFailed  = "failed"  // the last one did not start; the previous one runs
	bootDirect  = "direct"  // Raspberry Pi OS: installed as apt does, no way back

	directModel = "Raspberry Pi Zero 2 W"
	keptDir     = bootDir + "oarfish-previous"

	bootModel   = "Raspberry Pi 5 Model B"
	bootDir     = "/boot/firmware/"
	bootTool    = "/usr/sbin/piboot-try"
	bootCheck   = "/etc/flash-kernel/piboot-validate"
	bootCheckBy = "# Written by Oarfish."
)

// bootCheckScript replaces the check that accepts every start. A new kernel is
// kept only if the hardware can be reached with it: a route out, and Oarfish
// running. Otherwise the hardware starts the previous kernel again.
const bootCheckScript = `#!/bin/sh
` + bootCheckBy + ` A new kernel is kept only if this hardware can be reached
# with it; otherwise the previous kernel is started again.
i=0
while [ "$i" -lt 90 ]; do
	if { ip -4 route show default; ip -6 route show default; } | grep -q . &&
		systemctl is-active --quiet oarfish.service; then
		exit 0
	fi
	i=$((i + 1))
	sleep 2
done
exit 1
`

func (h osHost) text(p string) (string, bool) {
	data, err := readBounded(h.path(p), 16<<10)
	return strings.TrimSpace(strings.TrimRight(string(data), "\x00")), err == nil
}

func installsKernel(boot string) bool {
	return boot == bootReady || boot == bootFailed || boot == bootDirect
}

// directBoot is Raspberry Pi OS on the reference board, starting the files in
// the root of the boot partition.
func (h osHost) directBoot() bool {
	if _, err := os.Stat(h.path("/etc/rpi-issue")); err != nil {
		return false
	}
	release, ok := h.text("/etc/os-release")
	if !ok || !slices.Contains(strings.Split(release, "\n"), "ID=debian") {
		return false
	}
	config, ok := h.text(bootDir + "config.txt")
	if !ok {
		return false
	}
	// Another start prefix or kernel name is somebody's own setup.
	for line := range strings.Lines(config) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "os_prefix=") || strings.HasPrefix(line, "kernel=") {
			return false
		}
	}
	for _, f := range []string{"kernel8.img", "initramfs8"} {
		if fi, err := os.Stat(h.path(bootDir + f)); err != nil || fi.Size() == 0 {
			return false
		}
	}
	return true
}

// bootState says how a new kernel would be installed here.
func (h osHost) bootState() string {
	model, ok := h.text("/proc/device-tree/model")
	if ok && strings.HasPrefix(model, directModel) && h.directBoot() {
		return bootDirect
	}
	if !ok || !strings.HasPrefix(model, bootModel) {
		return bootNone
	}
	release, ok := h.text("/etc/os-release")
	lines := strings.Split(release, "\n")
	if !ok || !slices.Contains(lines, "ID=ubuntu") || !slices.Contains(lines, `VERSION_ID="26.04"`) {
		return bootNone
	}
	if fi, err := os.Stat(h.path(bootTool)); err != nil || !fi.Mode().IsRegular() {
		return bootNone
	}
	// The boot configuration has to start current/, and new/ only for a try.
	config, ok := h.text(bootDir + "config.txt")
	if !ok || !bootConfigTries(config) {
		return bootNone
	}
	if s, ok := h.text(bootDir + "current/state"); !ok || s != "good" {
		return bootNone
	}
	if _, err := os.Lstat(h.path(bootDir + "new")); err != nil {
		if os.IsNotExist(err) {
			return bootReady
		}
		return bootNone
	}
	switch s, ok := h.text(bootDir + "new/state"); {
	case ok && (s == "unknown" || s == "trying"):
		return bootWaiting
	case ok && s == "bad":
		return bootFailed
	}
	return bootNone
}

func bootConfigTries(config string) bool {
	section, all, try := "all", false, false
	for line := range strings.Lines(config) {
		switch line = strings.TrimSpace(line); {
		case strings.HasPrefix(line, "["):
			section = strings.Trim(line, "[]")
		case line == "os_prefix=current/" && section == "all":
			all = true
		case line == "os_prefix=new/" && section == "tryboot":
			try = true
		}
	}
	return all && try
}

// wired is true when a route out runs over a network cable.
func (h osHost) wired() bool {
	table, ok := h.text("/proc/net/route")
	if !ok {
		return false
	}
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) < 2 || f[1] != "00000000" || path.Base(f[0]) != f[0] || strings.HasPrefix(f[0], ".") {
			continue
		}
		dir := "/sys/class/net/" + f[0]
		if _, err := fs.Stat(os.DirFS(h.path("/")), strings.TrimPrefix(dir+"/device", "/")); err != nil {
			continue // no hardware behind it
		}
		if _, err := os.Lstat(h.path(dir + "/wireless")); os.IsNotExist(err) {
			return true
		}
	}
	return false
}

// kernelPatterns are what the way back covers: the kernel, its modules and the
// start image. linux-firmware-raspi holds the start programs of older boards,
// which the Raspberry Pi 5 does not read.
var kernelPatterns = []string{
	"linux-image-*", "linux-modules-*", "linux-headers-*", "linux-raspi*", "linux-base*", "linux-kbuild-*",
	"initramfs-tools*", "linux-firmware-raspi",
}

// osCovered says whether the group kernel may install a package of the system
// kind. With Raspberry Pi OS that is all of them, as apt does. With a way back,
// the firmware of the built-in and plugged-in parts has no way back; it
// does not stop a start, but it can stop Wi-Fi, so it needs a cable. Boot
// loader and EEPROM are never taken.
func osCovered(boot, name string, wired bool) bool {
	if boot == bootDirect {
		return osSystemName(name)
	}
	base, _, _ := strings.Cut(name, ":")
	match := func(p string) bool { ok, _ := path.Match(p, base); return ok }
	if slices.ContainsFunc(kernelPatterns, match) {
		return true
	}
	return wired && match("linux-firmware*")
}

func isKernelImage(p osPackage) bool { return strings.HasPrefix(p.Name, "linux-image-") }

// writeBootCheck puts Oarfish's check in the place of the one that accepts
// every start. A check somebody wrote is left alone.
func (h osHost) writeBootCheck() bool {
	old, ok := h.text(bootCheck)
	if !ok {
		return false
	}
	if !strings.Contains(old, bootCheckBy) && !stockBootCheck(old) {
		return true
	}
	tmp := h.path(bootCheck) + ".oarfish-tmp"
	os.Remove(tmp)
	if os.WriteFile(tmp, []byte(bootCheckScript), 0o755) != nil {
		return false
	}
	if os.Chmod(tmp, 0o755) != nil || os.Rename(tmp, h.path(bootCheck)) != nil {
		os.Remove(tmp)
		return false
	}
	return true
}

func stockBootCheck(script string) bool {
	var code []string
	for line := range strings.Lines(script) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			code = append(code, line)
		}
	}
	return slices.Equal(code, []string{"set -e", "true"})
}
