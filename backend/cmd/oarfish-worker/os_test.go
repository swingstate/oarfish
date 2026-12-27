package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Lines as apt-get -s prints them (Ubuntu 24.04 and 26.04 observed in
// containers; the Debian and Raspberry Pi origins after their archives).
const osSim = `Reading package lists...
The following packages have been kept back:
  held-one held-two
The following packages will be upgraded:
  libc6 openssl
Inst libc6 [2.39-0ubuntu8.2] (2.39-0ubuntu8.14 Ubuntu:24.04/noble-updates, Ubuntu:24.04/noble-security [arm64])
Inst openssl [3.5.1-1] (3.5.1-1+deb13u1 Debian-Security:13/trixie-security [arm64]) []
Inst tzdata [2026a-1] (2026b-1 Debian:13/trixie [all])
Inst linux-image-rpi-v8 [1:6.12.47-1+rpt1] (1:6.12.56-1+rpt1 Raspberry Pi Foundation:stable [arm64])
Inst libnew (1.0 Debian:13/trixie [arm64])
Inst tailscale [1.90.0] (1.92.0 Tailscale:trixie [arm64])
Inst libgcc-s1:armhf [14.2.0-1] (14.2.0-2 Raspbian:stable [armhf]) [libstdc++6:armhf ]
Conf libc6 (2.39-0ubuntu8.14 Ubuntu:24.04/noble-updates [arm64])
`

func TestParseOSSimulation(t *testing.T) {
	pkgs, removes, ok := parseOSSimulation([]byte(osSim))
	if !ok || removes {
		t.Fatalf("ok %v removes %v", ok, removes)
	}
	want := map[string]string{"libc6": "security", "openssl": "security", "tzdata": "regular",
		"linux-image-rpi-v8": "system", "libnew": "regular", "tailscale": "tailscale", "libgcc-s1:armhf": "regular"}
	if len(pkgs) != len(want) {
		t.Fatalf("%d packages: %+v", len(pkgs), pkgs)
	}
	for _, p := range pkgs {
		if want[p.Name] != p.Kind {
			t.Errorf("%s is %s, want %s", p.Name, p.Kind, want[p.Name])
		}
		if (p.From == "") != (p.Name == "libnew") {
			t.Errorf("%s from %q", p.Name, p.From)
		}
	}
	if n := keptBack([]byte(osSim)); n != 2 {
		t.Errorf("kept back %d", n)
	}
	if _, _, ok := parseOSSimulation([]byte("Inst -oEvil [1] (2 a [arm64])\n")); ok {
		t.Error("a name starting with a dash was accepted")
	}
	if _, removes, _ := parseOSSimulation([]byte("Remv libc6 [1]\n")); !removes {
		t.Error("a removal was not seen")
	}
}

func TestOSSystemNames(t *testing.T) {
	for _, n := range []string{"linux-image-6.8.0-1020-raspi", "linux-raspi", "linux-firmware-raspi", "linux-modules-6.8.0",
		"raspi-firmware", "rpi-eeprom", "firmware-brcm80211", "initramfs-tools-core", "u-boot-rpi", "flash-kernel", "grub-efi-arm64"} {
		if !osSystemName(n) {
			t.Errorf("%s is not held back", n)
		}
	}
	for _, n := range []string{"linux-libc-dev", "systemd", "udev", "libc6", "openssl"} {
		if osSystemName(n) {
			t.Errorf("%s is held back", n)
		}
	}
}

// fakeApt is apt with a list of pending upgrades that an installation shortens.
type fakeApt struct {
	pending  map[string]string // name -> its Inst line
	pulls    map[string]string // name -> a name the installation brings along
	auto     []string
	calls    []string
	failList bool
}

func (f *fakeApt) run(_ context.Context, path string, args []string) ([]byte, int, error) {
	line := filepath.Base(path) + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	named := []string{}
	for _, a := range args {
		if n, _, ok := strings.Cut(a, "="); ok && !strings.Contains(n, "::") {
			named = append(named, n)
			if extra := f.pulls[n]; extra != "" {
				named = append(named, extra)
			}
		}
	}
	switch {
	case path == aptMark && args[0] == "showauto":
		return []byte(strings.Join(f.auto, "\n")), 0, nil
	case path == aptMark, path == dpkgTool:
		return nil, 0, nil
	case slices.Contains(args, "update"):
		if f.failList {
			return []byte("E: Failed to fetch"), 100, nil
		}
		return nil, 0, nil
	case slices.Contains(args, "--print-uris"):
		var out strings.Builder
		for _, n := range named {
			out.WriteString("'http://x/" + n + "' " + n + "_1_arm64.deb 1000 SHA256:00\n")
		}
		return []byte(out.String()), 0, nil
	case slices.Contains(args, "-s"):
		var out strings.Builder
		if slices.Contains(args, "upgrade") {
			for _, n := range sortedKeys(f.pending) {
				out.WriteString(f.pending[n])
			}
		} else {
			for _, n := range named {
				out.WriteString(f.pending[n])
			}
		}
		return []byte(out.String()), 0, nil
	default:
		for _, n := range named {
			delete(f.pending, n)
		}
		return nil, 0, nil
	}
}

func sortedKeys(m map[string]string) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func newFakeApt() *fakeApt {
	return &fakeApt{pending: map[string]string{
		"openssl":        "Inst openssl [1] (2 Debian-Security:13/trixie-security [arm64])\n",
		"tzdata":         "Inst tzdata [1] (2 Debian:13/trixie [all])\n",
		"raspi-firmware": "Inst raspi-firmware [1] (2 Raspberry Pi Foundation:stable [all])\n",
	}, auto: []string{"openssl"}}
}

func osTestHost(t *testing.T, f *fakeApt, free uint64) osHost {
	t.Helper()
	dir := t.TempDir()
	return osHost{packageHost: packageHost{root: t.TempDir(), updateDir: filepath.Join(dir, "none"), run: f.run,
		free: func(string) (uint64, bool) { return free, true }, phase: func(string) {}},
		dir: dir, now: func() time.Time { return time.Unix(1_800_000_000, 0) }}
}

func TestOSRefreshAndApplySecurity(t *testing.T) {
	f := newFakeApt()
	h := osTestHost(t, f, 1<<40)
	if got := h.refresh(context.Background()); got != refusalNone {
		t.Fatalf("refresh %q", got)
	}
	plan, ok := h.read()
	if !ok || plan.Total != 3 || plan.RefreshedAt == "" || plan.Incomplete {
		t.Fatalf("plan %+v", plan)
	}
	if fi, err := os.Stat(filepath.Join(h.dir, osPlanFile)); err != nil || fi.Size() == 0 {
		t.Fatal("no plan file")
	}
	f.calls = nil
	if got := h.apply(context.Background(), plan.ID, osGroupSecurity); got != refusalNone {
		t.Fatalf("apply %q", got)
	}
	var installed string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "apt-get -o Dpkg") {
			installed = c
		}
	}
	if !strings.HasSuffix(installed, "-y -q --no-remove install openssl=2") {
		t.Errorf("installation %q", installed)
	}
	if !slices.Contains(f.calls, "apt-mark auto openssl") {
		t.Errorf("the mark was not given back: %q", f.calls)
	}
	if after, _ := h.read(); after.Total != 2 || after.ID == plan.ID {
		t.Errorf("plan after %+v", after)
	}
}

func TestOSApplyRefusals(t *testing.T) {
	ctx := context.Background()
	f := newFakeApt()
	h := osTestHost(t, f, 1<<40)
	h.refresh(ctx)
	plan, _ := h.read()
	if got := h.apply(ctx, strings.Repeat("0", 64), osGroupAll); got != refusalPlanChanged {
		t.Errorf("another plan: %q", got)
	}
	if got := h.apply(ctx, plan.ID, osGroupTailscale); got != refusalOSNothing {
		t.Errorf("empty group: %q", got)
	}
	// An update that needs a package of the system kind installs nothing.
	f.pulls = map[string]string{"tzdata": "raspi-firmware"}
	f.calls = nil
	if got := h.apply(ctx, plan.ID, osGroupAll); got != refusalOSNeedsSystem {
		t.Errorf("pulls the firmware: %q", got)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "apt-get -o Dpkg") {
			t.Errorf("installed: %q", c)
		}
	}
	f.pulls = nil
	f.pending["tzdata"] = "Inst tzdata [1] (3 Debian:13/trixie [all])\n"
	if got := h.apply(ctx, plan.ID, osGroupAll); got != refusalPlanChanged {
		t.Errorf("another version: %q", got)
	}
	small := osTestHost(t, newFakeApt(), 1<<20)
	small.refresh(ctx)
	p, _ := small.read()
	if got := small.apply(ctx, p.ID, osGroupAll); got != refusalNoSpace {
		t.Errorf("full disk: %q", got)
	}
}

func TestOSRefreshWithASourceThatDoesNotAnswer(t *testing.T) {
	f := newFakeApt()
	f.failList = true
	h := osTestHost(t, f, 1<<40)
	if got := h.refresh(context.Background()); got != refusalNone {
		t.Fatalf("refresh %q", got)
	}
	if plan, _ := h.read(); !plan.Incomplete || plan.RefreshedAt != "" || plan.Total != 3 {
		t.Errorf("plan %+v", plan)
	}
}
