// A radio stick for an app (ADR 0019 A25). The person picks one USB serial
// stick; a udev rule opens that one to the engine's user and to nobody else,
// and the app gets it as /dev/ttyUSB0. The rule file is also the record that
// the app has a stick. No list and no request names a device path.

package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/swingstate/oarfish/backend/internal/sticks"
)

const (
	udevadmTool  = "/usr/bin/udevadm"
	stickRules   = "/etc/udev/rules.d"
	refusalStick = "stick_missing"
)

// stickApps are the apps that may get a stick. The app list cannot add one.
var stickApps = map[string]bool{"home-assistant": true}

func stickRulePath(app string) string  { return stickRules + "/70-oarfish-stick-" + app + ".rules" }
func stickDevice(app string) string    { return "/dev/oarfish-stick-" + app }
func stickDeviceArg(app string) string { return stickDevice(app) + ":/dev/ttyUSB0" }

// stickRule is the rule for a valid ID; every value in it has a closed form.
func stickRule(app, id string) (string, bool) {
	vendor, product, serial, iface, ok := sticks.Parts(id)
	if !ok || !stickApps[app] {
		return "", false
	}
	match := `SUBSYSTEM=="tty", ATTRS{idVendor}=="` + vendor + `", ATTRS{idProduct}=="` + product + `"`
	if serial != "" {
		match += `, ATTRS{serial}=="` + serial + `"`
	}
	return "# Written by Oarfish for the app " + app + ". Removed with the app.\n" +
		match + `, ENV{ID_USB_INTERFACE_NUM}=="` + iface + `", SYMLINK+="` + stickDevice(app)[len("/dev/"):] +
		`", OWNER="` + engineUser + `", MODE="0600"` + "\n", true
}

func (h packageHost) stickGranted(app string) bool {
	if !stickApps[app] {
		return false
	}
	_, err := os.Lstat(h.path(stickRulePath(app)))
	return err == nil
}

func (h packageHost) udev(ctx context.Context, args ...string) bool {
	_, code, err := h.run(ctx, udevadmTool, args)
	return err == nil && code == 0
}

// applyRules has udev read its rules again and apply them to one port.
func (h packageHost) applyRules(ctx context.Context, tty string) bool {
	return h.udev(ctx, "control", "--reload") &&
		h.udev(ctx, "trigger", "--action=change", "--settle", "/sys/class/tty/"+tty)
}

// grantStick opens the chosen stick to the engine's user.
func (h packageHost) grantStick(ctx context.Context, app, id string) string {
	list := sticks.List(h.root)
	i := slices.IndexFunc(list, func(s sticks.Stick) bool { return s.ID == id })
	rule, ok := stickRule(app, id)
	if i < 0 || !ok {
		return refusalStick
	}
	path := h.path(stickRulePath(app))
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil || os.WriteFile(path, []byte(rule), 0o644) != nil ||
		!h.applyRules(ctx, list[i].Tty) {
		h.releaseStick(ctx, app)
		return refusalEngineFailed
	}
	return refusalNone
}

// releaseStick takes the rule away and gives the stick back to root at once.
func (h packageHost) releaseStick(ctx context.Context, app string) bool {
	if !h.stickGranted(app) {
		return true
	}
	// The link names the port while the rule is there.
	if target, err := filepath.EvalSymlinks(h.path(stickDevice(app))); err == nil {
		if err := os.Lchown(target, 0, -1); err != nil && !errors.Is(err, fs.ErrPermission) {
			return false
		}
		if err := os.Remove(h.path(stickRulePath(app))); err != nil {
			return false
		}
		return h.applyRules(ctx, filepath.Base(target))
	}
	return os.Remove(h.path(stickRulePath(app))) == nil && h.udev(ctx, "control", "--reload")
}
