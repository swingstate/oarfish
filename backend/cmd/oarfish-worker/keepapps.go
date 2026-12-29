package main

import (
	"os"
	"path/filepath"
)

// keepDropIn makes the start of the apps after a start of the hardware safe.
// podman-restart.service starts all apps at once, and it can run before the
// hardware has its address or a drive.
//   - It waits up to a minute for the network (a default route).
//   - A failed start is tried again until what was missing is there.
//   - KillMode=process: with the default, a failure makes systemd kill every
//     process of the unit, the monitors and the network of the apps that did
//     start too. Podman then still calls them running.
const (
	keepDropIn = "/etc/systemd/user/podman-restart.service.d/50-oarfish-keep.conf"
	// In a unit file "$$" is one "$" for the shell.
	keepApps = "[Service]\n" +
		"ExecStartPre=-/bin/sh -c 'n=0; while [ $$n -lt 60 ] && [ -z \"$$(ip route show default; ip -6 route show default)\" ]; do sleep 1; n=$$((n+1)); done'\n" +
		"KillMode=process\n" +
		"Restart=on-failure\n" +
		"RestartSec=30\n"
)

// keepStartedApps writes keepDropIn. The user's manager reads it at its next
// start, which is when it is needed.
func (h packageHost) keepStartedApps() bool {
	file := h.path(keepDropIn)
	return os.MkdirAll(filepath.Dir(file), 0o755) == nil &&
		os.WriteFile(file, []byte(keepApps), 0o644) == nil
}

// dropKeepFile removes keepDropIn with the engine.
func (h packageHost) dropKeepFile() bool {
	if err := os.Remove(h.path(keepDropIn)); err != nil && !os.IsNotExist(err) {
		return false
	}
	// The folder goes too when nothing else is in it.
	_ = os.Remove(filepath.Dir(h.path(keepDropIn)))
	return true
}
