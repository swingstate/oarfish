package main

import (
	"fmt"
	"os"

	"github.com/swingstate/oarfish/backend/internal/plugin/backup"
	"github.com/swingstate/oarfish/backend/internal/plugin/containers"
	"github.com/swingstate/oarfish/backend/internal/plugin/files"
	"github.com/swingstate/oarfish/backend/internal/plugin/probe"
	"github.com/swingstate/oarfish/backend/internal/plugin/publish"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
	"github.com/swingstate/oarfish/backend/internal/plugin/tailscale"
)

// The plugin mode (ADR 0015 P2 and A5, G8.3): "oarfish plugin <id>" runs one
// plugin of this build in its own process. The broker starts it with
// systemd-run (plugin.run) as a dynamic user with its own state directory and
// the stream to the core as fd 3 (OpenFile=). This is the only file of the
// command that imports the SDK or a plugin (internal/plugin/architecture).
// The mode reads no flag, no configuration and no file of the core, and
// writes nothing to the journal but one fixed line on an error.

// pluginMode is the fixed first argument (cmd/oarfish-broker, pluginMode).
const pluginMode = "plugin"

// plugins of this build, by id (manifest.Builtins lists the same).
var plugins = map[string]func(stateDir string) sdk.Plugin{
	probe.ID:      probe.Plugin,
	tailscale.ID:  tailscale.Plugin,
	containers.ID: containers.Plugin,
	backup.ID:     backup.Plugin,
	files.ID:      files.Plugin,
	publish.ID:    publish.Plugin,
}

// runPlugin is the plugin mode; args are the arguments after "plugin".
func runPlugin(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "oarfish plugin: one plugin id expected")
		return 2
	}
	newPlugin, ok := plugins[args[0]]
	if !ok {
		fmt.Fprintln(os.Stderr, "oarfish plugin: unknown plugin")
		return 2
	}
	c, err := sdk.Inherited()
	if err != nil {
		fmt.Fprintln(os.Stderr, "oarfish plugin: no stream to the core")
		return 1
	}
	if err := sdk.Serve(c, newPlugin(resolveStateDir("", os.Getenv("STATE_DIRECTORY"))), sdk.Options{}); err != nil {
		fmt.Fprintln(os.Stderr, "oarfish plugin: the exchange with the core ended")
		return 1
	}
	return 0
}
