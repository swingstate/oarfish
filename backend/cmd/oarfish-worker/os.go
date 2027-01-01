package main

// os.refresh, os.apply and os.repair (OSU1, ADR 0014, amendment on the class os), class
// os: the updates of the operating system. A request brings a plan id and a
// group of a closed list, never a package name. Every program is run by its
// absolute path with a fixed argument list and environment; no shell. What the
// programs print is untrusted: bounded, matched against narrow forms, and
// only those forms are passed on. Kernel, boot loader and firmware belong to no
// ordinary group (ORB-OSU-003). The group "kernel" installs them on the two
// kinds of hardware os_boot.go names, and nowhere else.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	classOS = "os"

	opOSRefresh = "os.refresh"
	opOSCheck   = "os.check"
	opOSApply   = "os.apply"
	opOSRepair  = "os.repair"

	osPlanFile    = "os-plan.json"
	maxOSPlanFile = 64 << 10
	maxOSPackages = 300

	aptMark = "/usr/bin/apt-mark"

	// The groups an apply names.
	osGroupSecurity  = "security"  // the security updates
	osGroupAll       = "all"       // everything but system and tailscale
	osGroupTailscale = "tailscale" // the plugin's package
	osGroupKernel    = "kernel"    // the kernel, where there is a way back

	// The kinds of a package.
	osKindSecurity  = "security"
	osKindRegular   = "regular"
	osKindSystem    = "system" // kernel, boot loader, firmware
	osKindTailscale = "tailscale"
	osKindKernel    = "kernel" // of the system kind, and installable here

	osRefreshDeadline = 10 * time.Minute
	osApplyDeadline   = 110 * time.Minute

	// Unpacked upgrades need room beside the downloads.
	osSpareBytes = 100 << 20

	refusalOSNeedsSystem = "os_needs_system"
	refusalOSNoFallback  = "os_no_fallback"
	refusalOSBootBack    = "os_boot_restored"
	refusalOSBroken      = "os_broken"
	refusalOSNothing     = "already_in_state"
)

// osSystemPatterns name kernel, boot loader and firmware, for every adapter at
// once: too many names held back is the safe side (ADR 0014 S6).
var osSystemPatterns = []string{
	"linux-image-*", "linux-base*", "linux-headers-*", "linux-modules-*", "linux-kbuild-*", "linux-firmware*",
	"linux-raspi*", "linux-generic*", "linux-virtual*", "raspi-firmware", "raspberrypi-bootloader", "raspberrypi-kernel*",
	"rpi-eeprom*", "firmware-*", "initramfs-tools*", "flash-kernel", "u-boot*", "grub*", "shim*", "piboot*",
}

type osPackage struct {
	Name  string `json:"name"`
	From  string `json:"from"` // empty: the package is new
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Bytes uint64 `json:"bytes"`
}

// osPlan is os-plan.json: what the system would update, as last seen.
type osPlan struct {
	V           int         `json:"v"`
	ID          string      `json:"id"`
	CheckedAt   string      `json:"checked_at"`
	RefreshedAt string      `json:"refreshed_at"` // empty: never, by Oarfish
	Incomplete  bool        `json:"incomplete"`   // a package source did not answer
	Broken      bool        `json:"broken"`       // dpkg has unfinished work
	Reboot      bool        `json:"reboot"`       // the system asks for a restart
	Boot        string      `json:"boot"`         // the way back for a kernel, see os_boot.go
	Total       int         `json:"total"`        // also those past the listed ones
	KeptBack    int         `json:"kept_back"`
	FreeBytes   uint64      `json:"free_bytes"`
	Packages    []osPackage `json:"packages"`
}

var (
	osInstLine = regexp.MustCompile(`^Inst ([a-z0-9][a-z0-9+.-]{0,99}(?::[a-z0-9-]{1,16})?) (?:\[([A-Za-z0-9.+:~-]{1,100})\] )?\(([A-Za-z0-9.+:~-]{1,100}) ([^()\[\]]{0,400})\[[a-z0-9-]{1,16}\]\)`)
	osURILine  = regexp.MustCompile(`^'[^' ]{1,512}' ([a-z0-9][a-z0-9+.-]{0,99})_[^ ]{1,200} ([0-9]{1,12}) `)
)

func osSystemName(name string) bool {
	base, _, _ := strings.Cut(name, ":")
	return slices.ContainsFunc(osSystemPatterns, func(p string) bool { ok, _ := path.Match(p, base); return ok })
}

func osKind(name, origin string) string {
	switch base, _, _ := strings.Cut(name, ":"); {
	case osSystemName(name):
		return osKindSystem
	case base == vendorPackage:
		return osKindTailscale
	case strings.Contains(strings.ToLower(origin), "-security"):
		return osKindSecurity
	}
	return osKindRegular
}

// parseOSSimulation reads `apt-get -s`. ok is false when an Inst line does not
// have the expected form: a plan must not leave one out.
func parseOSSimulation(out []byte) (pkgs []osPackage, removes, ok bool) {
	for line := range strings.Lines(string(out)) {
		if remvLine.MatchString(line) {
			removes = true
		}
		if !strings.HasPrefix(line, "Inst ") {
			continue
		}
		m := osInstLine.FindStringSubmatch(line)
		if m == nil {
			return nil, removes, false
		}
		pkgs = append(pkgs, osPackage{Name: m[1], From: m[2], To: m[3], Kind: osKind(m[1], m[4])})
	}
	return pkgs, removes, true
}

// keptBack counts the names under apt's heading for packages kept back.
func keptBack(out []byte) (n int) {
	in := false
	for line := range strings.Lines(string(out)) {
		switch {
		case strings.Contains(line, "have been kept back"):
			in = true
		case in && strings.HasPrefix(line, "  "):
			n += len(strings.Fields(line))
		default:
			in = false
		}
	}
	return n
}

func osPlanID(pkgs []osPackage) string {
	var b strings.Builder
	b.WriteString("oarfish-os-1\n")
	for _, p := range pkgs {
		b.WriteString(p.Name + " " + p.To + " " + p.Kind + "\n")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// osHost is the worker's view of the system for these three operations.
type osHost struct {
	packageHost
	dir string // the broker's state folder, where the plan is kept
	now func() time.Time
}

func (h osHost) read() (*osPlan, bool) {
	data, err := readBounded(filepath.Join(h.dir, osPlanFile), maxOSPlanFile)
	var p osPlan
	if err != nil || json.Unmarshal(data, &p) != nil || p.V != 1 {
		return nil, false
	}
	return &p, true
}

func (h osHost) write(p *osPlan) bool {
	data, err := json.Marshal(p)
	for err == nil && len(data) > maxOSPlanFile && len(p.Packages) > 0 {
		p.Packages = p.Packages[:len(p.Packages)*3/4]
		p.ID = osPlanID(p.Packages)
		data, err = json.Marshal(p)
	}
	return err == nil && writeFile(filepath.Join(h.dir, osPlanFile), data) == nil
}

// look simulates the upgrade and writes the plan. refreshedAt and incomplete
// describe the package lists it looked at.
func (h osHost) look(ctx context.Context, refreshedAt string, incomplete bool) string {
	out, exit, err := h.run(ctx, aptGet, []string{"-s", "--with-new-pkgs", "upgrade"})
	broken := !h.audit(ctx)
	p := &osPlan{V: 1, CheckedAt: h.now().UTC().Format(time.RFC3339), RefreshedAt: refreshedAt, Incomplete: incomplete, Broken: broken,
		Packages: []osPackage{}}
	switch {
	case lockHeld(out):
		return refusalOSBusy
	case (err != nil || exit != 0) && !broken:
		return refusalInstallFailed
	case err == nil && exit == 0:
		pkgs, _, ok := parseOSSimulation(out)
		if !ok {
			return refusalInstallFailed
		}
		slices.SortFunc(pkgs, func(a, b osPackage) int { return strings.Compare(a.Name, b.Name) })
		p.Total, p.KeptBack = len(pkgs), keptBack(out)
		// Past the bound, the security updates are the ones to keep.
		if len(pkgs) > maxOSPackages {
			slices.SortStableFunc(pkgs, func(a, b osPackage) int {
				return boolInt(b.Kind == osKindSecurity) - boolInt(a.Kind == osKindSecurity)
			})
			pkgs = pkgs[:maxOSPackages]
		}
		h.sizes(ctx, pkgs)
		p.Packages = append(p.Packages, pkgs...)
	}
	rootFree, ok1 := h.free(h.path("/"))
	varFree, ok2 := h.free(h.path("/var"))
	if !ok1 || !ok2 {
		return refusalHostUnknown
	}
	p.FreeBytes = min(rootFree, varFree)
	_, statErr := os.Lstat(h.path("/run/reboot-required"))
	p.Reboot = statErr == nil
	p.Boot = h.bootState()
	if installsKernel(p.Boot) {
		wired := h.wired()
		for i := range p.Packages {
			if k := &p.Packages[i]; k.Kind == osKindSystem && osCovered(p.Boot, k.Name, wired) {
				k.Kind = osKindKernel
			}
		}
	}
	// Raspberry Pi OS asks for no restart of its own.
	if p.Boot == bootDirect && !h.startsRunningKernel() {
		p.Reboot = true
	}
	p.ID = osPlanID(p.Packages)
	if !h.write(p) {
		return refusalHostUnknown
	}
	return refusalNone
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// sizes fills in the download size of each package; one that apt does not name
// (already downloaded, or not found) stays zero.
func (h osHost) sizes(ctx context.Context, pkgs []osPackage) {
	if len(pkgs) == 0 {
		return
	}
	args := []string{"--print-uris", "-qq", "-y", "install"}
	for _, p := range pkgs {
		args = append(args, p.Name+"="+p.To)
	}
	out, exit, err := h.run(ctx, aptGet, args)
	if err != nil || exit != 0 {
		return
	}
	size := map[string]uint64{}
	for line := range strings.Lines(string(out)) {
		if m := osURILine.FindStringSubmatch(line); m != nil {
			size[m[1]], _ = strconv.ParseUint(m[2], 10, 64)
		}
	}
	for i := range pkgs {
		base, _, _ := strings.Cut(pkgs[i].Name, ":")
		pkgs[i].Bytes = size[base]
	}
}

// refresh reads the system's package lists anew and looks. A source that does
// not answer leaves the others usable; the plan says that it is incomplete.
func (h osHost) refresh(ctx context.Context) string {
	h.phase("refreshing")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy
	}
	defer release()
	out, exit, err := h.run(ctx, aptGet, []string{"-o", "APT::Update::Error-Mode=any", "-o", "DPkg::Lock::Timeout=60", "update"})
	if lockHeld(out) {
		return refusalOSBusy
	}
	failed := err != nil || exit != 0
	at := h.now().UTC().Format(time.RFC3339)
	if failed {
		at = ""
		if old, ok := h.read(); ok {
			at = old.RefreshedAt
		}
	}
	h.phase("planning")
	return h.look(ctx, at, failed)
}

func inGroup(p osPackage, group string) bool {
	switch group {
	case osGroupSecurity:
		return p.Kind == osKindSecurity
	case osGroupAll:
		return p.Kind == osKindSecurity || p.Kind == osKindRegular
	case osGroupTailscale:
		return p.Kind == osKindTailscale
	case osGroupKernel:
		return p.Kind == osKindKernel
	}
	return false
}

// apply installs the packages of one group of the plan the person saw: exactly
// those versions, nothing removed, and nothing of the system kind. The group kernel
// takes of that kind what the hardware allows, checked again here.
func (h osHost) apply(ctx context.Context, planID, group string) string {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy
	}
	defer release()
	plan, ok := h.read()
	if !ok || plan.ID != planID || osPlanID(plan.Packages) != planID {
		return refusalPlanChanged
	}
	if !h.audit(ctx) {
		return refusalOSBroken
	}
	// The plan is not believed for this: the hardware is asked again.
	kernel, boot, wired := group == osGroupKernel, bootNone, false
	if kernel {
		if boot = h.bootState(); !installsKernel(boot) {
			return refusalOSNoFallback
		}
		wired = h.wired()
	}
	planned := map[string]osPackage{}
	var chosen []osPackage
	var download uint64
	for _, p := range plan.Packages {
		planned[p.Name] = p
		// A new package comes with what needs it, not by itself.
		if inGroup(p, group) && p.From != "" {
			chosen = append(chosen, p)
		}
	}
	if len(chosen) == 0 {
		return refusalOSNothing
	}
	h.phase("planning")
	install := []string{"--no-remove", "install"}
	for _, p := range chosen {
		install = append(install, p.Name+"="+p.To)
	}
	out, exit, err := h.run(ctx, aptGet, slices.Concat([]string{"-s"}, install))
	if lockHeld(out) {
		return refusalOSBusy
	}
	sim, removes, parsed := parseOSSimulation(out)
	if err != nil || exit != 0 || removes || !parsed || len(sim) == 0 {
		return refusalPlanChanged
	}
	for _, s := range sim {
		p, known := planned[s.Name]
		switch {
		case s.Kind == osKindSystem && !(kernel && osCovered(boot, s.Name, wired)):
			return refusalOSNeedsSystem
		case !known || p.To != s.To:
			return refusalPlanChanged
		}
		download += p.Bytes
	}
	rootFree, ok1 := h.free(h.path("/"))
	varFree, ok2 := h.free(h.path("/var"))
	if !ok1 || !ok2 {
		return refusalHostUnknown
	}
	if min(rootFree, varFree) < 3*download+osSpareBytes {
		return refusalNoSpace
	}
	// Naming a package marks it as wanted by hand; what was installed as a
	// dependency has to stay one.
	auto := map[string]bool{}
	out, exit, err = h.run(ctx, aptMark, []string{"showauto"})
	if err != nil || exit != 0 {
		return refusalHostUnknown
	}
	for _, n := range strings.Fields(string(out)) {
		auto[n] = true
	}

	switch {
	case kernel && boot == bootDirect:
		if refusal := h.keepBootFiles(); refusal != refusalNone {
			return refusal
		}
	case kernel && !h.writeBootCheck():
		return refusalHostUnknown
	}

	h.phase("installing")
	out, exit, err = h.run(ctx, aptGet, slices.Concat([]string{
		"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold",
		"-o", "DPkg::Lock::Timeout=60", "-y", "-q",
	}, install))
	locked := lockHeld(out)

	h.phase("verifying")
	var back []string
	for _, p := range chosen {
		base, _, _ := strings.Cut(p.Name, ":")
		if auto[p.Name] || auto[base] {
			back = append(back, p.Name)
		}
	}
	if len(back) > 0 {
		h.run(ctx, aptMark, append([]string{"auto"}, back...))
	}
	failed := err != nil || exit != 0
	// After an installation that failed, or left start files that do not
	// belong together, the kept ones go back before anybody restarts.
	if boot == bootDirect && !locked {
		if complete := h.bootFilesComplete(sim); failed || !complete {
			changed, ok := h.restoreBootFiles()
			switch {
			case changed && ok:
				h.look(ctx, plan.RefreshedAt, plan.Incomplete)
				return refusalOSBootBack
			case !complete:
				return refusalPartial
			}
		}
	}
	if h.look(ctx, plan.RefreshedAt, plan.Incomplete) != refusalNone {
		return refusalPartial
	}
	after, ok := h.read()
	if !ok {
		return refusalPartial
	}
	left := 0
	for _, p := range after.Packages {
		if was, chose := planned[p.Name]; chose && inGroup(was, group) && was.From != "" && p.To == was.To {
			left++
		}
	}
	switch {
	case failed && locked && left == len(chosen):
		return refusalOSBusy
	case failed && !after.Broken && left == len(chosen):
		return refusalInstallFailed
	case failed || after.Broken || left > 0:
		return refusalPartial
	case kernel && boot != bootDirect && slices.ContainsFunc(sim, isKernelImage) && after.Boot != bootWaiting:
		// The kernel is installed, but nothing waits to be tried.
		return refusalPartial
	}
	return refusalNone
}

// repair finishes what an interrupted installation left (dpkg --configure -a).
func (h osHost) repair(ctx context.Context) string {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy
	}
	defer release()
	h.phase("installing")
	out, exit, err := h.run(ctx, dpkgTool, []string{"--force-confdef", "--force-confold", "--configure", "-a"})
	if bytes.Contains(out, []byte("lock")) && exit != 0 && lockHeld(out) {
		return refusalOSBusy
	}
	failed := err != nil || exit != 0
	h.phase("verifying")
	refreshedAt, incomplete := "", false
	if old, ok := h.read(); ok {
		refreshedAt, incomplete = old.RefreshedAt, old.Incomplete
	}
	refusal := h.look(ctx, refreshedAt, incomplete)
	if failed || !h.audit(ctx) {
		return refusalPartial
	}
	return refusal
}

// runOS carries the three operations.
func runOS(h osHost, req request, res *result) {
	deadline := osRefreshDeadline
	if req.Op != opOSRefresh && req.Op != opOSCheck {
		deadline = osApplyDeadline
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	var refusal string
	switch req.Op {
	case opOSRefresh, opOSCheck:
		refusal = h.refresh(ctx)
	case opOSApply:
		refusal = h.apply(ctx, req.Plan, req.Group)
	case opOSRepair:
		refusal = h.repair(ctx)
	}
	res.Refusal = &refusal
}
