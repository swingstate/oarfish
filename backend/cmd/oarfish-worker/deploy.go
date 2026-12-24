// Deploying a template and removing what Oarfish deployed (G10.3, ADR 0019
// C6). A template is data of this program: the image by its digest, the port
// inside, the limits and the restart policy. A person chooses a template, a
// port of a closed range and the two limits of closed lists; nothing is typed.
// Only rootless Podman is ever deployed into.

package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

// containerTemplate is one application Oarfish can set up.
type containerTemplate struct {
	image    string // repository@digest of a multi-architecture index
	port     int    // inside the container
	memoryMB int
	// data is the folder inside the container that a named volume of the
	// engine's user holds; it stays when the app is removed. Empty: the app
	// keeps nothing.
	data string
}

// The templates. The digest pins the content; no publisher signature is
// checked. excalidraw: the official image, served by its own nginx.
// uptime-kuma: the official image "2-slim" (no browser, no bundled database).
var containerTemplates = map[string]containerTemplate{
	"excalidraw":  {image: "docker.io/excalidraw/excalidraw@sha256:f7ee194addd607bf831d2af0f0a34463dd4225e426cf35199ef0b12a803398e9", port: 80, memoryMB: 128},
	"uptime-kuma": {image: "docker.io/louislam/uptime-kuma@sha256:4028be66c425621731407e992343d486f7b74e4e28956de032ce85552285beaa", port: 3001, memoryMB: 256, data: "/app/data"},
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
	refusalDownload      = "image_download_failed"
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
	args := []string{"run", "--detach",
		"--name", "oarfish-" + c.Template,
		"--label", templateLabel + "=" + c.Template,
		"--restart", "always",
		"--publish", strconv.Itoa(c.Port) + ":" + strconv.Itoa(t.port),
		"--memory", strconv.Itoa(t.memoryMB) + "m",
		"--pids-limit", "256",
		"--log-driver", "k8s-file",
		"--log-opt", "max-size=" + strconv.Itoa(c.LogMB) + "mb"}
	if t.data != "" {
		args = append(args, "--volume", "oarfish-"+c.Template+":"+t.data)
	}
	return append(args, t.image)
}

// deployHost is what the checks of a deploy need to know of the hardware.
type deployHost struct {
	freeBytes   uint64
	portInUse   bool
	memoryLimit bool
}

// deployFacts reads what a choice is checked against: the space where the
// images go, whether the port is taken and whether the engine's user may limit
// memory. A fact that cannot be read refuses.
func (h packageHost) deployFacts(c deployChoice) (on deployHost) {
	if h.free != nil {
		if n, ok := h.free(h.path(engineHome)); ok {
			on.freeBytes = n
		}
	}
	on.portInUse = h.portBusy(c.Port)
	line, found, ok := h.userLine(engineUser)
	if f := strings.Split(line, ":"); ok && found && len(f) > 2 {
		uid := f[2]
		if _, err := strconv.ParseUint(uid, 10, 32); err == nil {
			b, err := os.ReadFile(h.path("/sys/fs/cgroup/user.slice/user-" + uid + ".slice/user@" + uid + ".service/cgroup.controllers"))
			on.memoryLimit = err == nil && slices.Contains(strings.Fields(string(b)), "memory")
		}
	}
	return on
}

// portBusy reports whether something listens on the port, by the kernel's
// tables of TCP sockets (state 0A, listening). A table that cannot be read
// counts as taken.
func (h packageHost) portBusy(port int) bool {
	suffix := fmt.Sprintf(":%04X", port)
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(h.path(table))
		if err != nil {
			return true
		}
		for _, line := range strings.Split(string(b), "\n") {
			if f := strings.Fields(line); len(f) > 3 && f[3] == "0A" && strings.HasSuffix(f[1], suffix) {
				return true
			}
		}
	}
	return false
}

// step writes the phase for the page, where there is one.
func (h packageHost) step(word string) {
	if h.phase != nil {
		h.phase(word)
	}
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
	h.step("checking")
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal
	}
	if slices.ContainsFunc(rows, func(r containerRow) bool { return r.Name == "oarfish-"+c.Template }) {
		return refusalExists
	}
	// The download first, so that the page can say what takes the time.
	h.step("downloading")
	if _, code, err := h.run(ctx, podmanTool, []string{"pull", "--quiet", containerTemplates[c.Template].image}); err != nil || code != 0 {
		return refusalDownload
	}
	h.step("starting")
	if _, code, err := h.run(ctx, podmanTool, deployArgs(c)); err != nil || code != 0 {
		return refusalEngineFailed
	}
	if _, code, err := h.run(ctx, systemctl, []string{"--user", "enable", systemctlUserUnit}); err != nil || code != 0 {
		return refusalEngineFailed
	}
	return refusalNone
}

// removeContainer removes a container that Oarfish deployed, with what it
// wrote inside itself; the named volume with its data stays. Any other
// container is left alone.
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
