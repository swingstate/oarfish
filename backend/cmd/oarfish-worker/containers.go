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
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	engineDocker = "docker"

	dockerTool = "/usr/bin/docker"
	podmanTool = "/usr/bin/podman"

	maxContainers      = 64
	maxContainerOutput = 1 << 20
	maxContainerName   = 64
	maxContainerImage  = 200
	maxAppMarks        = 64
)

// The classes and operations of the containers (ADR 0019 C4). Podman's class
// runs the engine as its own user, the other one reaches the root engine
// Docker, which Oarfish only reads and steers.
const (
	classContainers     = "containers"
	classContainersRoot = "containers-root"
	// classContainersDeploy is the class containers with time for a download.
	classContainersDeploy = "containers-deploy"

	opContainersList    = "containers.list"
	opContainersStart   = "containers.start"
	opContainersStop    = "containers.stop"
	opContainersRestart = "containers.restart"
	opContainersUse     = "containers.engine_use"
	opContainersDeploy  = "containers.deploy"
	opContainersRemove  = "containers.remove"
	opContainersUpdate  = "containers.update"

	listDeadline = 15 * time.Second
	stepDeadline = 45 * time.Second
	// deployDeadline: a small image on a slow card.
	deployDeadline = 10 * time.Minute
)

// isContainersOp: the operations on the containers of an engine.
func isContainersOp(op string) bool {
	return op == opContainersSettings || op == opContainersInspect || op == opContainersLogs || op == opContainersRecover || op == opContainersList || op == opContainersSizes || op == opContainersOwnCheck || op == opContainersImages || op == opContainersImageRemove || op == opContainersUse || op == opContainersDeploy || op == opContainersRemove || op == opContainersAutoSet || isUpdateOp(op) || op == opOwnCreate || isOwnStream(op) || isLifecycleOp(op)
}

// isOwnStream: the operations that get their input on the socket.
func isOwnStream(op string) bool {
	return op == opOwnPlan || op == opOwnSettings || op == opOwnFolders || op == opRegistrySet
}

func isLifecycleOp(op string) bool {
	return op == opContainersStart || op == opContainersStop || op == opContainersRestart
}

// containersClass is the class that carries the operations of an engine.
func containersClass(engine string) string {
	if engine == engineDocker {
		return classContainersRoot
	}
	return classContainers
}

// containerList is the member containers of a result.
type containerList struct {
	Rows []containerRow `json:"rows"`
	More bool           `json:"more"`
	// Marks of the versions the list in use has (ADR 0023 C), Podman only.
	Marks []appMark `json:"marks,omitempty"`
}

// appMark is one "Verified" mark of an app of the list.
type appMark struct {
	Template string `json:"template"`
	Board    string `json:"board"`
	System   string `json:"system"`
	Oarfish  string `json:"oarfish"`
	Date     string `json:"date"`
}

// runContainers carries the four operations of the containers.
func runContainers(h packageHost, req request, res *result) {
	deadline := listDeadline
	switch {
	case isLifecycleOp(req.Op), req.Op == opContainersInspect, req.Op == opContainersLogs, req.Op == opContainersRemove, req.Op == opContainersSizes, req.Op == opContainersImages, req.Op == opContainersImageRemove, req.Op == opContainersSettings:
		deadline = stepDeadline
	case req.Op == opContainersDeploy, req.Op == opContainersRecover, isUpdateOp(req.Op), req.Op == opOwnCreate:
		deadline = deployDeadline
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	if req.Engine == engineRef {
		as, ok := h.asEngine()
		if !ok {
			refusal := refusalEngineMissing
			res.Refusal = &refusal
			return
		}
		h = as
	} else if h.answers != nil {
		h.run = h.answers
	}
	if req.Engine == engineRef && changesContainers(req.Op) {
		h.foldersChanging()
		defer h.foldersChanged()
	}
	if req.Op == opContainersUse {
		refusal := h.useEngine(req.Preflight)
		res.Refusal = &refusal
		return
	}
	if req.Op == opContainersList {
		rows, more, refusal := h.listContainers(ctx, req.Engine)
		if refusal == refusalNone && req.Engine != engineDocker {
			h.keepStoppedApps(ctx, rows)
			h.addUsage(ctx, rows)
			h.noteFolders(ctx, rows)
			markUpdates(rows)
			h.addAppState(ctx, rows)
			h.markPrevious(rows)
			h.markAuto(rows)
			markSettable(rows)
		}
		res.Refusal = &refusal
		if refusal == refusalNone {
			res.Containers = &containerList{Rows: rows, More: more}
			if req.Engine != engineDocker {
				res.Containers.Marks = appMarks()
			}
		}
		return
	}
	switch req.Op {
	case opContainersSettings:
		view, refusal := h.appSettingsView(ctx, req.Container, h.deployFacts(deployChoice{}))
		res.Settings, res.Refusal = view, &refusal
		return
	case opContainersSettingsSet:
		refusal := h.setSettings(ctx, req.Container, *req.Settings, h.deployFacts(deployChoice{}))
		res.Refusal = &refusal
		return
	case opContainersInspect:
		details, refusal := h.inspectContainer(ctx, req.Engine, req.Container)
		res.Details, res.Refusal = details, &refusal
		return
	case opContainersLogs:
		log, refusal := h.containerEnd(ctx, req.Engine, req.Container, req.Lines)
		res.Log, res.Refusal = log, &refusal
		return
	case opContainersRecover:
		refusal := h.recoverUpdates(ctx)
		res.Refusal = &refusal
		return
	case opContainersImages:
		images, refusal := h.listImages(ctx)
		res.Refusal = &refusal
		if refusal == refusalNone {
			res.Images = &images
		}
		return
	case opContainersImageRemove:
		refusal := h.removeImage(ctx, req.Image)
		res.Refusal = &refusal
		return
	case opContainersOwnCheck:
		images, refusal := h.checkOwnImages(ctx, h.deployFacts(deployChoice{}))
		res.Refusal = &refusal
		if refusal == refusalNone {
			res.OwnImages = &images
		}
		return
	case opContainersSizes:
		sizes, refusal := h.containerSizes(ctx)
		res.Refusal = &refusal
		if refusal == refusalNone {
			res.Sizes = &sizes
		}
		return
	case opContainersDeploy:
		refusal := h.deploy(ctx, *req.Deploy, h.deployFacts(*req.Deploy))
		res.Refusal = &refusal
		return
	case opOwnCreate:
		refusal := h.createOwn(ctx, req.Plan, time.Now())
		res.Refusal = &refusal
		return
	case opContainersUpdate:
		refusal := h.updateContainer(ctx, req.Container, h.deployFacts(deployChoice{}))
		res.Refusal = &refusal
		return
	case opContainersAutoUpdate:
		refusal := h.autoUpdate(ctx, req.Container, h.deployFacts(deployChoice{}))
		res.Refusal = &refusal
		return
	case opContainersAutoSet:
		refusal := h.setAuto(ctx, req.Container, req.Auto)
		res.Refusal = &refusal
		return
	case opContainersUpdateBack, opContainersUpdateForget:
		refusal := h.previousStep(ctx, req.Op, req.Container, h.deployFacts(deployChoice{}))
		res.Refusal = &refusal
		return
	case opContainersRemoveData:
		h.step("removing")
		refusal := h.removeWithData(ctx, req.Container)
		res.Refusal = &refusal
		return
	case opContainersRemove:
		refusal := h.removeContainer(ctx, req.Container)
		res.Refusal = &refusal
		return
	}
	// An app set up before keepDropIn existed gets it with its next start.
	if req.Engine == engineRef && req.Op != opContainersStop {
		h.keepStartedApps()
	}
	refusal := h.controlContainer(ctx, req.Engine, strings.TrimPrefix(req.Op, "containers."), req.Container)
	res.Refusal = &refusal
}

// useEngine checks that the Docker the person confirmed is still the one the
// page showed: its program is there and nothing else has changed it.
func (h packageHost) useEngine(preflight string) string {
	switch programFact(h.path(dockerTool)) {
	case "absent":
		return refusalEngineMissing
	case "unknown":
		return refusalEngineFailed
	}
	if preflightID("package", engineDocker, "foreign") != preflight {
		return "host_changed"
	}
	return refusalNone
}

// asEngine is the host with everything run as the engine's user.
func (h packageHost) asEngine() (packageHost, bool) {
	run, ok := h.asEngineUser()
	if !ok {
		return h, false
	}
	h.run = run
	if h.logs == nil && h.userRun == nil {
		on := h.deployFacts(deployChoice{})
		h.logs = tailAsUser(uint32(on.uid), uint32(on.gid))
	}
	if h.talk == nil && h.userRun == nil {
		on := h.deployFacts(deployChoice{})
		h.talk = talkAsUser(uint32(on.uid), uint32(on.gid))
	}
	return h, true
}

// asEngineUser answers a run function that starts a program as the engine's
// user, in its home and with its runtime folder. The worker itself stays root:
// it has to read the broker's request.
func (h packageHost) asEngineUser() (func(context.Context, string, []string) ([]byte, int, error), bool) {
	line, found, ok := h.userLine(engineUser)
	f := strings.Split(line, ":")
	if !ok || !found || len(f) < 7 {
		return nil, false
	}
	uid, errU := strconv.ParseUint(f[2], 10, 32)
	gid, errG := strconv.ParseUint(f[3], 10, 32)
	if errU != nil || errG != nil || uid == 0 || f[5] != engineHome {
		return nil, false
	}
	as := h.userRun
	if as == nil {
		as = runAsUser
	}
	return as(uint32(uid), uint32(gid)), true
}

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
	// Template: the template Oarfish deployed it from; empty for any other.
	Template string `json:"template,omitempty"`
	// Port: where such a container is reached on the hardware.
	Port int `json:"port,omitempty"`
	// HTTPS: the service answers HTTPS on that port (ADR 0012 A10).
	HTTPS bool `json:"https,omitempty"`
	// Own: the name of an own container (ADR 0023 D); it has no template.
	Own string `json:"own,omitempty"`
	// Update: the app list has another version of this app.
	Update bool `json:"update,omitempty"`
	// Current: it runs the version the list in use has.
	Current bool `json:"current,omitempty"`
	// Previous: the version before the last update is kept.
	Previous bool `json:"previous,omitempty"`
	// Settable: the settings of this app can be changed (ADR 0019 A30).
	Settable bool `json:"settable,omitempty"`
	// part: this container is the part of the template's app; not shown.
	part string
	// What a running container uses (ADR 0019 A14).
	MemoryKiB  int64 `json:"memory_kib,omitempty"`
	CPUPercent int   `json:"cpu_percent,omitempty"`
	// PartID and PartIDs: the further containers of the app, the one that holds
	// its network and the others; their use counts to the app.
	PartID  string   `json:"part_id,omitempty"`
	PartIDs []string `json:"part_ids,omitempty"`
	// Health, Restarts, Expected (it should run, ADR 0019 A27) and PartDown
	// of an app (ADR 0031 M6). Nothing from environment, command or logs.
	Health   string `json:"health,omitempty"`
	Restarts int    `json:"restarts,omitempty"`
	Expected bool   `json:"expected,omitempty"`
	PartDown bool   `json:"part_down,omitempty"`
	// Auto: a person allowed automatic updates. Held: the version of the
	// list is not installed by itself (ADR 0031 M7).
	Auto bool `json:"auto,omitempty"`
	Held bool `json:"held,omitempty"`
}

// allIDs are the container of a row and those of its parts.
func (r containerRow) allIDs() []string {
	ids := []string{r.ID}
	if r.PartID != "" {
		ids = append(ids, r.PartID)
	}
	return append(ids, r.PartIDs...)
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
		// Labels of the image and of the run; only Oarfish's own is read.
		Labels map[string]string `json:"Labels"`
		Ports  []struct {
			HostPort int    `json:"host_port"`
			Protocol string `json:"protocol"`
		} `json:"Ports"`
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
		if t := c.Labels[templateLabel]; containerTemplates[t].image != "" {
			row.Template = t
			row.HTTPS = containerTemplates[t].https
			for _, p := range c.Ports {
				if p.HostPort >= firstPort && p.HostPort <= lastPort {
					row.Port = p.HostPort
					break
				}
			}
		}
		row.part = c.Labels[partLabel]
		// Both the label and the name have to say so.
		if own := c.Labels[ownLabel]; own != "" && owncontainer.ValidName(own) && name == owncontainer.Prefix+own {
			row.Own, row.Template, row.part = own, "", ""
			for _, p := range c.Ports {
				if p.Protocol == "tcp" && p.HostPort >= 1024 && p.HostPort <= 65535 {
					row.Port = p.HostPort
					break
				}
			}
		}
		// A part publishes the port of its app.
		if len(containerTemplates[row.part].parts) > 0 && len(c.Ports) > 0 {
			for _, port := range c.Ports {
				if port.HostPort >= firstPort && port.HostPort <= lastPort {
					row.Port = port.HostPort
				}
			}
		}
		rows = append(rows, row)
	}
	return joinParts(rows), nil
}

// joinParts gives an app the port its first part publishes and hides the
// parts.
func joinParts(rows []containerRow) []containerRow {
	out := []containerRow{}
	for _, r := range rows {
		if len(containerTemplates[r.part].parts) > 0 {
			continue
		}
		for _, p := range rows {
			switch {
			case r.Template == "" || p.part != r.Template:
			case p.Name == "oarfish-"+r.Template+"-"+containerTemplates[r.Template].parts[0].name:
				r.Port, r.PartID = p.Port, p.ID
			default:
				r.PartIDs = append(r.PartIDs, p.ID)
			}
		}
		out = append(out, r)
	}
	return out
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
	i := slices.IndexFunc(rows, func(r containerRow) bool { return r.ID == id })
	if i < 0 {
		return refusalContainerGone
	}
	// An app with parts uses the network of one of them: that one starts first
	// and stops last.
	ids := []string{id}
	if engine == engineRef && rows[i].Template != "" {
		ids = append(ids, containerNames(rows[i].Template)[1:]...)
	}
	atBoot := engine == engineRef && h.startsAtBoot(rows[i])
	var steps [][]string
	stop := func() {
		for _, c := range ids {
			steps = append(steps, []string{"stop", c})
		}
	}
	start := func(verb string) {
		for _, c := range slices.Backward(ids) {
			steps = append(steps, []string{verb, c})
		}
	}
	switch {
	case step == "stop":
		stop()
	// "podman restart" can start before the old network process has let go of
	// the published ports, and the app stays stopped (seen with podman 5.4.2).
	case step == "restart" && engine == engineRef:
		stop()
		start("start")
	default:
		start(step)
	}
	for _, args := range steps {
		// Before a start, so that it also holds for a start that fails.
		if atBoot && args[0] == "start" && !h.startAtBoot(ctx, args[1], true) {
			return refusalEngineFailed
		}
		// Podman reports a failure for a container whose process was already
		// gone, and has it as stopped afterwards.
		if _, code, err := h.run(ctx, tool, args); (err != nil || code != 0) && (args[0] != "stop" || !h.isStopped(ctx, tool, args[1])) {
			return refusalEngineFailed
		}
		// Only a stop the person asked for: that of a restart is followed by
		// a start.
		if atBoot && step == "stop" && !h.startAtBoot(ctx, args[1], false) {
			return refusalEngineFailed
		}
	}
	return refusalNone
}

// isStopped asks the engine whether a container does not run.
func (h packageHost) isStopped(ctx context.Context, tool, id string) bool {
	out, code, err := h.run(ctx, tool, []string{"inspect", "--type", "container", "--format", "{{.State.Running}}", id})
	return err == nil && code == 0 && strings.TrimSpace(string(out)) == "false"
}

// appMarks are the marks of the apps the list in use offers.
func appMarks() []appMark {
	var out []appMark
	for _, id := range slices.Sorted(maps.Keys(containerTemplates)) {
		t := containerTemplates[id]
		if t.blocked {
			continue
		}
		for _, m := range t.marks {
			if len(out) == maxAppMarks {
				return out
			}
			out = append(out, appMark{Template: id, Board: m.Board, System: m.System, Oarfish: m.Oarfish, Date: m.Date})
		}
	}
	return out
}

// markUpdates marks the apps for which the list in use has another version, and
// those that run the version it has.
func markUpdates(rows []containerRow) {
	for i, r := range rows {
		t, ok := containerTemplates[r.Template]
		rows[i].Update = ok && !t.blocked && r.Name == "oarfish-"+r.Template && reImageRef.MatchString(r.Image) && r.Image != t.image
		rows[i].Current = ok && !t.blocked && r.Image == t.image
	}
}
