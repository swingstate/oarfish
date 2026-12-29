package main

import (
	"context"
	"slices"
	"strings"
)

// What a person stopped stays stopped after a start of the hardware.
// podman-restart.service starts every container of the restart policy "always",
// also one that was stopped (the engine forgets the stop when the hardware
// starts). So a stop takes that policy away and a start gives it back (ADR 0019
// A27). Only apps that Oarfish set up to start with the hardware are changed.

// startsAtBoot says whether a row is such an app: an app of the list, or an own
// container with "start with the hardware".
func (h packageHost) startsAtBoot(row containerRow) bool {
	if row.Own != "" {
		r, err := h.readOwn(row.Own)
		return err == nil && r.Spec.Boot
	}
	return row.Template != "" && row.Name == "oarfish-"+row.Template
}

// startAtBoot sets or takes away the restart policy of a container.
func (h packageHost) startAtBoot(ctx context.Context, name string, on bool) bool {
	policy := "no"
	if on {
		policy = "always"
	}
	return h.podman(ctx, "update", "--restart", policy, name)
}

// startKept starts a container that is to start with the hardware again.
func (h packageHost) startKept(ctx context.Context, name string) bool {
	return h.startAtBoot(ctx, name, true) && h.podman(ctx, "start", name)
}

// keepStoppedApps does it for the apps a person stopped before stops did this
// themselves. The engine knows who stopped a container only until the hardware
// starts again; after that such an app runs and is stopped once more. A failure
// is left for the next look at the list.
func (h packageHost) keepStoppedApps(ctx context.Context, rows []containerRow) {
	var ids []string
	for _, r := range rows {
		if (r.State == "exited" || r.State == "stopped") && h.startsAtBoot(r) {
			ids = append(ids, r.allIDs()...)
		}
	}
	if len(ids) == 0 {
		return
	}
	out, code, err := h.run(ctx, podmanTool, slices.Concat([]string{"inspect", "--type", "container", "--format",
		"{{.Id}} {{.State.StoppedByUser}} {{.HostConfig.RestartPolicy.Name}}"}, ids))
	if err != nil || code != 0 {
		return
	}
	for line := range strings.Lines(string(out)) {
		if f := strings.Fields(line); len(f) == 3 && slices.Contains(ids, f[0]) && f[1] == "true" && f[2] == "always" {
			h.startAtBoot(ctx, f[0], false)
		}
	}
}
