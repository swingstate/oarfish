package main

import (
	"os"
	"path/filepath"
)

// keepDropIn keeps the apps that did start when the start of another one fails.
// podman-restart.service starts all apps at once; with the default KillMode= a
// failure makes systemd kill every process of the unit, the monitors and the
// network of the other apps too. Podman then still calls them running, and the
// retry of the unit does not start them again.
const (
	keepDropIn = "/etc/systemd/user/podman-restart.service.d/50-oarfish-keep.conf"
	keepApps   = "[Service]\nKillMode=process\n"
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
