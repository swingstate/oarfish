// The settings of an own container (ADR 0019 A30): ports, memory, log size,
// variables and folders. The image stays the one that runs and no data is
// copied or removed. A change goes the way of a new container: a plan, then its
// run by id; where the container does not stay up, the old description returns.
package main

import (
	"context"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

// ownSettings answers the description of a container without its values.
func (h packageHost) ownSettings(ctx context.Context, name string) ownAnswer {
	if refusal := h.recoverUpdates(ctx); refusal != refusalNone {
		return ownAnswer{Code: refusal}
	}
	r, err := h.readOwn(name)
	if err != nil || r.Step != stepDone {
		return ownAnswer{Code: refusalContainerGone}
	}
	s := r.Spec
	s.Env = slices.Clone(s.Env)
	for i := range s.Env {
		s.Env[i] = owncontainer.Var{Name: s.Env[i].Name, Keep: true}
	}
	s.Change = true
	return ownAnswer{Code: refusalNone, Spec: &s}
}

// merged is the wanted description with the kept values in place, and what has
// to stay as it was.
func merged(want owncontainer.Spec, old owncontainer.Spec) (owncontainer.Spec, bool) {
	next := want
	next.Change = false
	next.Image, next.Args, next.Place, next.MinFreeGB = old.Image, old.Args, old.Place, old.MinFreeGB
	next.Env = slices.Clone(want.Env)
	for i, v := range next.Env {
		if !v.Keep {
			continue
		}
		j := slices.IndexFunc(old.Env, func(o owncontainer.Var) bool { return o.Name == v.Name })
		if j < 0 {
			return next, false
		}
		next.Env[i] = old.Env[j]
	}
	return next, true
}

// changeFacts refuses what the hardware cannot do. The ports the container
// holds itself do not count as taken.
func (h packageHost) changeFacts(ctx context.Context, next, old *owncontainer.Spec, on deployHost) string {
	switch {
	case on.memoryMB < uint64(next.MemoryMB):
		return refusalSmall
	case !on.memoryLimit:
		return refusalNoMemoryLimit
	}
	for _, p := range next.Ports {
		if slices.ContainsFunc(old.Ports, func(o owncontainer.Port) bool { return o.Host == p.Host && o.Proto == p.Proto }) {
			continue
		}
		if p.Proto == "tcp" && h.portBusy(p.Host) || p.Proto == "udp" && h.udpBusy(p.Host) {
			return refusalPortInUse
		}
	}
	return h.givenFolders(ctx, next)
}

// planChange checks a change and keeps it as the one plan. Nothing is asked of
// a registry: the image is there.
func (h packageHost) planChange(ctx context.Context, s *owncontainer.Spec, on deployHost, now time.Time) (string, *ownAnswerPlan) {
	r, err := h.readOwn(s.Name)
	if err != nil || r.Step != stepDone {
		return refusalContainerGone, nil
	}
	next, ok := merged(*s, r.Spec)
	if !ok || !next.ValidStored() {
		return refusalBadRequest, nil
	}
	if refusal := h.changeFacts(ctx, &next, &r.Spec, on); refusal != refusalNone {
		return refusal, nil
	}
	id, err := randomHex(32)
	if err != nil || h.dropPlans() != nil || h.keep(planName(id), ownPlan{Spec: next, Image: r.Image, Made: now.UTC(), Change: true}, maxOwnFile) != nil {
		return refusalEngineFailed, nil
	}
	return refusalNone, &ownAnswerPlan{ID: id, Registry: owncontainer.Registry(next.Image), Image: next.Image, Arch: h.goarch()}
}

// changeOwn makes the container anew with the planned description.
func (h packageHost) changeOwn(ctx context.Context, next *owncontainer.Spec, image string, on deployHost) string {
	r, err := h.readOwn(next.Name)
	if err != nil || r.Step != stepDone || r.Image != image {
		return refusalPlanGone
	}
	old := r.Spec
	if refusal := h.changeFacts(ctx, next, &old, on); refusal != refusalNone {
		return refusal
	}
	facts, ok := h.imageFacts(ctx, image)
	if !ok {
		return refusalEngineOutput
	}
	next.Cover(facts.volumes())
	if !next.ValidStored() {
		return refusalEngineFailed
	}
	// A kept previous version belongs to the old description.
	if p := h.previousOf(containerRow{Own: next.Name}); p != nil {
		if refusal := h.forgetPrevious(ctx, "", p); refusal != refusalNone {
			return refusal
		}
		r.Prev = nil
	}
	wasUp, _, listened := h.ownState(ctx, old.Container())
	change := *r
	change.Next, change.Step, change.Settings = next, stepRunning, true
	if h.keepOwn(change) != nil {
		return refusalEngineFailed
	}
	h.step("starting")
	if h.podman(ctx, "rm", "--force", "--ignore", old.Container()) &&
		h.startOwn(ctx, next, image, on.uid, on.gid) == refusalNone && h.stayOwn(ctx, next, published(next, listened)) {
		if !wasUp && !(h.podman(ctx, "stop", next.Container()) && h.startAtBoot(ctx, next.Container(), false)) {
			return refusalEngineFailed
		}
		if h.keepOwn(ownRecord{Spec: *next, Image: image, Step: stepDone}) != nil {
			return refusalEngineFailed
		}
		return refusalNone
	}
	return h.ownWayBack(ctx, change, on.uid, on.gid)
}
