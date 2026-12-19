package main

import (
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestTailscaleKey: the compiled-in bytes are the vendor's key of ADR 0016 T1,
// by the fingerprint of its primary key.
func TestTailscaleKey(t *testing.T) {
	k := tailscaleKey
	// An old-format public key packet (tag 6) with a length of two bytes.
	if len(k) < 3 || k[0] != 0x99 {
		t.Fatalf("not a public key packet: %x", k[:3])
	}
	n := int(binary.BigEndian.Uint16(k[1:]))
	if 3+n > len(k) {
		t.Fatal("packet longer than the file")
	}
	sum := sha1.Sum(k[:3+n])
	if got := strings.ToUpper(hex.EncodeToString(sum[:])); got != "2596A99EAAB33821893C0A79458CA832957F5868" {
		t.Errorf("fingerprint %s", got)
	}
}

const (
	cleanStatus     = "Package: iptables\nStatus: install ok installed\nVersion: 1.8\n\n"
	installedStatus = cleanStatus + "Package: tailscale\nStatus: install ok installed\nVersion: 1.106.6\n\n"
	halfStatus      = cleanStatus + "Package: tailscale\nStatus: install ok half-configured\nVersion: 1.106.6\n\n"
	removedStatus   = cleanStatus + "Package: tailscale\nStatus: deinstall ok config-files\nVersion: 1.106.6\n\n"

	simulation = "Reading package lists...\nInst tailscale (1.106.6 Tailscale:pkgs.tailscale.com [arm64])\nInst iptables [1.8.9-2] (1.8.11-2 Debian:13/stable [arm64])\nConf iptables (1.8.11-2)\n"
	uris       = "'https://pkgs.tailscale.com/x.deb' tailscale_1.106.6_arm64.deb 37878594 MD5Sum:0\n'http://deb.example.invalid/i.deb' iptables_1.8.11_arm64.deb 1000 SHA256:0\n"
	showSizes  = "Package: iptables\nInstalled-Size: 2000\n\nPackage: tailscale\nInstalled-Size: 71926\n"
)

// fakeSystem is a temporary root with fake programs.
type fakeSystem struct {
	t    *testing.T
	root string
	h    packageHost

	calls  []string
	phases []string

	// What the fakes answer. A call that changes the system writes status.
	updateOut     string
	updateExit    int
	noIndex       bool
	simOut        string
	simExit       int
	installOut    string
	installExit   int
	installStatus string
	removeSim     string
	removeExit    int
	removeStatus  string
	auditOut      string
	unit          string
	free          uint64
	addresses     []netip.Addr
	rules         []uint32
}

func (f *fakeSystem) write(path, content string) {
	f.t.Helper()
	p := filepath.Join(f.root, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSystem) exists(path string) bool {
	_, err := os.Lstat(filepath.Join(f.root, path))
	return err == nil
}

func newFake(t *testing.T) *fakeSystem {
	t.Helper()
	f := &fakeSystem{t: t, root: t.TempDir(), simOut: simulation, installStatus: installedStatus,
		removeSim: "Remv tailscale [1.106.6]\n", removeStatus: removedStatus, unit: "active\n", free: 1 << 30}
	f.write("etc/os-release", "ID=debian\nVERSION_CODENAME=trixie\n")
	f.write("etc/apt/sources.list", "deb http://deb.example.invalid/debian trixie main\n")
	f.write("etc/apt/sources.list.d/raspi.sources", "Types: deb\n")
	f.write("var/lib/apt/lists/deb.example.invalid_dists_trixie_InRelease", "x")
	f.write("var/lib/apt/lists/lock", "")
	f.write("var/lib/dpkg/status", cleanStatus)
	f.write("proc/net/route", "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\n"+
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\n"+
		"eth0\t0001A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\n")
	f.write("proc/net/udp", "  sl  local_address rem_address\n   0: 00000000:0044 00000000:0000\n")
	f.write("sys/class/net/eth0/device/x", "")
	f.write("sys/class/net/lo/address", "")
	f.h = packageHost{root: f.root, stateDir: filepath.Join(f.root, "var/lib/oarfish-broker"), updateDir: filepath.Join(f.root, "var/lib/oarfish-update"),
		run:       f.run,
		addresses: func() ([]netip.Addr, bool) { return f.addresses, true },
		rules:     func() ([]uint32, bool) { return f.rules, true },
		free:      func(string) (uint64, bool) { return f.free, true },
		phase:     func(w string) { f.phases = append(f.phases, w) },
	}
	return f
}

// option returns the value of the -o option name.
func option(args []string, name string) string {
	for _, a := range args {
		if v, found := strings.CutPrefix(a, name+"="); found {
			return v
		}
	}
	return ""
}

func (f *fakeSystem) run(_ context.Context, path string, args []string) ([]byte, int, error) {
	f.calls = append(f.calls, path+" "+strings.Join(args, " "))
	switch {
	case path == dpkgTool:
		return []byte(f.auditOut), 0, nil
	case path == systemctl:
		return []byte(f.unit), 0, nil
	case path == aptCache:
		return []byte(showSizes), 0, nil
	case slices.Contains(args, "update"):
		if f.updateExit == 0 && !f.noIndex {
			lists := option(args, "Dir::State::lists")
			if lists == "" {
				lists = filepath.Join(f.root, "var/lib/apt/lists")
			}
			if err := os.WriteFile(filepath.Join(lists, sourceHost+"_stable_debian_dists_trixie_InRelease"), []byte("x"), 0o644); err != nil {
				f.t.Fatal(err)
			}
		}
		return []byte(f.updateOut), f.updateExit, nil
	case slices.Contains(args, "--print-uris"):
		return []byte(uris), 0, nil
	case slices.Contains(args, "-s") && (slices.Contains(args, "remove") || slices.Contains(args, "purge")):
		return []byte(f.removeSim), 0, nil
	case slices.Contains(args, "-s"):
		return []byte(f.simOut), f.simExit, nil
	case slices.Contains(args, "remove"), slices.Contains(args, "purge"):
		f.write("var/lib/dpkg/status", f.removeStatus)
		return nil, f.removeExit, nil
	case slices.Contains(args, "install"):
		f.write("var/lib/dpkg/status", f.installStatus)
		return []byte(f.installOut), f.installExit, nil
	}
	f.t.Fatalf("unexpected call %s %v", path, args)
	return nil, 1, errors.New("unexpected")
}

func (f *fakeSystem) planID() string {
	f.t.Helper()
	refusal, p := f.h.plan(context.Background())
	if refusal != refusalNone {
		f.t.Fatalf("plan: %s", refusal)
	}
	return p.ID
}

var absentPreflight = preflightID("package", "tailscale", "absent")

func TestPlan(t *testing.T) {
	f := newFake(t)
	f.write("etc/apt/sources.list.d/other-tailscale.list", "deb x\n")
	os.Remove(filepath.Join(f.root, "etc/apt/sources.list.d/other-tailscale.list"))
	refusal, p := f.h.plan(context.Background())
	if refusal != refusalNone {
		t.Fatal(refusal)
	}
	want := []planPackage{{Name: "iptables", Version: "1.8.11-2", Upgrade: true}, {Name: "tailscale", Version: "1.106.6"}}
	if !slices.Equal(p.Packages, want) || p.DownloadBytes != 37879594 || p.InstalledKiB != 73926 || p.FreeBytes != 1<<30 || p.Distribution != "debian trixie" || len(p.ID) != 64 {
		t.Errorf("plan %+v", p)
	}
	// Nothing of the system was written, and the plan's folder is gone.
	for _, path := range []string{"etc/apt/keyrings/oarfish-tailscale.gpg", "etc/apt/sources.list.d/oarfish-tailscale.list", "var/lib/oarfish-broker/apt"} {
		if f.exists(path) {
			t.Errorf("%s is left", path)
		}
	}
	if f.exists("var/lib/apt/lists/" + sourceHost + "_stable_debian_dists_trixie_InRelease") {
		t.Error("the plan wrote the system's lists")
	}
	// The refresh asks the vendor's source alone; the simulation knows the
	// system's sources.
	update, sim := f.calls[0], f.calls[1]
	for _, part := range []string{"Dir::Etc::sourceparts=-", "APT::Get::List-Cleanup=0", "APT::Update::Error-Mode=any", "APT::Sandbox::User=root", "Dir::State::lists=" + f.root} {
		if !strings.Contains(update, part) {
			t.Errorf("update without %s: %s", part, update)
		}
	}
	if !strings.Contains(sim, "Dir::Etc::sourcelist="+f.root+"/etc/apt/sources.list ") || !strings.Contains(sim, "--no-install-recommends install tailscale") {
		t.Errorf("simulation %s", sim)
	}
	if !slices.Equal(f.phases, []string{"checking", "refreshing", "planning"}) {
		t.Errorf("phases %v", f.phases)
	}
}

func TestPlanRefusals(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(f *fakeSystem)
		want  string
	}{
		{"no entry for this release", func(f *fakeSystem) { f.write("etc/os-release", "ID=ubuntu\nVERSION_CODENAME=jammy\n") }, refusalSourceUnknown},
		{"raspbian", func(f *fakeSystem) { f.write("etc/os-release", "ID=raspbian\nVERSION_CODENAME=trixie\n") }, refusalSourceUnknown},
		{"no os-release", func(f *fakeSystem) { os.Remove(filepath.Join(f.root, "etc/os-release")) }, refusalHostUnknown},
		{"already installed", func(f *fakeSystem) { f.write("var/lib/dpkg/status", installedStatus) }, refusalForeign},
		{"half installed", func(f *fakeSystem) { f.write("var/lib/dpkg/status", halfStatus) }, refusalForeign},
		{"a binary without a package", func(f *fakeSystem) { f.write("usr/bin/tailscale", "x") }, refusalForeign},
		{"a snap", func(f *fakeSystem) { f.write("snap/tailscale/x", "") }, refusalForeign},
		{"the vendor's own source", func(f *fakeSystem) { f.write("etc/apt/sources.list.d/tailscale.list", "deb x\n") }, refusalForeign},
		{"an own unit file", func(f *fakeSystem) { f.write("etc/systemd/system/tailscaled.service", "[Unit]\n") }, refusalForeign},
		{"the interface", func(f *fakeSystem) { f.write("sys/class/net/tailscale0/type", "65534") }, refusalForeign},
		{"an address in the range", func(f *fakeSystem) {
			f.addresses = []netip.Addr{netip.MustParseAddr("100.64.0.9")}
		}, refusalConflict},
		{"an address of the v6 range", func(f *fakeSystem) {
			f.addresses = []netip.Addr{netip.MustParseAddr("fd7a:115c:a1e0::9")}
		}, refusalConflict},
		{"a route in the range", func(f *fakeSystem) {
			f.write("proc/net/route", "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\neth0\t00004064\t00000000\t0001\t0\t0\t0\t0000C0FF\n")
		}, refusalConflict},
		{"the vendor's rules", func(f *fakeSystem) { f.rules = []uint32{0, 5270, 32766} }, refusalConflict},
		{"the port", func(f *fakeSystem) { f.write("proc/net/udp", "header\n 1: 00000000:A2A9 00000000:0000\n") }, refusalPortInUse},
		{"rules unknown", func(f *fakeSystem) { f.h.rules = func() ([]uint32, bool) { return nil, false } }, refusalHostUnknown},
		{"addresses unknown", func(f *fakeSystem) { f.h.addresses = func() ([]netip.Addr, bool) { return nil, false } }, refusalHostUnknown},
		{"package database unreadable", func(f *fakeSystem) { os.Remove(filepath.Join(f.root, "var/lib/dpkg/status")) }, refusalHostUnknown},
		{"source unreachable", func(f *fakeSystem) { f.updateExit = 100; f.updateOut = "E: Failed to fetch" }, refusalUnreachableS},
		{"no index after a quiet failure", func(f *fakeSystem) { f.noIndex = true }, refusalUnreachableS},
		{"another key", func(f *fakeSystem) { f.updateExit = 100; f.updateOut = "Missing key 1234, which is needed" }, refusalKeyMismatch},
		{"apt is busy", func(f *fakeSystem) { f.updateExit = 100; f.updateOut = "E: Could not get lock /var/lib/dpkg/lock" }, refusalOSBusy},
		{"would remove", func(f *fakeSystem) { f.simOut = simulation + "Remv network-manager [1.0]\n" }, refusalInstallFailed},
		{"unreadable simulation", func(f *fakeSystem) { f.simOut = "Inst ??? (\n" }, refusalInstallFailed},
		{"simulation without the package", func(f *fakeSystem) { f.simOut = "Inst iptables (1.8 x)\n" }, refusalInstallFailed},
		{"too little space", func(f *fakeSystem) { f.free = 3*37879594 - 1 }, refusalNoSpace},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			c.setup(f)
			refusal, p := f.h.plan(context.Background())
			if refusal != c.want || p != nil {
				t.Errorf("%s %v, want %s", refusal, p, c.want)
			}
			if f.exists("var/lib/oarfish-broker/apt") {
				t.Error("the plan's folder is left")
			}
		})
	}
}

// TestRemovedBeforeIsNotForeign: what a removal leaves behind does not stop
// the next installation.
func TestRemovedBeforeIsNotForeign(t *testing.T) {
	f := newFake(t)
	f.write("var/lib/dpkg/status", removedStatus)
	f.write("var/lib/tailscale/tailscaled.state", "x")
	if err := os.MkdirAll(filepath.Join(f.root, "etc/systemd/system"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/null", filepath.Join(f.root, "etc/systemd/system/tailscaled.service")); err != nil {
		t.Fatal(err)
	}
	f.planID()
}

func TestInstall(t *testing.T) {
	f := newFake(t)
	id := f.planID()
	f.calls, f.phases = nil, nil
	if got := f.h.install(context.Background(), id, absentPreflight); got != refusalNone {
		t.Fatal(got)
	}
	source, err := os.ReadFile(filepath.Join(f.root, "etc/apt/sources.list.d/oarfish-tailscale.list"))
	if want := "deb [arch=arm64 signed-by=/etc/apt/keyrings/oarfish-tailscale.gpg] https://pkgs.tailscale.com/stable/debian trixie main\n"; err != nil || string(source) != want {
		t.Errorf("source %q %v", source, err)
	}
	key, err := os.ReadFile(filepath.Join(f.root, "etc/apt/keyrings/oarfish-tailscale.gpg"))
	if err != nil || !slices.Equal(key, tailscaleKey) {
		t.Error("key file differs")
	}
	i := slices.IndexFunc(f.calls, func(c string) bool { return strings.HasSuffix(c, "install tailscale=1.106.6") })
	if i < 0 || !strings.Contains(f.calls[i], "--no-install-recommends --no-remove") {
		t.Errorf("install call: %v", f.calls)
	}
	if !slices.Equal(f.phases, []string{"checking", "refreshing", "planning", "installing", "verifying"}) {
		t.Errorf("phases %v", f.phases)
	}
}

// The class holds no capability: apt's partial folders of the system belong to
// its download user and cannot be written. Every step that downloads works in
// Oarfish's own folders.
func TestInstallDownloadsIntoOwnFolders(t *testing.T) {
	f := newFake(t)
	id := f.planID()
	f.calls = nil
	if got := f.h.install(context.Background(), id, absentPreflight); got != refusalNone {
		t.Fatal(got)
	}
	work := filepath.Join(f.h.stateDir, "apt")
	seen := 0
	for _, c := range f.calls {
		if !strings.HasSuffix(c, " update") && !strings.Contains(c, " -y -q ") {
			continue
		}
		seen++
		for _, o := range []string{"Dir::State::lists=" + work + "/lists/", "Dir::Cache=" + work + "/cache/"} {
			if !strings.Contains(c, o) {
				t.Errorf("%s missing in %s", o, c)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d downloading calls: %v", seen, f.calls)
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Error("the work folder is left")
	}
}

func TestInstallCases(t *testing.T) {
	for _, c := range []struct {
		name    string
		setup   func(f *fakeSystem)
		want    string
		kept    bool // Oarfish's files stay
		changed bool // the install call ran
	}{
		{"plan changed", func(f *fakeSystem) { f.simOut = strings.Replace(simulation, "1.106.6", "1.108.0", 1) }, refusalPlanChanged, false, false},
		{"host changed", func(f *fakeSystem) { f.write("usr/bin/tailscale", "x") }, refusalForeign, false, false},
		{"apt fails, nothing installed", func(f *fakeSystem) { f.installExit, f.installStatus = 100, cleanStatus }, refusalInstallFailed, false, true},
		{"the lock is held", func(f *fakeSystem) {
			f.installExit, f.installStatus, f.installOut = 100, cleanStatus, "E: Could not get lock /var/lib/dpkg/lock-frontend"
		}, refusalOSBusy, false, true},
		{"half installed", func(f *fakeSystem) { f.installExit, f.installStatus = 100, halfStatus }, refusalPartial, true, true},
		{"audit not clean", func(f *fakeSystem) { f.auditOut = "The following packages are only half configured\n" }, refusalPartial, true, true},
		{"daemon not active", func(f *fakeSystem) { f.unit = "failed\n" }, refusalPartial, true, true},
		{"source unreachable", func(f *fakeSystem) { f.updateExit = 100 }, refusalUnreachableS, false, false},
		{"key mismatch", func(f *fakeSystem) { f.updateExit, f.updateOut = 100, "NO_PUBKEY 1234" }, refusalKeyMismatch, false, false},
		{"no space", func(f *fakeSystem) { f.free = 1 }, refusalNoSpace, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			id := f.planID()
			f.calls = nil
			c.setup(f)
			if got := f.h.install(context.Background(), id, absentPreflight); got != c.want {
				t.Fatalf("%s, want %s", got, c.want)
			}
			for _, p := range []string{"etc/apt/keyrings/oarfish-tailscale.gpg", "etc/apt/sources.list.d/oarfish-tailscale.list"} {
				if f.exists(p) != c.kept {
					t.Errorf("%s present %v, want %v", p, !c.kept, c.kept)
				}
			}
			if !c.kept && f.exists("var/lib/apt/lists/"+sourceHost+"_stable_debian_dists_trixie_InRelease") {
				t.Error("the vendor's index is left")
			}
			ran := slices.ContainsFunc(f.calls, func(c string) bool { return strings.Contains(c, " -y -q ") })
			if ran != c.changed {
				t.Errorf("install ran %v: %v", ran, f.calls)
			}
		})
	}
	f := newFake(t)
	if got := f.h.install(context.Background(), f.planID(), strings.Repeat("0", 64)); got != refusalHostChanged {
		t.Errorf("preflight: %s", got)
	}
}

// TestUpdateLock: no package operation while the update helper holds its
// lock or a transaction is unfinished.
func TestUpdateLock(t *testing.T) {
	f := newFake(t)
	f.write("var/lib/oarfish-update/state.json", `{"schema_version":1,"transaction":{"phase":"switching"}}`)
	if refusal, _ := f.h.plan(context.Background()); refusal != refusalOSBusy {
		t.Errorf("unfinished transaction: %s", refusal)
	}
	f.write("var/lib/oarfish-update/state.json", `{"schema_version":1,"transaction":{"phase":"committed"}}`)
	fd, err := openDir(f.h.updateDir)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if got := f.h.install(context.Background(), strings.Repeat("0", 64), absentPreflight); got != refusalOSBusy {
		t.Errorf("held lock: %s", got)
	}
	if got, _ := f.h.remove(context.Background(), ""); got != refusalOSBusy {
		t.Errorf("remove with held lock: %s", got)
	}
	if len(f.calls) != 0 {
		t.Errorf("a program ran: %v", f.calls)
	}
}

func TestRemove(t *testing.T) {
	managed := preflightID("package", "tailscale", "managed")
	setup := func() *fakeSystem {
		f := newFake(t)
		f.write("var/lib/dpkg/status", installedStatus)
		f.write("etc/apt/keyrings/oarfish-tailscale.gpg", "k")
		f.write("etc/apt/sources.list.d/oarfish-tailscale.list", "deb\n")
		f.write("var/lib/apt/lists/"+sourceHost+"_x_InRelease", "x")
		f.write("var/lib/tailscale/tailscaled.state", "x")
		return f
	}
	f := setup()
	if got, failed := f.h.remove(context.Background(), managed); got != refusalNone || failed {
		t.Fatal(got, failed)
	}
	if f.exists("etc/apt/keyrings/oarfish-tailscale.gpg") || f.exists("etc/apt/sources.list.d/oarfish-tailscale.list") || f.exists("var/lib/apt/lists/"+sourceHost+"_x_InRelease") {
		t.Error("Oarfish's files are left")
	}
	if !f.exists("var/lib/tailscale/tailscaled.state") || !f.exists("var/lib/apt/lists/deb.example.invalid_dists_trixie_InRelease") {
		t.Error("the daemon's state or another index is gone")
	}
	for _, c := range f.calls {
		if strings.Contains(c, "purge") {
			t.Errorf("purge: %s", c)
		}
	}
	for _, c := range []struct {
		name  string
		setup func(f *fakeSystem)
		want  string
		fail  bool
	}{
		{"not installed", func(f *fakeSystem) { f.write("var/lib/dpkg/status", cleanStatus) }, refusalHostChanged, false},
		{"something else would go", func(f *fakeSystem) { f.removeSim = "Remv tailscale [1]\nRemv other [1]\n" }, refusalNone, true},
		{"apt fails", func(f *fakeSystem) { f.removeExit, f.removeStatus = 100, installedStatus }, refusalNone, true},
		{"audit not clean", func(f *fakeSystem) { f.auditOut = "x\n" }, refusalPartial, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := setup()
			c.setup(f)
			got, failed := f.h.remove(context.Background(), managed)
			if got != c.want || failed != c.fail {
				t.Errorf("%s %v, want %s %v", got, failed, c.want, c.fail)
			}
		})
	}
}

// TestPackageRequest: the worker takes a package operation from its request
// file and answers in the fixed members.
func TestPackageRequest(t *testing.T) {
	f := newFake(t)
	const otherCID = "bbbbbbbbbbbbbbbb"
	dir := rig(t)
	putRequest(t, dir, testCID, `{"v":1,"op":"tailscale.plan","class":"packages","correlation_id":"`+testCID+`"}`, 0o600)
	f.h.stateDir = dir
	if code := run([]string{"packages"}, dir, "", vendor{}, f.h, time.Now, os.Stderr); code != exitOK {
		t.Fatal(code)
	}
	data, err := os.ReadFile(filepath.Join(dir, resultsOut, testCID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(data, &m) != nil || len(m) != 9 || m["plan"] == nil || string(m["refusal"]) != `"none"` {
		t.Errorf("result %s", data)
	}
	if phase, err := os.ReadFile(filepath.Join(dir, resultsOut, testCID+".phase")); err != nil || string(phase) != "planning" {
		t.Errorf("phase %q %v", phase, err)
	}
	// The members of the request are per operation.
	for _, body := range []string{
		`{"v":1,"op":"tailscale.plan","class":"packages","correlation_id":"` + otherCID + `","preflight":"` + absentPreflight + `"}`,
		`{"v":1,"op":"tailscale.install","class":"packages","correlation_id":"` + otherCID + `","preflight":"` + absentPreflight + `"}`,
		`{"v":1,"op":"tailscale.remove","class":"packages","correlation_id":"` + otherCID + `","preflight":"` + absentPreflight + `","plan":"` + absentPreflight + `"}`,
	} {
		putRequest(t, dir, otherCID, body, 0o600)
		if code := run([]string{"packages"}, dir, "", vendor{}, f.h, time.Now, os.Stderr); code != exitNoRequest {
			t.Errorf("%s: %d", body, code)
		}
	}
}

// FuzzParseSimulation: what apt prints is untrusted. Nothing panics, and what
// is accepted is bounded, holds the vendor's package and has plain names.
func FuzzParseSimulation(f *testing.F) {
	f.Add([]byte(simulation))
	f.Add([]byte("Inst tailscale (1.0 x)\nRemv a [1]\n"))
	f.Add([]byte("Inst a [] ((\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		pkgs, ok := parseSimulation(data)
		parseSizes(data)
		parseInstalledSizes(data)
		removals(data)
		if !ok {
			return
		}
		if len(pkgs) > maxPlanPackages || !slices.ContainsFunc(pkgs, func(p planPackage) bool { return p.Name == vendorPackage }) {
			t.Fatalf("accepted %+v", pkgs)
		}
		for _, p := range pkgs {
			if p.Name == "" || len(p.Name) > 64 || p.Version == "" || len(p.Version) > 64 || strings.ContainsAny(p.Name+p.Version, " \n\"\\<>") {
				t.Fatalf("package %+v", p)
			}
		}
	})
}

// A complete removal takes the package, the vendor's source and key, Oarfish's
// files and the daemon's state, whoever set it up.
func TestPurge(t *testing.T) {
	left := []string{"etc/apt/sources.list.d/tailscale.list", "usr/share/keyrings/tailscale-archive-keyring.gpg",
		"etc/apt/sources.list.d/oarfish-tailscale.list", "var/lib/tailscale/tailscaled.state", "etc/default/tailscaled"}
	setup := func() *fakeSystem {
		f := newFake(t)
		f.write("var/lib/dpkg/status", installedStatus)
		f.write("var/lib/dpkg/info/tailscale-archive-keyring.list", "")
		for _, p := range left {
			f.write(p, "x")
		}
		f.removeSim = "Purg tailscale [1.106.6]\nPurg tailscale-archive-keyring [1.35]\n"
		return f
	}
	for _, state := range []string{"foreign", "in_use", "managed"} {
		f := setup()
		if got, failed := f.h.purge(context.Background(), preflightID("package", "tailscale", state)); got != refusalNone || failed {
			t.Fatalf("%s: %s %v", state, got, failed)
		}
		for _, p := range left {
			if f.exists(p) {
				t.Errorf("%s: %s is left", state, p)
			}
		}
	}
	f := setup()
	if got, _ := f.h.purge(context.Background(), absentPreflight); got != refusalHostChanged {
		t.Errorf("another state: %s", got)
	}
	// Anything else that would go stops the removal before it starts.
	f = setup()
	f.removeSim += "Remv something-else [1]\n"
	if _, failed := f.h.purge(context.Background(), preflightID("package", "tailscale", "foreign")); !failed || !f.exists(left[0]) {
		t.Error("another package would have gone")
	}
}
