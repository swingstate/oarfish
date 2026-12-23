// Deploying a template and removing what Oarfish deployed (G10.3, ADR 0019
// C6). A template is data of this program: the image by its digest, the port
// inside, the limits and the restart policy. A person chooses a template, a
// port of a closed range and the two limits of closed lists; nothing is typed.
// Only rootless Podman is ever deployed into.

package main

import (
	"context"
	"slices"
	"strconv"
	"strings"
)

// containerTemplate is one application Oarfish can set up.
type containerTemplate struct {
	image    string // repository@digest of a multi-architecture index
	port     int    // inside the container
	memoryMB int
}

// The templates. The digest pins the content; no publisher signature is
// checked. web: the official nginx Alpine image, 1.30.9.
var containerTemplates = map[string]containerTemplate{
	"web": {image: "docker.io/library/nginx@sha256:83cc137be6094da4a311e2882a048eb15d463ff06250f4c05dd611d27468bdce", port: 80, memoryMB: 128},
}

const (
	templateLabel = "oarfish.template"
	firstPort     = 8080
	lastPort      = 8099

	systemctlUserUnit = "podman-restart.service"
)

// The closed lists of the two settings (ADR 0019 A1).
var (
	logSizesMB = []int{1, 5, 10, 50}
	minFreeGB  = []int{1, 2, 5, 10}
)

// The refusals of a deploy, beside refusalNoSpace and refusalPortInUse.
const (
	refusalNoMemoryLimit = "memory_limit_unavailable"
	refusalExists        = "already_in_state"
)

// deployChoice is what a person chose.
type deployChoice struct {
	Template  string `json:"template"`
	Port      int    `json:"port"`
	LogMB     int    `json:"log_mb"`
	MinFreeGB int    `json:"min_free_gb"`
}

func (c deployChoice) valid() bool {
	_, ok := containerTemplates[c.Template]
	return ok && c.Port >= firstPort && c.Port <= lastPort &&
		slices.Contains(logSizesMB, c.LogMB) && slices.Contains(minFreeGB, c.MinFreeGB)
}

// deployArgs is the fixed vector of "podman run" for a choice.
func deployArgs(c deployChoice) []string {
	t := containerTemplates[c.Template]
	return []string{"run", "--detach",
		"--name", "oarfish-" + c.Template,
		"--label", templateLabel + "=" + c.Template,
		"--restart", "always",
		"--publish", strconv.Itoa(c.Port) + ":" + strconv.Itoa(t.port),
		"--memory", strconv.Itoa(t.memoryMB) + "m",
		"--pids-limit", "256",
		"--log-driver", "k8s-file",
		"--log-opt", "max-size=" + strconv.Itoa(c.LogMB) + "mb",
		t.image}
}

// deployHost is what the checks of a deploy need to know of the hardware.
type deployHost struct {
	freeBytes   uint64
	portInUse   bool
	memoryLimit bool
}

// deploy checks the choice against the hardware and the engine and starts the
// container. The containers of a restart policy come back after a restart of
// the hardware through the user's podman-restart.service.
func (h packageHost) deploy(ctx context.Context, c deployChoice, on deployHost) string {
	if !c.valid() {
		return refusalEngineFailed
	}
	switch {
	case on.freeBytes < uint64(c.MinFreeGB)<<30:
		return refusalNoSpace
	case on.portInUse:
		return refusalPortInUse
	case !on.memoryLimit:
		return refusalNoMemoryLimit
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal
	}
	if slices.ContainsFunc(rows, func(r containerRow) bool { return r.Name == "oarfish-"+c.Template }) {
		return refusalExists
	}
	if _, code, err := h.run(ctx, podmanTool, deployArgs(c)); err != nil || code != 0 {
		return refusalEngineFailed
	}
	if _, code, err := h.run(ctx, systemctl, []string{"--user", "enable", systemctlUserUnit}); err != nil || code != 0 {
		return refusalEngineFailed
	}
	return refusalNone
}

// removeContainer removes a container that Oarfish deployed, with what it
// wrote inside itself. Any other container is left alone.
func (h packageHost) removeContainer(ctx context.Context, id string) string {
	if !reContainerID.MatchString(id) {
		return refusalContainerGone
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal
	}
	i := slices.IndexFunc(rows, func(r containerRow) bool { return r.ID == id })
	if i < 0 || rows[i].Template == "" || !strings.HasPrefix(rows[i].Name, "oarfish-") {
		return refusalContainerGone
	}
	if _, code, err := h.run(ctx, podmanTool, []string{"rm", "--force", "--volumes", id}); err != nil || code != 0 {
		return refusalEngineFailed
	}
	return refusalNone
}
