package main

// tailscale.plan, tailscale.install and tailscale.remove (G9.2, ADR 0016 T1,
// T2, T5, T9), class packages. The package, its source and its key are
// compiled in; a request brings only two ids of 64 hexadecimal digits. Every
// program is run by its absolute path with a fixed argument list and a fixed
// environment; no shell. What the programs print is untrusted: bounded, read
// for the few facts below, and never passed on.

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// tailscaleKey is the vendor's signing key, fingerprint
// 2596A99EAAB33821893C0A79458CA832957F5868 (TestTailscaleKey).
//
//go:embed tailscale-archive-keyring.gpg
var tailscaleKey []byte

const (
	keyPath    = "/etc/apt/keyrings/oarfish-tailscale.gpg"
	sourcePath = "/etc/apt/sources.list.d/oarfish-tailscale.list"
	sourceHost = "pkgs.tailscale.com"
	sourceURL  = "https://" + sourceHost + "/stable/"

	aptGet    = "/usr/bin/apt-get"
	aptCache  = "/usr/bin/apt-cache"
	dpkgTool  = "/usr/bin/dpkg"
	systemctl = "/usr/bin/systemctl"

	vendorUnit    = "tailscaled.service"
	vendorPackage = "tailscale"
	daemonPort    = "A2A9" // 41641, the package's default

	planDeadline    = 2 * time.Minute
	installDeadline = 15 * time.Minute
	removeDeadline  = 5 * time.Minute

	maxProgramOutput = 1 << 20
	maxPlanPackages  = 16
	maxListsCopy     = 1 << 30

	refusalSourceUnknown = "package_source_unknown"
	refusalUnreachableS  = "source_unreachable"
	refusalKeyMismatch   = "package_key_mismatch"
	refusalNoSpace       = "not_enough_space"
	refusalOSBusy        = "os_busy"
	refusalForeign       = "host_foreign_present"
	refusalConflict      = "host_provider_conflict"
	refusalPortInUse     = "host_port_in_use"
	refusalHostUnknown   = "host_unknown"
	refusalHostChanged   = "host_changed"
	refusalPlanChanged   = "plan_changed"
	refusalInstallFailed = "package_install_failed"
	refusalPartial       = "partial"
)

// packageSources is the package table of T1: per os-release ID and
// VERSION_CODENAME the family path of the vendor's repository. The raspbian
// path is never used: it belongs to the 32-bit port.
var packageSources = map[[2]string]string{
	{"debian", "bookworm"}: "debian",
	{"debian", "trixie"}:   "debian",
	{"ubuntu", "noble"}:    "ubuntu",
	{"ubuntu", "resolute"}: "ubuntu",
}

// programEnv is the whole environment of a program: the maintainer scripts
// need a search path.
var programEnv = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive"}

// planPackage is one package the installation adds or upgrades.
type planPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Upgrade bool   `json:"upgrade"`
}

// packagePlan is what tailscale.plan answers.
type packagePlan struct {
	ID            string        `json:"id"`
	Distribution  string        `json:"distribution"` // family and codename
	Packages      []planPackage `json:"packages"`
	DownloadBytes uint64        `json:"download_bytes"`
	InstalledKiB  uint64        `json:"installed_kib"`
	FreeBytes     uint64        `json:"free_bytes"`
}

// packageHost is how the worker reaches the system. The production value is
// made of the constants; the tests use a temporary root and fake programs.
type packageHost struct {
	root      string // "" in production
	stateDir  string
	updateDir string
	run       func(ctx context.Context, path string, args []string) (out []byte, exit int, err error)
	addresses func() ([]netip.Addr, bool)
	rules     func() ([]uint32, bool)
	free      func(path string) (uint64, bool)
	phase     func(word string)
	// answers starts a program and answers only its standard output, for a
	// program whose answer is parsed; nil is run.
	answers func(context.Context, string, []string) ([]byte, int, error)
	// own gives the addresses of this machine; nil is the system's.
	own func() ([]netip.Addr, bool)
	// secretEvery: how often an app's log is read for its first password.
	secretEvery time.Duration
	// userRun starts a program as another user; nil is runAsUser.
	// answersHTTP asks an app on this hardware for a page.
	answersHTTP func(ctx context.Context, port int, path string) bool
	// pause between the tries to reach an app's store; tests use a short one.
	pause time.Duration
	// now is the clock; nil is time.Now. The one-time code of the second
	// factor of publishing is checked against it.
	now func() time.Time
	// talk runs the engine with an input and keeps its errors apart; nil in
	// tests that do not look at them.
	talk engineTalk
	// newSetupToken makes the ownership token of one app setup; nil uses the
	// cryptographic random generator. Tests use a fixed token.
	newSetupToken func() (string, error)
	// arch is this hardware's architecture; "" is the program's own.
	arch    string
	userRun func(uid, gid uint32) func(context.Context, string, []string) ([]byte, int, error)
	// logs answers the end of what a program writes, for containers.logs.
	logs engineLogs
}

type engineLogs func(ctx context.Context, path string, args []string) (end []byte, cut bool, exit int, err error)

func (h packageHost) path(p string) string { return h.root + p }

// clock answers the time now (the field now, or the system clock).
func (h packageHost) clock() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

// ---- the three operations -------------------------------------------------

// plan reads the facts, fetches the vendor's index into a folder of its own
// and simulates the installation. It writes nothing outside the broker's
// state folder and removes that folder again.
func (h packageHost) plan(ctx context.Context) (refusal string, plan *packagePlan) {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy, nil
	}
	defer release()
	family, codename, refusal := h.source()
	if refusal != "" {
		return refusal, nil
	}
	if refusal := h.installable(); refusal != "" {
		return refusal, nil
	}

	work := filepath.Join(h.stateDir, "apt")
	os.RemoveAll(work)
	defer os.RemoveAll(work)
	opts, vendorOnly, err := h.prepare(work, family, codename)
	if err != nil {
		return refusalHostUnknown, nil
	}
	h.phase("refreshing")
	if refusal := h.update(ctx, slices.Concat(opts, vendorOnly), filepath.Join(work, "lists")); refusal != "" {
		return refusal, nil
	}
	h.phase("planning")
	p, refusal := h.simulate(ctx, opts, family, codename)
	if refusal != "" {
		return refusal, nil
	}
	if p.FreeBytes < 3*p.DownloadBytes {
		return refusalNoSpace, nil
	}
	return refusalNone, p
}

// install reads the vendor's index again, simulates, compares with the plan
// and installs. It works in folders of its own, as plan does: the class holds
// no capability, and the system's partial folders belong to apt's download
// user, so root cannot write into them. When nothing was installed, Oarfish's
// two files are taken back.
func (h packageHost) install(ctx context.Context, planID, preflight string) (refusal string) {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy
	}
	defer release()
	family, codename, refusal := h.source()
	if refusal != "" {
		return refusal
	}
	if refusal := h.installable(); refusal != "" {
		return refusal
	}
	if preflightID("package", vendorPackage, "absent") != preflight {
		return refusalHostChanged
	}
	work := filepath.Join(h.stateDir, "apt")
	os.RemoveAll(work)
	defer os.RemoveAll(work)
	opts, vendorOnly, err := h.prepare(work, family, codename)
	if err != nil {
		return refusalHostUnknown
	}
	if err := h.writeSource(family, codename); err != nil {
		h.dropSource()
		return refusalHostUnknown
	}
	installed := false
	defer func() {
		if !installed {
			h.dropSource()
		}
	}()

	h.phase("refreshing")
	if refusal := h.update(ctx, slices.Concat(opts, vendorOnly), filepath.Join(work, "lists")); refusal != "" {
		return refusal
	}
	h.phase("planning")
	p, refusal := h.simulate(ctx, opts, family, codename)
	switch {
	case refusal != "":
		return refusal
	case p.ID != planID:
		return refusalPlanChanged
	case p.FreeBytes < 3*p.DownloadBytes:
		return refusalNoSpace
	}
	version := ""
	for _, pkg := range p.Packages {
		if pkg.Name == vendorPackage {
			version = pkg.Version
		}
	}

	h.phase("installing")
	out, exit, err := h.run(ctx, aptGet, slices.Concat(opts, []string{
		"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold",
		"-o", "DPkg::Lock::Timeout=60", "-y", "-q", "--no-install-recommends", "--no-remove",
		"install", vendorPackage + "=" + version,
	}))
	h.phase("verifying")
	present, whole, known := h.packageState()
	installed = present || !known
	switch {
	case (err != nil || exit != 0) && !installed && lockHeld(out):
		return refusalOSBusy
	case !installed:
		return refusalInstallFailed
	case err != nil || exit != 0 || !whole || !h.audit(ctx) || !h.unitActive(ctx):
		return refusalPartial
	}
	return refusalNone
}

// remove removes the package, never purges it, and takes back Oarfish's two
// files when the package is gone. The daemon's state stays.
func (h packageHost) remove(ctx context.Context, preflight string) (refusal string, failed bool) {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy, false
	}
	defer release()
	present, _, known := h.packageState()
	switch {
	case !known:
		return refusalHostUnknown, false
	case !present || preflightID("package", vendorPackage, "managed") != preflight:
		return refusalHostChanged, false
	}
	// Nothing but the one package may go: what depends on it stays the
	// person's decision.
	out, exit, err := h.run(ctx, aptGet, []string{"-s", "-o", "APT::Sandbox::User=root", "remove", vendorPackage})
	if err != nil || exit != 0 || !slices.Equal(removals(out), []string{vendorPackage}) {
		return refusalNone, true
	}
	h.phase("removing")
	out, exit, err = h.run(ctx, aptGet, []string{"-o", "APT::Sandbox::User=root", "-o", "DPkg::Lock::Timeout=60", "-y", "-q", "remove", vendorPackage})
	h.phase("verifying")
	present, _, known = h.packageState()
	switch {
	case !known:
		return refusalPartial, false
	case present && lockHeld(out):
		return refusalOSBusy, false
	case present:
		return refusalNone, true
	}
	h.dropSource()
	// A Tailscale that was taken over came with the vendor's source file; left
	// behind, it would refuse the next installation.
	for _, p := range vendorFiles[:2] {
		os.Remove(h.path(p))
	}
	if err != nil || exit != 0 || !h.audit(ctx) {
		return refusalPartial, false
	}
	return refusalNone, false
}

// What a complete removal deletes besides the packages: the vendor's source
// and key as the vendor's own instructions place them, and what the daemon and
// its package leave behind. Every path is compiled in.
var (
	vendorFiles = []string{"/etc/apt/sources.list.d/tailscale.list", "/etc/apt/sources.list.d/tailscale.sources",
		"/usr/share/keyrings/tailscale-archive-keyring.gpg", "/etc/default/tailscaled"}
	vendorFolders = []string{"/var/lib/tailscale", "/var/cache/tailscale"}
)

const vendorKeyring = "tailscale-archive-keyring"

// purge removes a Tailscale completely, whoever set it up: the package and the
// vendor's keyring package, the vendor's source and key, Oarfish's two files
// and the daemon's state. The next installation starts like the first one. The
// preflight id names the state the person confirmed.
func (h packageHost) purge(ctx context.Context, preflight string) (refusal string, failed bool) {
	h.phase("checking")
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy, false
	}
	defer release()
	present, _, known := h.packageState()
	switch {
	case !known:
		return refusalHostUnknown, false
	case !present || !slices.ContainsFunc([]string{"foreign", "in_use", "managed"}, func(state string) bool {
		return preflightID("package", vendorPackage, state) == preflight
	}):
		return refusalHostChanged, false
	}
	packages := []string{vendorPackage}
	if _, err := os.Lstat(h.path("/var/lib/dpkg/info/" + vendorKeyring + ".list")); err == nil {
		packages = append(packages, vendorKeyring)
	}
	// Nothing but these packages may go.
	sandbox := []string{"-o", "APT::Sandbox::User=root"}
	out, exit, err := h.run(ctx, aptGet, slices.Concat(sandbox, []string{"-s", "purge"}, packages))
	gone := removals(out)
	if err != nil || exit != 0 || !slices.Contains(gone, vendorPackage) ||
		slices.ContainsFunc(gone, func(n string) bool { return !slices.Contains(packages, n) }) {
		return refusalNone, true
	}
	h.phase("removing")
	out, exit, err = h.run(ctx, aptGet, slices.Concat(sandbox, []string{"-o", "DPkg::Lock::Timeout=60", "-y", "-q", "purge"}, packages))
	h.phase("verifying")
	present, _, known = h.packageState()
	switch {
	case !known:
		return refusalPartial, false
	case present && lockHeld(out):
		return refusalOSBusy, false
	case present:
		return refusalNone, true
	}
	left := false
	for _, p := range vendorFiles {
		if rerr := os.Remove(h.path(p)); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			left = true
		}
	}
	for _, p := range vendorFolders {
		if os.RemoveAll(h.path(p)) != nil {
			left = true
		}
	}
	h.dropSource()
	if left || err != nil || exit != 0 || !h.audit(ctx) {
		return refusalPartial, false
	}
	return refusalNone, false
}

// ---- the source and its files ---------------------------------------------

// source finds the entry of the package table for this system.
func (h packageHost) source() (family, codename, refusal string) {
	data, err := readBounded(h.path("/etc/os-release"), 64<<10)
	if err != nil {
		return "", "", refusalHostUnknown
	}
	var id string
	for line := range strings.Lines(string(data)) {
		k, v, _ := strings.Cut(strings.TrimRight(line, "\n"), "=")
		v = strings.Trim(v, `"'`)
		switch k {
		case "ID":
			id = v
		case "VERSION_CODENAME":
			codename = v
		}
	}
	family, ok := packageSources[[2]string{id, codename}]
	if !ok {
		return "", "", refusalSourceUnknown
	}
	return family, codename, ""
}

func sourceLine(key, family, codename string) string {
	return "deb [arch=arm64 signed-by=" + key + "] " + sourceURL + family + " " + codename + " main\n"
}

// writeSource writes Oarfish's key and source file.
func (h packageHost) writeSource(family, codename string) error {
	if err := os.MkdirAll(filepath.Dir(h.path(keyPath)), 0o755); err != nil {
		return err
	}
	if err := writeFile(h.path(keyPath), tailscaleKey); err != nil {
		return err
	}
	return writeFile(h.path(sourcePath), []byte(sourceLine(keyPath, family, codename)))
}

// dropSource takes back Oarfish's two files and the vendor's index in the
// system's lists.
func (h packageHost) dropSource() {
	os.Remove(h.path(sourcePath))
	os.Remove(h.path(keyPath))
	lists := h.path("/var/lib/apt/lists")
	ents, err := os.ReadDir(lists)
	if err != nil {
		return
	}
	for _, e := range ents {
		if !e.IsDir() && strings.HasPrefix(e.Name(), sourceHost+"_") {
			os.Remove(filepath.Join(lists, e.Name()))
		}
	}
}

// writeFile writes a file of mode 0644 atomically, whatever the umask is.
func writeFile(path string, data []byte) error {
	tmp := path + ".oarfish-tmp"
	os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	cherr := f.Chmod(0o644)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, cherr, serr, cerr); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// prepare makes the folder of the plan: its own lists (the system's lists
// linked in, without the vendor's), its own cache, and the system's source
// files with Oarfish's entry. opts are the options of every call; vendorOnly
// those that restrict the refresh to the vendor's source.
func (h packageHost) prepare(work, family, codename string) (opts, vendorOnly []string, err error) {
	lists, cache, parts := filepath.Join(work, "lists"), filepath.Join(work, "cache"), filepath.Join(work, "sources")
	for _, d := range []string{work, lists, filepath.Join(lists, "partial"), cache, filepath.Join(cache, "archives"), filepath.Join(cache, "archives", "partial"), parts} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, nil, err
		}
	}
	if err := linkLists(h.path("/var/lib/apt/lists"), lists); err != nil {
		return nil, nil, err
	}
	key, vendor := filepath.Join(work, "key.gpg"), filepath.Join(work, "vendor.list")
	line := []byte(sourceLine(key, family, codename))
	if err := errors.Join(writeFile(key, tailscaleKey), writeFile(vendor, line), writeFile(filepath.Join(parts, "oarfish-tailscale.list"), line)); err != nil {
		return nil, nil, err
	}
	system := h.path("/etc/apt/sources.list.d")
	ents, err := os.ReadDir(system)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	for _, e := range ents {
		n := e.Name()
		if !(strings.HasSuffix(n, ".list") || strings.HasSuffix(n, ".sources")) || strings.Contains(n, "tailscale") {
			continue
		}
		data, err := readBounded(filepath.Join(system, n), 64<<10)
		if err != nil {
			return nil, nil, err
		}
		if err := writeFile(filepath.Join(parts, n), data); err != nil {
			return nil, nil, err
		}
	}
	opts = []string{"-o", "APT::Sandbox::User=root",
		"-o", "Dir::State::lists=" + lists + "/", "-o", "Dir::Cache=" + cache + "/",
		"-o", "Dir::Etc::sourcelist=" + h.path("/etc/apt/sources.list"), "-o", "Dir::Etc::sourceparts=" + parts}
	vendorOnly = []string{"-o", "Dir::Etc::sourcelist=" + vendor, "-o", "Dir::Etc::sourceparts=-", "-o", "APT::Get::List-Cleanup=0"}
	return opts, vendorOnly, nil
}

// linkLists brings the system's index files into the plan's folder, as a hard
// link where the file system allows it, so that nothing is written twice.
// apt replaces an index file, it never changes one in place.
func linkLists(from, to string) error {
	ents, err := os.ReadDir(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var total int64
	for _, e := range ents {
		n := e.Name()
		if n == "lock" || strings.HasPrefix(n, sourceHost+"_") || !e.Type().IsRegular() {
			continue
		}
		if os.Link(filepath.Join(from, n), filepath.Join(to, n)) == nil {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			return err
		}
		if total += fi.Size(); total > maxListsCopy {
			return errors.New("package lists too large")
		}
		if err := copyFile(filepath.Join(from, n), filepath.Join(to, n)); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.OpenFile(from, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := io.Copy(out, in)
	return errors.Join(werr, out.Close())
}

// ---- apt ------------------------------------------------------------------

// update refreshes the vendor's index into lists and tells apart a source
// that cannot be reached from a signature that does not fit the key.
func (h packageHost) update(ctx context.Context, opts []string, lists string) (refusal string) {
	out, exit, err := h.run(ctx, aptGet, slices.Concat(opts, []string{"-o", "APT::Update::Error-Mode=any", "update"}))
	switch {
	case lockHeld(out):
		return refusalOSBusy
	case signatureRefused(out):
		return refusalKeyMismatch
	case err != nil || exit != 0:
		return refusalUnreachableS
	}
	ents, rerr := os.ReadDir(lists)
	if rerr != nil || !slices.ContainsFunc(ents, func(e fs.DirEntry) bool {
		return strings.HasPrefix(e.Name(), sourceHost+"_") && strings.HasSuffix(e.Name(), "Release")
	}) {
		return refusalUnreachableS
	}
	return ""
}

var (
	instLine = regexp.MustCompile(`^Inst ([a-z0-9][a-z0-9+.-]{0,63}) (\[[^\]]{0,80}\] )?\(([A-Za-z0-9.+:~-]{1,64}) `)
	remvLine = regexp.MustCompile(`^(?:Remv|Purg) ([a-z0-9][a-z0-9+.:-]{0,63}) `)
	uriLine  = regexp.MustCompile(`^'[^' ]{1,512}' [^ ]{1,256} ([0-9]{1,12}) `)
)

// parseSimulation reads the lines of `apt-get -s`: what would be installed or
// upgraded. ok is false when something would be removed, when nothing is
// named or too much, or when the vendor's package is not among them.
func parseSimulation(out []byte) (pkgs []planPackage, ok bool) {
	return parseSimulationFor(out, vendorPackage)
}

// parseSimulationFor is parseSimulation for the package want.
func parseSimulationFor(out []byte, want string) (pkgs []planPackage, ok bool) {
	found := false
	for line := range strings.Lines(string(out)) {
		if remvLine.MatchString(line) {
			return nil, false
		}
		if !strings.HasPrefix(line, "Inst ") {
			continue
		}
		m := instLine.FindStringSubmatch(line)
		if m == nil || len(pkgs) == maxPlanPackages {
			return nil, false
		}
		found = found || m[1] == want
		pkgs = append(pkgs, planPackage{Name: m[1], Version: m[3], Upgrade: m[2] != ""})
	}
	slices.SortFunc(pkgs, func(a, b planPackage) int { return strings.Compare(a.Name, b.Name) })
	return pkgs, found
}

func removals(out []byte) []string {
	names := []string{}
	for line := range strings.Lines(string(out)) {
		if m := remvLine.FindStringSubmatch(line); m != nil {
			names = append(names, m[1])
		}
	}
	return names
}

// parseSizes adds up the file sizes of `apt-get --print-uris`.
func parseSizes(out []byte) (total uint64) {
	for line := range strings.Lines(string(out)) {
		if m := uriLine.FindStringSubmatch(line); m != nil {
			n, _ := strconv.ParseUint(m[1], 10, 64)
			total += n
		}
	}
	return total
}

// parseInstalledSizes adds up the Installed-Size members (KiB) of
// `apt-cache show`.
func parseInstalledSizes(out []byte) (total uint64) {
	for line := range strings.Lines(string(out)) {
		if v, found := strings.CutPrefix(line, "Installed-Size: "); found {
			if n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 40); err == nil {
				total += n
			}
		}
	}
	return total
}

func planIdentity(family, codename string, pkgs []planPackage) string {
	var b strings.Builder
	b.WriteString("oarfish-plan-1\n" + family + "\n" + codename + "\n")
	for _, p := range pkgs {
		b.WriteString(p.Name + " " + p.Version + "\n")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// simulate is the plan of the installation as apt sees it now.
func (h packageHost) simulate(ctx context.Context, opts []string, family, codename string) (*packagePlan, string) {
	return h.simulateFor(ctx, opts, family, codename, []string{vendorPackage}, vendorPackage)
}

// simulateFor is the plan of the installation of names as apt sees it now; the
// package want has to be among what it adds.
func (h packageHost) simulateFor(ctx context.Context, opts []string, family, codename string, names []string, want string) (*packagePlan, string) {
	install := slices.Concat([]string{"--no-install-recommends", "install"}, names)
	out, exit, err := h.run(ctx, aptGet, slices.Concat(opts, []string{"-s"}, install))
	if lockHeld(out) {
		return nil, refusalOSBusy
	}
	if err != nil || exit != 0 {
		return nil, refusalInstallFailed
	}
	pkgs, ok := parseSimulationFor(out, want)
	if !ok {
		return nil, refusalInstallFailed
	}
	p := &packagePlan{ID: planIdentity(family, codename, pkgs), Distribution: family + " " + codename, Packages: pkgs}
	out, exit, err = h.run(ctx, aptGet, slices.Concat(opts, []string{"--print-uris", "-qq", "-y"}, install))
	if err != nil || exit != 0 {
		return nil, refusalInstallFailed
	}
	p.DownloadBytes = parseSizes(out)
	show := slices.Concat(opts, []string{"show"})
	for _, pkg := range pkgs {
		show = append(show, pkg.Name+"="+pkg.Version)
	}
	out, exit, err = h.run(ctx, aptCache, show)
	if err != nil || exit != 0 {
		return nil, refusalInstallFailed
	}
	p.InstalledKiB = parseInstalledSizes(out)
	rootFree, ok1 := h.free(h.path("/"))
	varFree, ok2 := h.free(h.path("/var"))
	if !ok1 || !ok2 {
		return nil, refusalHostUnknown
	}
	p.FreeBytes = min(rootFree, varFree)
	return p, ""
}

func lockHeld(out []byte) bool {
	return bytes.Contains(out, []byte("Could not get lock")) || bytes.Contains(out, []byte("Unable to acquire the dpkg"))
}

func signatureRefused(out []byte) bool {
	for _, s := range []string{"NO_PUBKEY", "BADSIG", "Missing key", "signature verification", "is not signed", "signatures were invalid", "invalid signature"} {
		if bytes.Contains(out, []byte(s)) {
			return true
		}
	}
	return false
}

func (h packageHost) audit(ctx context.Context) bool {
	out, exit, err := h.run(ctx, dpkgTool, []string{"--audit"})
	return err == nil && exit == 0 && len(bytes.TrimSpace(out)) == 0
}

func (h packageHost) unitActive(ctx context.Context) bool {
	out, exit, err := h.run(ctx, systemctl, []string{"is-active", vendorUnit})
	return err == nil && exit == 0 && string(bytes.TrimSpace(out)) == "active"
}

// packageState reads dpkg's status file: present is true when any part of the
// vendor's package is on the system (a removed package of which only the
// configuration stays is not), whole when it is installed completely.
func (h packageHost) packageState() (present, whole, known bool) {
	return h.packageStateOf(vendorPackage)
}

// packageStateOf is packageState for the package named.
func (h packageHost) packageStateOf(pkg string) (present, whole, known bool) {
	data, err := readBounded(h.path("/var/lib/dpkg/status"), 32<<20)
	if err != nil {
		return false, false, false
	}
	name := ""
	for line := range strings.Lines(string(data)) {
		line = strings.TrimRight(line, "\n")
		if v, found := strings.CutPrefix(line, "Package: "); found {
			name = v
		}
		if v, found := strings.CutPrefix(line, "Status: "); found && name == pkg {
			switch f := strings.Fields(v); {
			case len(f) != 3:
				return false, false, false
			case f[2] == "not-installed" || f[2] == "config-files":
				return false, false, true
			default:
				return true, f[1] == "ok" && f[2] == "installed", true
			}
		}
	}
	return false, false, true
}

// lockUpdate takes the shared lock of the update helper (ADR 0011 B6), so
// that no Oarfish update runs during a package operation and none starts
// during one.
func (h packageHost) lockUpdate() (release func(), ok bool) {
	l, ok := checkUpdate(h.updateDir)
	if !ok {
		return nil, false
	}
	return l.release, true
}

func readBounded(path string, max int64) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(data)) > max {
		return nil, errors.New("too large")
	}
	return data, nil
}
