// Updating an own container (ADR 0023 D3) goes the way of section B: download,
// stop, copy its own folders, start, look, and back when it does not run.
// Existing folders of a drive are not copied. No list says how to ask a foreign
// image whether it works: it has to stay up, and the ports inside that the old
// version listened on have to be listened on again.
package main

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	// ownSteady: how long the new version has to run without a restart.
	ownSteady = 15 * time.Second
	ownBoot   = 90 * time.Second
)

// ownFolder is the folder of an own container, "" when it has none.
func (h packageHost) ownFolder(s *owncontainer.Spec) (string, bool) {
	if len(s.Own()) == 0 {
		return "", true
	}
	base, ok := h.appBase(s.Place)
	return base + "/" + appsFolder + "/" + s.Key(), ok
}

// ownState reads whether the container runs, how often the engine started it
// again, and the ports something listens on inside. The engine's own forwarder
// takes a connection whether or not anything answers behind it, so the ports
// are read from the network of the container.
func (h packageHost) ownState(ctx context.Context, name string) (running bool, restarts string, ports []int) {
	out, code, err := h.run(ctx, podmanTool, []string{"inspect", "--type", "container", "--format", "{{.State.Running}} {{.State.Pid}} {{.RestartCount}}", name})
	f := strings.Fields(string(out))
	if err != nil || code != 0 || len(f) != 3 || f[0] != "true" {
		return false, "", nil
	}
	pid, err := strconv.Atoi(f[1])
	if err != nil || pid <= 1 {
		return false, "", nil
	}
	for _, table := range []string{"tcp", "tcp6"} {
		b, err := readBounded(h.path("/proc/"+strconv.Itoa(pid)+"/net/"+table), 1<<20)
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(b)) {
			c := strings.Fields(line)
			if len(c) < 4 || c[3] != "0A" {
				continue
			}
			i := strings.LastIndexByte(c[1], ':')
			if p, err := strconv.ParseUint(c[1][i+1:], 16, 16); err == nil && !slices.Contains(ports, int(p)) {
				ports = append(ports, int(p))
			}
		}
	}
	return true, f[2], ports
}

// published are the ports inside that lead out by TCP and are in have.
func published(s *owncontainer.Spec, have []int) []int {
	var out []int
	for _, p := range s.Ports {
		if p.Proto == "tcp" && slices.Contains(have, p.Inside) {
			out = append(out, p.Inside)
		}
	}
	return out
}

// steady waits until the container listens where it did and then stays up.
func (h packageHost) steady(ctx context.Context, name string, want []int) bool {
	ctx, cancel := context.WithTimeout(ctx, ownBoot)
	defer cancel()
	pause, need := 3*time.Second, int(ownSteady/(3*time.Second))
	if h.pause > 0 {
		pause = h.pause
	}
	good, down, tries, last := 0, 0, 0, ""
	for ; tries < int(ownBoot/(3*time.Second)); tries++ {
		running, restarts, have := h.ownState(ctx, name)
		if running && (good == 0 || restarts == last) && !slices.ContainsFunc(want, func(p int) bool { return !slices.Contains(have, p) }) {
			good++
		} else {
			good = 0
		}
		last = restarts
		if good > need {
			return true
		}
		// It ended and the engine gave up.
		if down++; running {
			down = 0
		}
		if down > need {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pause):
		}
	}
	return false
}

// updateOwn looks for a newer image under the same name and changes to it.
func (h packageHost) updateOwn(ctx context.Context, row containerRow, on deployHost) string {
	r, err := h.readOwn(row.Own)
	if err != nil || r.Step != stepDone {
		return refusalEngineFailed
	}
	s := &r.Spec
	if s.Pinned() {
		return refusalExists
	}
	switch {
	case on.freeBytes < uint64(s.MinFreeGB)<<30:
		return refusalNoSpace
	case !on.memoryLimit:
		return refusalNoMemoryLimit
	}
	if refusal := h.givenFolders(ctx, s); refusal != refusalNone {
		return refusal
	}
	folder, ok := h.ownFolder(s)
	if !ok {
		return refusalFolder
	}
	h.step("downloading")
	image, refusal := h.resolve(ctx, s.Image, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal
	}
	if image == r.Image {
		return refusalExists
	}
	image, facts, refusal := h.fetchOwn(ctx, image, s.MinFreeGB, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal
	}
	// An image without a list shows only now whether it is another one.
	if image == r.Image {
		return refusalExists
	}
	next := *s
	next.Folders = slices.Clone(s.Folders)
	next.Cover(facts.volumes())
	if !next.ValidStored() {
		return refusalEngineFailed
	}
	if p := h.previousOf(row); p != nil {
		if refusal := h.forgetPrevious(ctx, "", p); refusal != refusalNone {
			return refusal
		}
		r.Prev = nil
	}
	if folder != "" {
		if !h.dropCopy(ctx, folder) {
			return refusalFolder
		}
		if refusal := h.roomFor(ctx, folder, ownSubs(s)); refusal != refusalNone {
			return refusal
		}
	}
	wasUp, _, listened := h.ownState(ctx, s.Container())
	change := *r
	change.Next, change.Step = &next, stepCopying
	if h.keepOwn(change) != nil {
		return refusalEngineFailed
	}
	h.step("copying")
	if !h.podman(ctx, "stop", s.Container()) || !h.copyFolders(ctx, folder, ownSubs(s)) {
		return h.restartOwn(ctx, *r, wasUp)
	}
	change.Step = stepRunning
	if h.keepOwn(change) != nil {
		return h.restartOwn(ctx, *r, wasUp)
	}
	h.step("starting")
	if h.podman(ctx, "rm", "--force", "--ignore", s.Container()) &&
		h.startOwn(ctx, &next, image, on.uid, on.gid) == refusalNone && h.stayOwn(ctx, &next, published(s, listened)) {
		if h.keepOwn(ownRecord{Spec: next, Image: image, Step: stepDone, Prev: &ownBefore{Spec: *s, Image: r.Image}}) != nil {
			return refusalEngineFailed
		}
		return refusalNone
	}
	return h.ownWayBack(ctx, *r, on.uid, on.gid)
}

func ownSubs(s *owncontainer.Spec) []string {
	var out []string
	for _, f := range s.Own() {
		out = append(out, f.Sub())
	}
	return out
}

// restartOwn starts the container that was only stopped.
func (h packageHost) restartOwn(ctx context.Context, r ownRecord, start bool) string {
	if start && r.Spec.Boot && !h.startAtBoot(ctx, r.Spec.Container(), true) {
		return refusalUpdateFailed
	}
	if start && !h.podman(ctx, "start", r.Spec.Container()) {
		return refusalUpdateFailed
	}
	r.Step, r.Next, r.Settings = stepDone, nil, false
	if h.keepOwn(r) != nil {
		return refusalUpdateFailed
	}
	return refusalRolledBack
}

// ownWayBack puts the copies back and starts the old image.
func (h packageHost) ownWayBack(ctx context.Context, r ownRecord, uid, gid int) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wayBackDeadline)
	defer cancel()
	folder, ok := h.ownFolder(&r.Spec)
	if !ok || !h.podman(ctx, "rm", "--force", "--ignore", r.Spec.Container()) || !r.Settings && !h.foldersBack(ctx, folder, ownSubs(&r.Spec)) ||
		h.givenFolders(ctx, &r.Spec) != refusalNone || h.startOwn(ctx, &r.Spec, r.Image, uid, gid) != refusalNone {
		return refusalUpdateFailed
	}
	if r.Spec.Boot && !h.podman(ctx, "update", "--restart", "always", r.Spec.Container()) {
		return refusalUpdateFailed
	}
	return h.restartOwn(ctx, r, false)
}

// recoverOwn finishes an update that a power cut ended.
func (h packageHost) recoverOwn(ctx context.Context) {
	files, _ := filepath.Glob(filepath.Join(h.stateDir, appsDir, "own", "*.json"))
	for _, f := range files {
		r, err := h.readOwn(strings.TrimSuffix(filepath.Base(f), ".json"))
		if err != nil || r.Step == stepDone {
			continue
		}
		if r.Step == stepCopying {
			h.restartOwn(ctx, *r, true)
			continue
		}
		on := h.deployFacts(deployChoice{})
		h.ownWayBack(ctx, *r, on.uid, on.gid)
	}
}
