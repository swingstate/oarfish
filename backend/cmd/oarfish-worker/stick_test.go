package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStick(t *testing.T) {
	root := t.TempDir()
	// One stick in sysfs.
	port := root + "/sys/devices/usb1/1-1"
	for path, text := range map[string]string{
		port + "/idVendor": "10c4", port + "/idProduct": "ea60", port + "/serial": "ab12",
		port + "/1-1:1.0/bInterfaceNumber": "00", port + "/1-1:1.0/ttyUSB0/x": "",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{root + "/sys/class/tty/ttyUSB0", root + "/srv"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(port+"/1-1:1.0/ttyUSB0", root+"/sys/class/tty/ttyUSB0/device"); err != nil {
		t.Fatal(err)
	}
	var calls []string
	h := packageHost{root: root, stateDir: t.TempDir(), run: func(_ context.Context, path string, args []string) ([]byte, int, error) {
		calls = append(calls, path+" "+strings.Join(args, " "))
		if args[0] == "ps" {
			return []byte("[]"), 0, nil
		}
		return nil, 0, nil
	}}
	c := deployChoice{Template: "home-assistant", Port: 8090, LogMB: 5, MinFreeGB: 2, Stick: "10c4:ea60:ab12:00"}
	on := deployHost{freeBytes: 3 << 30, memoryLimit: true, memoryMB: 3900, uid: os.Geteuid(), gid: os.Getegid()}
	if got := h.deploy(context.Background(), c, on); got != refusalNone {
		t.Fatal(got, calls)
	}
	rule, err := os.ReadFile(root + stickRulePath("home-assistant"))
	want := `SUBSYSTEM=="tty", ATTRS{idVendor}=="10c4", ATTRS{idProduct}=="ea60", ATTRS{serial}=="ab12", ENV{ID_USB_INTERFACE_NUM}=="00", SYMLINK+="oarfish-stick-home-assistant", OWNER="oarfish-containers", MODE="0600"`
	if err != nil || !strings.Contains(string(rule), want+"\n") {
		t.Fatal(err, string(rule))
	}
	all := strings.Join(calls, "\n")
	for _, part := range []string{"udevadm control --reload", "udevadm trigger --action=change --settle /sys/class/tty/ttyUSB0",
		"--device /dev/oarfish-stick-home-assistant:/dev/ttyUSB0"} {
		if !strings.Contains(all, part) {
			t.Errorf("%s is missing:\n%s", part, all)
		}
	}
	if !h.releaseStick(context.Background(), "home-assistant") || h.stickGranted("home-assistant") {
		t.Error("the rule stays")
	}
	// A stick that is not there, and apps that get none.
	c.Stick = "10c4:ea60:other:00"
	if got := h.deploy(context.Background(), c, on); got != refusalStick {
		t.Error(got)
	}
	for _, bad := range []deployChoice{
		{Template: "home-assistant", Stick: `10c4:ea60:a", RUN+="x:00`},
		{Template: "home-assistant", Stick: "/dev/sda"},
		{Template: "uptime-kuma", Stick: "10c4:ea60:ab12:00"},
	} {
		bad.Port, bad.LogMB, bad.MinFreeGB = 8090, 5, 2
		if bad.valid() {
			t.Errorf("valid: %+v", bad)
		}
	}
}
