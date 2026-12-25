package main

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, h packageHost, path, text string) {
	t.Helper()
	p := h.path(path)
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil || os.WriteFile(p, []byte(text), 0o644) != nil {
		t.Fatal("write " + path)
	}
}

// The limit of the ports is lowered to 53 and put back to what it was.
func TestDNSPortLimit(t *testing.T) {
	h := packageHost{root: t.TempDir()}
	put(t, h, portLimitKernel, "1024\n")
	put(t, h, "/etc/sysctl.d/x", "")
	read := func(p string) string { b, _ := os.ReadFile(h.path(p)); return string(b) }
	if !h.openDNSPort() || read(portLimitKernel) != "53\n" || !strings.Contains(read(portLimitFile), "# before: 1024") {
		t.Fatal("open: " + read(portLimitFile))
	}
	if !h.openDNSPort() || !strings.Contains(read(portLimitFile), "# before: 1024") {
		t.Fatal("open twice forgets the value before")
	}
	if !h.closeDNSPort() || read(portLimitKernel) != "1024\n" || read(portLimitFile) != "" {
		t.Fatal("close: " + read(portLimitKernel))
	}
	// A limit that was low before is not Oarfish's to change.
	put(t, h, portLimitKernel, "0\n")
	if !h.openDNSPort() || !h.closeDNSPort() || read(portLimitKernel) != "0\n" {
		t.Error("a low limit changed")
	}
}

func TestDNSBind(t *testing.T) {
	h := packageHost{root: t.TempDir()}
	head := "  sl  local_address rem_address   st\n"
	tables := func(udp string) {
		for _, n := range []string{"tcp", "tcp6", "udp6"} {
			put(t, h, "/proc/net/"+n, head)
		}
		put(t, h, "/proc/net/udp", head+udp)
	}
	const lan = "192.168.1.5"
	for _, c := range []struct {
		udp, bind string
		free      bool
	}{
		{"", "", true},
		// systemd-resolved on 127.0.0.53
		{"   0: 3500007F:0035 00000000:0000 07 0\n", lan, true},
		{"   0: 00000000:0035 00000000:0000 07 0\n", "", false},
		{"   0: 0501A8C0:0035 00000000:0000 07 0\n", "", false},
	} {
		tables(c.udp)
		if bind, free := h.dnsBind(lan); bind != c.bind || free != c.free {
			t.Errorf("%q: %q %v", c.udp, bind, free)
		}
	}
}

func TestLANAddress(t *testing.T) {
	h := packageHost{root: t.TempDir(), own: func() ([]netip.Addr, bool) {
		return []netip.Addr{netip.MustParseAddr("10.88.0.1"), netip.MustParseAddr("192.168.1.5"), netip.MustParseAddr("100.64.0.9")}, true
	}}
	put(t, h, "/proc/net/route", "Iface Destination Gateway Flags RefCnt Use Metric Mask\n"+
		"wlan0 00000000 0101A8C0 0003 0 0 600 00000000\neth0 00000000 0101A8C0 0003 0 0 100 00000000\n"+
		"podman0 0000580A 00000000 0001 0 0 0 0000FFFF\neth0 0001A8C0 00000000 0001 0 0 100 00FFFFFF\n")
	if got := h.lanAddress(); got != "192.168.1.5" {
		t.Error(got)
	}
}

func TestDeployDNS(t *testing.T) {
	c := deployChoice{Template: "pihole", Port: 8080, LogMB: 5, MinFreeGB: 2}
	line := strings.Join(deployArgs(c, "/srv/oarfish-apps/pihole", "192.168.1.5"), " ")
	for _, want := range []string{"--publish 192.168.1.5:53:53/udp", "--publish 192.168.1.5:53:53/tcp", "--publish 8080:80"} {
		if !strings.Contains(line, want) {
			t.Errorf("%s in %s", want, line)
		}
	}
	other := `[{"Id":"` + strings.Repeat("a", 64) + `","Names":["oarfish-adguard"],"State":"exited","Labels":{"oarfish.template":"adguard"}}]`
	h := packageHost{run: func(context.Context, string, []string) ([]byte, int, error) { return []byte(other), 0, nil }}
	if got := h.deploy(context.Background(), c, deployHost{freeBytes: 3 << 30, memoryLimit: true, dnsFree: true}); got != refusalDNSExists {
		t.Errorf("a second DNS app: %q", got)
	}
}

func TestKeepSecret(t *testing.T) {
	folder := "/srv/oarfish-apps/pihole"
	var calls [][]string
	h := packageHost{root: t.TempDir(), secretEvery: time.Millisecond, run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		calls = append(calls, slices.Clone(args))
		if len(calls) < 2 {
			return []byte("starting\n"), 0, nil
		}
		return []byte("  [i] assigning random password: aB3_x-9Z\nmore\n"), 0, nil
	}}
	put(t, h, folder+"/keep", "")
	h.keepSecret(context.Background(), "oarfish-pihole", "assigning random password: ", folder, os.Getuid(), os.Getgid())
	b, err := os.ReadFile(h.path(folder + "/passwort.txt"))
	if err != nil || string(b) != "aB3_x-9Z\n" || len(calls) != 2 {
		t.Errorf("%q %v %d", b, err, len(calls))
	}
}

// The retry of the engine's start goes with the limit.
func TestDNSRestartRetry(t *testing.T) {
	h := packageHost{root: t.TempDir()}
	if !h.retryRestart() {
		t.Fatal("write")
	}
	if b, err := os.ReadFile(h.path(restartDropIn)); err != nil || string(b) != restartRetry {
		t.Fatal(string(b))
	}
	if !h.closeDNSPort() {
		t.Fatal("close")
	}
	if _, err := os.Stat(h.path(restartDropIn)); !os.IsNotExist(err) {
		t.Error("the drop-in stays")
	}
}
