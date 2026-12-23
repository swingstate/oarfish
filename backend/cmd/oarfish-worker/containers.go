// The containers of an engine (G10.2, ADR 0019 C4): the list and the three
// lifecycle steps, by the engine's own command line. The arguments are fixed
// words and a container id from a list made a moment before; never a name, an
// image or anything a person typed. What the engine prints is untrusted: it is
// read within bounds, parsed strictly by form and stripped of control
// characters.

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	engineDocker = "docker"

	dockerTool = "/usr/bin/docker"
	podmanTool = "/usr/bin/podman"

	maxContainers      = 64
	maxContainerOutput = 1 << 20
	maxContainerName   = 64
	maxContainerImage  = 200
)

// The closed set of lifecycle steps.
var lifecycleSteps = []string{"start", "stop", "restart"}

// The refusals of the containers operations.
const (
	refusalEngineMissing = "engine_not_installed"
	refusalEngineOutput  = "engine_output_invalid"
	refusalEngineFailed  = "engine_cli_failed"
	refusalContainerGone = "container_gone"
)

var reContainerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// containerRow is one container as the page shows it.
type containerRow struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
	State string `json:"state"`
}

// containerStates are the words shown; any other word of an engine is "other".
var containerStates = []string{"created", "running", "paused", "restarting", "removing", "exited", "dead", "stopped"}

// engineTool is the program of an engine id of the closed list.
func engineTool(engine string) (string, bool) {
	switch engine {
	case engineRef:
		return podmanTool, true
	case engineDocker:
		return dockerTool, true
	}
	return "", false
}

// engineText keeps printable characters, at most max of them.
func engineText(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == max {
			break
		}
		if unicode.IsPrint(r) {
			b.WriteRune(r)
			n++
		}
	}
	return b.String()
}

func newRow(id, name, image, state string) (containerRow, bool) {
	if !reContainerID.MatchString(id) {
		return containerRow{}, false
	}
	state = strings.ToLower(state)
	if !slices.Contains(containerStates, state) {
		state = "other"
	}
	return containerRow{ID: id, Name: engineText(name, maxContainerName), Image: engineText(image, maxContainerImage), State: state}, true
}

var errEngineOutput = errors.New("containers: the engine's output has another form")

// parsePodman reads the JSON array of "podman ps --format json".
func parsePodman(out []byte) ([]containerRow, error) {
	var in []struct {
		ID    string   `json:"Id"`
		Names []string `json:"Names"`
		Image string   `json:"Image"`
		State string   `json:"State"`
	}
	if len(out) > maxContainerOutput || json.Unmarshal(out, &in) != nil {
		return nil, errEngineOutput
	}
	rows := []containerRow{}
	for _, c := range in {
		name := ""
		if len(c.Names) > 0 {
			name = c.Names[0]
		}
		row, ok := newRow(c.ID, name, c.Image, c.State)
		if !ok {
			return nil, errEngineOutput
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// parseDocker reads the one object per line of "docker ps --format json".
func parseDocker(out []byte) ([]containerRow, error) {
	if len(out) > maxContainerOutput {
		return nil, errEngineOutput
	}
	rows := []containerRow{}
	for _, line := range bytes.Split(out, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var c struct {
			ID    string `json:"ID"`
			Names string `json:"Names"`
			Image string `json:"Image"`
			State string `json:"State"`
		}
		if json.Unmarshal(line, &c) != nil {
			return nil, errEngineOutput
		}
		name, _, _ := strings.Cut(c.Names, ",")
		row, ok := newRow(c.ID, name, c.Image, c.State)
		if !ok {
			return nil, errEngineOutput
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// listContainers answers at most maxContainers of an engine's containers,
// running ones first, then by name; more says that some are not shown.
func (h packageHost) listContainers(ctx context.Context, engine string) (rows []containerRow, more bool, refusal string) {
	tool, ok := engineTool(engine)
	if !ok {
		return nil, false, refusalEngineMissing
	}
	format := "json"
	if engine == engineDocker {
		format = "{{json .}}"
	}
	out, code, err := h.run(ctx, tool, []string{"ps", "--all", "--no-trunc", "--format", format})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, refusalEngineMissing
	}
	if err != nil || code != 0 {
		return nil, false, refusalEngineFailed
	}
	if engine == engineDocker {
		rows, err = parseDocker(out)
	} else {
		rows, err = parsePodman(out)
	}
	if err != nil {
		return nil, false, refusalEngineOutput
	}
	slices.SortStableFunc(rows, func(a, b containerRow) int {
		if (a.State == "running") != (b.State == "running") {
			if a.State == "running" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	if len(rows) > maxContainers {
		return rows[:maxContainers], true, refusalNone
	}
	return rows, false, refusalNone
}

// controlContainer starts, stops or restarts one container. The engine is
// asked for its list again first: an id that is not in it is gone.
func (h packageHost) controlContainer(ctx context.Context, engine, step, id string) string {
	tool, ok := engineTool(engine)
	if !ok || !slices.Contains(lifecycleSteps, step) || !reContainerID.MatchString(id) {
		return refusalContainerGone
	}
	rows, _, refusal := h.listContainers(ctx, engine)
	if refusal != refusalNone {
		return refusal
	}
	if !slices.ContainsFunc(rows, func(r containerRow) bool { return r.ID == id }) {
		return refusalContainerGone
	}
	if _, code, err := h.run(ctx, tool, []string{step, id}); err != nil || code != 0 {
		return refusalEngineFailed
	}
	return refusalNone
}
