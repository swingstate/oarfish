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

const stockCheck = "#!/bin/sh\n\nset -e\n\n# comment\ntrue\n\n#ip link show eth0\n"

const bootSim = `Inst linux-raspi [7.0.0-1024.24] (7.0.0-1030.30 Ubuntu:26.04/resolute-security [arm64])
Inst linux-image-7.0.0-1030-raspi (7.0.0-1030.30 Ubuntu:26.04/resolute-security [arm64])
Inst linux-firmware-raspi [14-0ubuntu1.1] (14-0ubuntu1.2 Ubuntu:26.04/resolute-updates [all])
Inst linux-firmware-broadcom-wireless [1] (2 Ubuntu:26.04/resolute-updates [all])
Inst rpi-eeprom [28.14] (28.20 Ubuntu:26.04/resolute-updates [all])
Inst piboot-try [1.1] (1.2 Ubuntu:26.04/resolute-updates [arm64])
`

// bootHost is a Raspberry Pi 5 with Ubuntu 26.04 and a way back.
func bootHost(t *testing.T) (osHost, func(string, string)) {
	t.Helper()
	root := t.TempDir()
	put := func(p, data string) {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("proc/device-tree/model", "Raspberry Pi 5 Model B Rev 1.1\x00")
	put("etc/os-release", "NAME=\"Ubuntu\"\nID=ubuntu\nVERSION_ID=\"26.04\"\n")
	put("usr/sbin/piboot-try", "x")
	put("boot/firmware/config.txt", "[all]\nos_prefix=current/\n[tryboot]\nos_prefix=new/\n[all]\narm_64bit=1\n")
	put("boot/firmware/current/state", "good\n")
	put("etc/flash-kernel/piboot-validate", stockCheck)
	put("proc/net/route", "Iface\tDestination\tGateway\neth0\t00000000\t0101A8C0\n")
	put("sys/class/net/eth0/device/x", "")
	return osHost{packageHost: packageHost{root: root}}, put
}

func TestBootState(t *testing.T) {
	for name, c := range map[string]struct {
		path, data, want string
	}{
		"ready":           {"", "", bootReady},
		"waiting":         {"boot/firmware/new/state", "unknown\n", bootWaiting},
		"trying":          {"boot/firmware/new/state", "trying\n", bootWaiting},
		"failed":          {"boot/firmware/new/state", "bad\n", bootFailed},
		"odd new":         {"boot/firmware/new/state", "good\n", bootNone},
		"new, no state":   {"boot/firmware/new/vmlinuz", "x", bootNone},
		"current trying":  {"boot/firmware/current/state", "trying\n", bootNone},
		"another board":   {"proc/device-tree/model", "Raspberry Pi Zero 2 W Rev 1.0\x00", bootNone}, // with Ubuntu
		"Raspberry Pi OS": {"etc/os-release", "ID=debian\nVERSION_ID=\"13\"\n", bootNone},
		"older Ubuntu":    {"etc/os-release", "ID=ubuntu\nVERSION_ID=\"24.04\"\n", bootNone},
		"no try section":  {"boot/firmware/config.txt", "[all]\nos_prefix=current/\n", bootNone},
	} {
		h, put := bootHost(t)
		if c.path != "" {
			put(c.path, c.data)
		}
		if got := h.bootState(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestCoveredPackages(t *testing.T) {
	for _, n := range []string{"linux-image-7.0.0-1030-raspi", "linux-raspi", "linux-modules-7.0.0", "linux-firmware-raspi", "initramfs-tools-core"} {
		if !osCovered(bootReady, n, false) {
			t.Errorf("%s is not covered", n)
		}
	}
	if osCovered(bootReady, "linux-firmware-broadcom-wireless", false) || !osCovered(bootReady, "linux-firmware-broadcom-wireless", true) {
		t.Error("the firmware of the parts needs a cable")
	}
	for _, n := range []string{"rpi-eeprom", "u-boot-rpi", "piboot-try", "flash-kernel", "raspi-firmware", "firmware-brcm80211", "grub-common", "shim-signed"} {
		if osCovered(bootReady, n, true) || !osSystemName(n) {
			t.Errorf("%s must stay listed only", n)
		}
	}
}

func TestWired(t *testing.T) {
	h, put := bootHost(t)
	if !h.wired() {
		t.Fatal("a cable was not seen")
	}
	put("sys/class/net/eth0/wireless/x", "")
	if h.wired() {
		t.Error("Wi-Fi counted as a cable")
	}
	put("proc/net/route", "Iface\tDestination\ntailscale0\t00000000\n")
	if h.wired() {
		t.Error("an interface without hardware counted as a cable")
	}
}

func TestBootCheckIsReplacedOnlyWhenStock(t *testing.T) {
	h, put := bootHost(t)
	file := h.path(bootCheck)
	for range 2 {
		if !h.writeBootCheck() {
			t.Fatal("not written")
		}
		data, _ := os.ReadFile(file)
		if string(data) != bootCheckScript {
			t.Fatalf("%s", data)
		}
	}
	if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", fi.Mode())
	}
	own := "#!/bin/sh\nping -c1 router\n"
	put("etc/flash-kernel/piboot-validate", own)
	if data, _ := os.ReadFile(file); !h.writeBootCheck() || string(data) != own {
		t.Error("a check somebody wrote was touched")
	}
}

// The group kernel installs what the way back covers, only where there is one,
// and reports partial when nothing waits to be tried afterwards.
func TestOSApplyKernel(t *testing.T) {
	for name, c := range map[string]struct {
		wireless, noTry bool
		want            string
		chosen          []string
	}{
		"wired":          {want: refusalNone, chosen: []string{"linux-raspi", "linux-firmware-raspi", "linux-firmware-broadcom-wireless"}},
		"Wi-Fi only":     {wireless: true, want: refusalNone, chosen: []string{"linux-raspi", "linux-firmware-raspi"}},
		"nothing to try": {noTry: true, want: refusalPartial},
	} {
		h, put := bootHost(t)
		if c.wireless {
			put("sys/class/net/eth0/wireless/x", "")
		}
		pending := map[string]string{}
		for line := range strings.Lines(bootSim) {
			pending[strings.Fields(line)[1]] = line
		}
		pulls := map[string]string{"linux-raspi": "linux-image-7.0.0-1030-raspi"}
		apt := &fakeApt{pending: pending, pulls: pulls}
		var installed []string
		h.dir, h.updateDir = t.TempDir(), t.TempDir()
		h.run = func(ctx context.Context, p string, args []string) ([]byte, int, error) {
			if p == aptGet && slices.Contains(args, "-y") && !slices.Contains(args, "--print-uris") {
				installed = args
				if !c.noTry {
					put("boot/firmware/new/state", "unknown\n")
				}
			}
			return apt.run(ctx, p, args)
		}
		h.free = func(string) (uint64, bool) { return 1 << 34, true }
		h.phase = func(string) {}
		h.now = time.Now
		if got := h.look(context.Background(), "", false); got != refusalNone {
			t.Fatalf("%s: look %s", name, got)
		}
		plan, ok := h.read()
		if !ok || plan.Boot != bootReady {
			t.Fatalf("%s: plan %+v", name, plan)
		}
		if got := h.apply(context.Background(), plan.ID, osGroupKernel); got != c.want {
			t.Fatalf("%s: %q, want %q", name, got, c.want)
		}
		line := strings.Join(installed, " ")
		for _, n := range c.chosen {
			if !strings.Contains(line, " "+n+"=") {
				t.Errorf("%s: %s not installed: %s", name, n, line)
			}
		}
		if strings.Contains(line, "rpi-eeprom") || strings.Contains(line, "piboot-try") {
			t.Errorf("%s: a boot loader was installed: %s", name, line)
		}
		if c.wireless && strings.Contains(line, "wireless") {
			t.Errorf("Wi-Fi firmware without a cable: %s", line)
		}
		if data, _ := os.ReadFile(h.path(bootCheck)); string(data) != bootCheckScript {
			t.Errorf("%s: the start is not checked", name)
		}
	}
}

func TestOSApplyKernelNeedsAWayBack(t *testing.T) {
	h, put := bootHost(t)
	apt := &fakeApt{pending: map[string]string{"linux-raspi": strings.SplitAfter(bootSim, "\n")[0]}}
	h.dir, h.updateDir = t.TempDir(), t.TempDir()
	h.run, h.phase, h.now = apt.run, func(string) {}, time.Now
	h.free = func(string) (uint64, bool) { return 1 << 34, true }
	h.look(context.Background(), "", false)
	plan, _ := h.read()
	// Between the plan and the click the way back is gone.
	put("boot/firmware/new/state", "unknown\n")
	if got := h.apply(context.Background(), plan.ID, osGroupKernel); got != refusalOSNoFallback {
		t.Errorf("%q", got)
	}
	// On other hardware nothing is of the kind kernel.
	put("proc/device-tree/model", "Raspberry Pi 4 Model B Rev 1.5\x00")
	h.look(context.Background(), "", false)
	plan, _ = h.read()
	if plan.Boot != bootNone || plan.Packages[0].Kind != osKindSystem {
		t.Errorf("plan %+v", plan)
	}
}

// piOS is the reference board with Raspberry Pi OS and one kernel pending.
func piOS(t *testing.T) (osHost, func(string, string)) {
	t.Helper()
	h, put := bootHost(t)
	put("proc/device-tree/model", "Raspberry Pi Zero 2 W Rev 1.0\x00")
	put("etc/os-release", "ID=debian\n")
	put("etc/rpi-issue", "x")
	put("proc/sys/kernel/osrelease", "6.18.50+rpt-rpi-v8\n")
	put("boot/firmware/config.txt", "auto_initramfs=1\n")
	put("boot/firmware/kernel8.img", "old kernel")
	put("boot/firmware/initramfs8", "old image")
	put("boot/firmware/overlays/a.dtbo", "old overlay")
	put("boot/vmlinuz-6.18.50+rpt-rpi-v8", "old kernel")
	put("boot/initrd.img-6.18.50+rpt-rpi-v8", "old image")
	h.dir, h.updateDir = t.TempDir(), t.TempDir()
	h.phase, h.now = func(string) {}, time.Now
	h.free = func(string) (uint64, bool) { return 1 << 30, true }
	return h, put
}

const piSim = `Inst linux-image-rpi-v8 [1:6.18.50-1+rpt1] (1:6.18.65-1+rpt1 Raspberry Pi Foundation:stable [arm64])
Inst linux-image-6.18.65+rpt-rpi-v8 (1:6.18.65-1+rpt1 Raspberry Pi Foundation:stable [arm64])
Inst firmware-brcm80211 [1] (2 Raspberry Pi Foundation:stable [all])
`

func TestOSApplyKernelOnRaspberryPiOS(t *testing.T) {
	for name, c := range map[string]struct {
		brokenImage, aptFails bool
		want                  string
		kernel                string
	}{
		"installed":          {want: refusalNone, kernel: "new kernel"},
		"image not complete": {brokenImage: true, want: refusalOSBootBack, kernel: "old kernel"},
		"apt fails halfway":  {aptFails: true, want: refusalOSBootBack, kernel: "old kernel"},
	} {
		h, put := piOS(t)
		pending := map[string]string{}
		for line := range strings.Lines(piSim) {
			pending[strings.Fields(line)[1]] = line
		}
		apt := &fakeApt{pending: pending, pulls: map[string]string{"linux-image-rpi-v8": "linux-image-6.18.65+rpt-rpi-v8"}}
		h.run = func(ctx context.Context, p string, args []string) ([]byte, int, error) {
			if p == aptGet && slices.Contains(args, "-y") && !slices.Contains(args, "--print-uris") {
				put("boot/vmlinuz-6.18.65+rpt-rpi-v8", "new kernel")
				put("boot/initrd.img-6.18.65+rpt-rpi-v8", "new image")
				put("boot/firmware/kernel8.img", "new kernel")
				image := "new image"
				if c.brokenImage {
					image = "new im"
				}
				put("boot/firmware/initramfs8", image)
				if c.aptFails {
					return []byte("E: Sub-process failed"), 100, nil
				}
			}
			return apt.run(ctx, p, args)
		}
		h.look(context.Background(), "", false)
		plan, ok := h.read()
		if !ok || plan.Boot != bootDirect || plan.Reboot {
			t.Fatalf("%s: plan %+v", name, plan)
		}
		if got := h.apply(context.Background(), plan.ID, osGroupKernel); got != c.want {
			t.Fatalf("%s: %q, want %q", name, got, c.want)
		}
		if data, _ := os.ReadFile(h.path("/boot/firmware/kernel8.img")); string(data) != c.kernel {
			t.Errorf("%s: kernel %q", name, data)
		}
		for f, want := range map[string]string{"kernel8.img": "old kernel", "initramfs8": "old image", "overlays/a.dtbo": "old overlay"} {
			if data, _ := os.ReadFile(h.path(keptDir + "/" + f)); string(data) != want {
				t.Errorf("%s: kept %s is %q", name, f, data)
			}
		}
		after, _ := h.read()
		if after.Reboot == (c.want != refusalNone) {
			t.Errorf("%s: restart %v", name, after.Reboot)
		}
		// A second update before the restart does not replace what is known
		// to start.
		if h.keepBootFiles() != refusalNone {
			t.Fatal("keep")
		}
		if data, _ := os.ReadFile(h.path(keptDir + "/kernel8.img")); string(data) != "old kernel" {
			t.Errorf("%s: kept was replaced by %q", name, data)
		}
	}
}

func TestDirectBootIsNarrow(t *testing.T) {
	for name, c := range map[string]struct{ path, data string }{
		"own prefix":                 {"boot/firmware/config.txt", "os_prefix=x/\n"},
		"own kernel":                 {"boot/firmware/config.txt", "kernel=my.img\n"},
		"other board":                {"proc/device-tree/model", "Raspberry Pi 4 Model B\x00"},
		"plain Debian, other system": {"etc/os-release", "ID=ubuntu\n"},
	} {
		h, put := piOS(t)
		if h.bootState() != bootDirect {
			t.Fatal("not direct")
		}
		put(c.path, c.data)
		if got := h.bootState(); got != bootNone {
			t.Errorf("%s: %q", name, got)
		}
	}
}
