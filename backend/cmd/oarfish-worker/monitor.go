// What the plugin monitor reads of the containers (ADR 0031 M6): the state of
// the apps in containers.list, and containers.own_check. Both only read.
package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/containerview"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	opContainersOwnCheck = "containers.own_check"
)

// addAppState puts health, restarts and "should run" on the apps of Oarfish,
// with one look of the engine. An app should run when it starts with the
// hardware and no person stopped it: a stop takes the restart policy away (ADR
// 0019 A27). It is best effort: without it the list is the same.
func (h packageHost) addAppState(ctx context.Context, rows []containerRow) {
	var ids []string
	for _, r := range rows {
		if r.Own != "" || r.Template != "" && r.Name == "oarfish-"+r.Template {
			ids = append(ids, r.allIDs()...)
		}
	}
	if len(ids) == 0 {
		return
	}
	out, code, err := h.run(ctx, podmanTool, slices.Concat([]string{"inspect", "--type", "container", "--format",
		"{{.Id}}|{{.RestartCount}}|{{.State.Running}}|{{.State.StoppedByUser}}|{{.HostConfig.RestartPolicy.Name}}|{{if .State.Health}}{{.State.Health.Status}}{{end}}"}, ids))
	if err != nil || code != 0 || len(out) > maxContainerOutput {
		return
	}
	type state struct {
		restarts               int
		running, stopped, kept bool
		health                 string
	}
	seen := map[string]state{}
	for line := range strings.Lines(string(out)) {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 6 || !slices.Contains(ids, f[0]) {
			continue
		}
		n, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		seen[f[0]] = state{restarts: min(max(n, 0), maxRestarts), running: f[2] == "true", stopped: f[3] == "true",
			kept: f[4] == "always", health: word(f[5], containerview.HealthWords)}
	}
	for i, r := range rows {
		main, ok := seen[r.ID]
		if !ok || r.Own == "" && (r.Template == "" || r.Name != "oarfish-"+r.Template) {
			continue
		}
		rows[i].Health, rows[i].Restarts = main.health, main.restarts
		rows[i].Expected = main.kept && !main.stopped && h.startsAtBoot(r)
		// The parts count to the app: the worst health, the most restarts.
		for _, id := range r.allIDs()[1:] {
			p, ok := seen[id]
			if !ok {
				continue
			}
			rows[i].Restarts = max(rows[i].Restarts, p.restarts)
			if p.health == "unhealthy" {
				rows[i].Health = p.health
			}
			rows[i].PartDown = rows[i].PartDown || rows[i].Expected && !p.running
		}
	}
}

// ownImage is what containers.own_check says of one own container.
type ownImage struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

const (
	imageCurrent = "current"
	imageNewer   = "newer"
	imagePinned  = "pinned"
	imageUnknown = "unknown"
)

// checkOwnImages asks for each own container whether its tag names another
// image now (ADR 0023 D3). Nothing is downloaded. A registry that does not
// answer, or an image without a list of architectures, is "unknown", never
// "current".
func (h packageHost) checkOwnImages(ctx context.Context, on deployHost) ([]ownImage, string) {
	entries, err := os.ReadDir(filepath.Join(h.stateDir, appsDir, "own"))
	if err != nil && !os.IsNotExist(err) {
		return nil, refusalEngineFailed
	}
	out := []ownImage{}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !owncontainer.ValidName(name) || len(out) == maxContainers {
			continue
		}
		r, err := h.readOwn(name)
		if err != nil || r.Step != stepDone {
			continue
		}
		state := imageUnknown
		if r.Spec.Pinned() {
			state = imagePinned
		} else if image, refusal := h.resolve(ctx, r.Spec.Image, on.uid, on.gid); refusal == refusalNone && strings.Contains(image, "@") {
			state = imageNewer
			if image == r.Image {
				state = imageCurrent
			}
		}
		out = append(out, ownImage{Name: name, State: state})
	}
	return out, refusalNone
}
