package main

// containers.engine_plan, containers.engine_install and containers.engine_remove
// (G10.1, ADR 0019 C1, C3, C4, A1), class packages. The engine is Podman from
// the distribution's own archive: no vendor source and no key. A request names
// the engine from a closed list and carries two ids of 64 hexadecimal digits,
// as the package operations of Tailscale do. Every program is run by its
// absolute path with a fixed argument list; no shell. What a program prints is
// untrusted: bounded, read for the few facts below, and never passed on.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	engineRef  = "podman"
	engineUser = "oarfish-containers"
	engineHome = "/var/lib/oarfish-containers"

	useraddTool  = "/usr/sbin/useradd"
	usermodTool  = "/usr/sbin/usermod"
	loginctlTool = "/usr/bin/loginctl"

	// subidFirst and subidSpan: one range of 65536 subordinate ids, the first
	// above every range the system already gives out.
	subidFirst = 200000
	subidSpan  = 65536
)

// enginePackages are the packages of the installation (ADR 0019 C3).
// dbus-user-session is there on both cards; where it is not, the plan names it.
var enginePackages = []string{"podman", "uidmap", "passt", "dbus-user-session"}

// engineSources is the package table of the engine: per os-release ID and
// VERSION_CODENAME. Any other system answers package_source_unknown.
var engineSources = map[[2]string]bool{{"debian", "trixie"}: true, {"ubuntu", "resolute"}: true}

// engineSource finds this system in the engine's table. The family that
// source() answers is the os-release ID itself.
func (h packageHost) engineSource() (family, codename, refusal string) {
	family, codename, refusal = h.source()
	if refusal != "" {
		return "", "", refusal
	}
	if !engineSources[[2]string{family, codename}] {
		return "", "", refusalSourceUnknown
	}
	return family, codename, ""
}

// engineHere reports what is on the system already: the package, a program, a
// snap or a socket of a Podman that Oarfish did not install. The user of
// Oarfish's own and its home are not that: a removal keeps them, and the next
// installation uses them again.
func (h packageHost) engineHere() (refusal string) {
	present, _, known := h.packageStateOf(engineRef)
	switch {
	case !known:
		return refusalHostUnknown
	case present:
		return refusalForeign
	}
	for _, p := range []string{"/usr/bin/podman", "/usr/local/bin/podman", "/snap/podman", "/snap/bin/podman", "/run/podman/podman.sock"} {
		switch _, err := os.Lstat(h.path(p)); {
		case err == nil:
			return refusalForeign
		case !errors.Is(err, fs.ErrNotExist):
			return refusalHostUnknown
		}
	}
	return ""
}

// userLine looks for a user in /etc/passwd.
func (h packageHost) userLine(name string) (line string, found, ok bool) {
	data, err := readBounded(h.path("/etc/passwd"), 4<<20)
	if err != nil {
		return "", false, false
	}
	for l := range strings.Lines(string(data)) {
		if strings.HasPrefix(l, name+":") {
			return strings.TrimRight(l, "\n"), true, true
		}
	}
	return "", false, true
}

// systemApt makes the folders of an operation's own lists and cache, as
// installTool does, and the options that use them. The system's sources are
// those of the distribution; nothing is added.
func (h packageHost) systemApt(work string) (opts []string, lists string, ok bool) {
	lists = filepath.Join(work, "lists")
	cache := filepath.Join(work, "cache")
	for _, d := range []string{filepath.Join(lists, "partial"), filepath.Join(cache, "archives", "partial")} {
		if os.MkdirAll(d, 0o700) != nil {
			return nil, "", false
		}
	}
	if linkLists(h.path("/var/lib/apt/lists"), lists) != nil {
		return nil, "", false
	}
	return []string{"-o", "APT::Sandbox::User=root", "-o", "Dir::State::lists=" + lists + "/", "-o", "Dir::Cache=" + cache + "/"}, lists, true
}

// engineUpdate refreshes the index in the operation's own folder.
func (h packageHost) engineUpdate(ctx context.Context, opts []string) (refusal string) {
	out, exit, err := h.run(ctx, aptGet, slices.Concat(opts, []string{"-o", "APT::Update::Error-Mode=any", "update"}))
	switch {
	case lockHeld(out):
		return refusalOSBusy
	case err != nil || exit != 0:
		return refusalUnreachableS
	}
	return ""
}

// enginePlan reads the facts, refreshes the index in a folder of its own and
// simulates the installation. It changes nothing on the system.
func (h packageHost) enginePlan(ctx context.Context) (refusal string, plan *packagePlan) {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy, nil
	}
	defer release()
	family, codename, refusal := h.engineSource()
	if refusal != "" {
		return refusal, nil
	}
	if refusal := h.engineHere(); refusal != "" {
		return refusal, nil
	}
	work := filepath.Join(h.stateDir, "apt")
	os.RemoveAll(work)
	defer os.RemoveAll(work)
	opts, _, ok := h.systemApt(work)
	if !ok {
		return refusalHostUnknown, nil
	}
	h.phase("refreshing")
	if refusal := h.engineUpdate(ctx, opts); refusal != "" {
		return refusal, nil
	}
	h.phase("planning")
	p, refusal := h.simulateFor(ctx, opts, family, codename, enginePackages, engineRef)
	if refusal != "" {
		return refusal, nil
	}
	if p.FreeBytes < 3*p.DownloadBytes+(32<<20) {
		return refusalNoSpace, nil
	}
	return refusalNone, p
}

// engineInstall simulates again, compares with the plan, installs the
// packages, makes the user and its settings and checks the result. A failed
// installation of packages leaves nothing of Oarfish's behind.
func (h packageHost) engineInstall(ctx context.Context, planID, preflight string) (refusal string) {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy
	}
	defer release()
	family, codename, refusal := h.engineSource()
	if refusal != "" {
		return refusal
	}
	if refusal := h.engineHere(); refusal != "" {
		return refusal
	}
	if preflightID("package", engineRef, "absent") != preflight {
		return refusalHostChanged
	}
	work := filepath.Join(h.stateDir, "apt")
	os.RemoveAll(work)
	defer os.RemoveAll(work)
	opts, _, ok := h.systemApt(work)
	if !ok {
		return refusalHostUnknown
	}
	h.phase("refreshing")
	if refusal := h.engineUpdate(ctx, opts); refusal != "" {
		return refusal
	}
	h.phase("planning")
	p, refusal := h.simulateFor(ctx, opts, family, codename, enginePackages, engineRef)
	switch {
	case refusal != "":
		return refusal
	case p.ID != planID:
		return refusalPlanChanged
	case p.FreeBytes < 3*p.DownloadBytes+(32<<20):
		return refusalNoSpace
	}
	// Each package of the plan that the person's request named is installed in
	// the version the plan showed.
	args := slices.Concat(opts, []string{
		"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold",
		"-o", "DPkg::Lock::Timeout=60", "-y", "-q", "--no-install-recommends", "--no-remove", "install"})
	for _, name := range enginePackages {
		if i := slices.IndexFunc(p.Packages, func(pk planPackage) bool { return pk.Name == name }); i >= 0 {
			args = append(args, name+"="+p.Packages[i].Version)
		} else {
			args = append(args, name)
		}
	}
	h.phase("installing")
	out, exit, err := h.run(ctx, aptGet, args)
	present, whole, known := h.packageStateOf(engineRef)
	switch {
	case (err != nil || exit != 0) && !present && lockHeld(out):
		return refusalOSBusy
	case !known || !present:
		return refusalInstallFailed
	case err != nil || exit != 0 || !whole:
		return refusalPartial
	}
	if !h.makeEngineUser(ctx) {
		return refusalPartial
	}
	h.phase("verifying")
	if !h.audit(ctx) || !h.engineUserReady() {
		return refusalPartial
	}
	return refusalNone
}

// makeEngineUser makes the system user of the engine, its home, its range of
// subordinate ids and the lingering of its manager (ADR 0019 C1). The home is
// 0700 and the user has no login shell.
func (h packageHost) makeEngineUser(ctx context.Context) bool {
	if _, found, ok := h.userLine(engineUser); !ok {
		return false
	} else if !found {
		out, exit, err := h.run(ctx, useraddTool, []string{"--system", "--home-dir", engineHome, "--create-home",
			"--shell", "/usr/sbin/nologin", "--comment", "Oarfish containers", engineUser})
		_ = out
		if err != nil || exit != 0 {
			return false
		}
	}
	if err := os.Chmod(h.path(engineHome), 0o700); err != nil {
		return false
	}
	if !h.hasSubids() {
		start, ok := h.freeSubidStart()
		if !ok {
			return false
		}
		span := strconv.Itoa(start) + "-" + strconv.Itoa(start+subidSpan-1)
		if _, exit, err := h.run(ctx, usermodTool, []string{"--add-subuids", span, "--add-subgids", span, engineUser}); err != nil || exit != 0 {
			return false
		}
	}
	_, exit, err := h.run(ctx, loginctlTool, []string{"enable-linger", engineUser})
	return err == nil && exit == 0
}

// freeSubidStart is the first id above every range of /etc/subuid and
// /etc/subgid, and not below subidFirst. A user that already has a range
// keeps it: its start is returned and usermod finds nothing to add.
func (h packageHost) freeSubidStart() (int, bool) {
	start := subidFirst
	for _, f := range []string{"/etc/subuid", "/etc/subgid"} {
		data, err := readBounded(h.path(f), 1<<20)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, false
		}
		for line := range strings.Lines(string(data)) {
			parts := strings.Split(strings.TrimRight(line, "\n"), ":")
			if len(parts) != 3 {
				continue
			}
			first, e1 := strconv.Atoi(parts[1])
			count, e2 := strconv.Atoi(parts[2])
			if e1 != nil || e2 != nil || first < 0 || count < 0 {
				return 0, false
			}
			start = max(start, first+count)
		}
	}
	return start, true
}

// hasSubids: the user has a range in /etc/subuid and in /etc/subgid.
func (h packageHost) hasSubids() bool {
	for _, f := range []string{"/etc/subuid", "/etc/subgid"} {
		data, err := readBounded(h.path(f), 1<<20)
		if err != nil || !strings.Contains("\n"+string(data), "\n"+engineUser+":") {
			return false
		}
	}
	return true
}

// engineUserReady: the user, the home as 0700 and the range of ids are there.
func (h packageHost) engineUserReady() bool {
	if _, found, ok := h.userLine(engineUser); !ok || !found {
		return false
	}
	fi, err := os.Lstat(h.path(engineHome))
	return err == nil && fi.IsDir() && fi.Mode().Perm() == 0o700 && h.hasSubids()
}

// engineRemovable are the packages the removal may take: the ones the
// installation names and what only they brought in.
var engineRemovable = []string{"podman", "uidmap", "passt", "conmon", "crun", "netavark", "aardvark-dns",
	"containernetworking-plugins", "golang-github-containers-common", "golang-github-containers-image", "libyajl2", "libsubid5"}

// engineRemove removes the engine's packages and keeps the user, its images
// and its volumes (ADR 0019 C9: deleting them is a decision of its own). It
// never removes a package that is not in engineRemovable.
func (h packageHost) engineRemove(ctx context.Context, preflight string) (refusal string, failed bool) {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy, false
	}
	defer release()
	present, _, known := h.packageStateOf(engineRef)
	// Changed outside Oarfish (ADR 0019 A12): the engine may be gone and only
	// a part of what came with it is left.
	drifted := preflight == preflightID("package", engineRef, "drifted")
	switch {
	case !known:
		return refusalHostUnknown, false
	case !drifted && (!present || preflightID("package", engineRef, "managed") != preflight):
		return refusalHostChanged, false
	}
	engine := present
	var installed []string
	for _, pkg := range engineRemovable {
		if p, _, k := h.packageStateOf(pkg); k && p {
			installed = append(installed, pkg)
		}
	}
	if len(installed) == 0 {
		return refusalNone, false // nothing is left: the entry is dropped
	}
	sandbox := []string{"-o", "APT::Sandbox::User=root"}
	out, exit, err := h.run(ctx, aptGet, slices.Concat(sandbox, []string{"-s", "--no-autoremove", "remove"}, installed))
	gone := removals(out)
	if err != nil || exit != 0 || (engine && !slices.Contains(gone, engineRef)) ||
		slices.ContainsFunc(gone, func(n string) bool { return !slices.Contains(installed, n) }) {
		return refusalNone, true
	}
	h.phase("removing")
	out, exit, err = h.run(ctx, aptGet, slices.Concat(sandbox, []string{"-o", "DPkg::Lock::Timeout=60", "-y", "-q", "--no-autoremove", "remove"}, installed))
	h.phase("verifying")
	present, _, known = h.packageStateOf(engineRef)
	switch {
	case !known:
		return refusalPartial, false
	case present && lockHeld(out):
		return refusalOSBusy, false
	case present:
		return refusalNone, true
	}
	// No engine, no app that answers DNS: the limit of the ports goes back.
	if err != nil || exit != 0 || !h.audit(ctx) || !h.closeDNSPort() || !h.dropKeepFile() {
		return refusalPartial, false
	}
	return refusalNone, false
}

// ---- the memory switch ------------------------------------------------------

// containers.memory_switch_on (ADR 0019 A1, C4): on Raspberry Pi OS the kernel
// is started with cgroup_disable=memory, so a container cannot get a memory
// limit. Two fixed tokens in cmdline.txt turn the controller on after the next
// start. The file is one line; a copy of it is kept beside it; the new file
// replaces the old one in one step. The start itself is the person's, by the
// operation that exists for it.
const (
	cmdlineTokens = "cgroup_enable=memory cgroup_memory=1"
	maxCmdline    = 4 << 10
)

var (
	cmdlinePaths   = []string{"/boot/firmware/cmdline.txt", "/boot/cmdline.txt"}
	cgroupControls = "/sys/fs/cgroup/cgroup.controllers"
)

// engineMemorySwitch adds the tokens and keeps a copy of the file. The preflight
// id is that of the managed engine, as for a removal.
func (h packageHost) engineMemorySwitch(ctx context.Context, preflight string) (refusal string) {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy
	}
	defer release()
	if present, _, known := h.packageStateOf(engineRef); !known {
		return refusalHostUnknown
	} else if !present || preflightID("package", engineRef, "managed") != preflight {
		return refusalHostChanged
	}
	// The controller is already there: nothing to do.
	if data, err := readBounded(h.path(cgroupControls), 4<<10); err == nil && slices.Contains(strings.Fields(string(data)), "memory") {
		return refusalAlreadyInState
	}
	path := ""
	for _, p := range cmdlinePaths {
		if _, err := os.Lstat(h.path(p)); err == nil {
			path = h.path(p)
			break
		}
	}
	if path == "" {
		return refusalHostUnknown
	}
	data, err := readBounded(path, maxCmdline)
	line := strings.TrimRight(string(data), "\n")
	if err != nil || line == "" || strings.ContainsAny(line, "\n\r\x00") {
		return refusalHostUnknown
	}
	words := strings.Fields(line)
	if slices.Contains(words, "cgroup_enable=memory") && slices.Contains(words, "cgroup_memory=1") {
		return refusalAlreadyInState // written, waiting for a start
	}
	h.phase("writing")
	backup := path + ".oarfish-backup"
	if _, err := os.Lstat(backup); errors.Is(err, fs.ErrNotExist) {
		if writeFile(backup, data) != nil {
			return refusalHostUnknown
		}
	}
	if writeFile(path, []byte(line+" "+cmdlineTokens+"\n")) != nil {
		return refusalPartial
	}
	h.phase("verifying")
	check, err := readBounded(path, maxCmdline)
	if err != nil || strings.TrimRight(string(check), "\n") != line+" "+cmdlineTokens {
		return refusalPartial
	}
	return refusalNone
}
