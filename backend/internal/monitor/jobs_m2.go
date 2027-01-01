package monitor

// The jobs of stage M2 (ADR 0031 M6, ORB-MON-009 to -011): the packages of the
// operating system, the state of the apps and the own containers. Each reads
// through an operation of the root service; nothing is installed, restarted or
// downloaded.

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/metrics"
)

// SystemBroker is what the job of the operating system needs.
// *brokerclient.Client implements it.
type SystemBroker interface {
	Status(ctx context.Context, cid string) (brokerclient.Status, brokerclient.Code)
	OSState(ctx context.Context, cid string) (brokerclient.OSState, brokerclient.Code)
	OSCheck(ctx context.Context, cid string) brokerclient.Code
}

// AppsBroker is what the jobs of the apps need. *brokerclient.Client
// implements it.
type AppsBroker interface {
	ContainerList(ctx context.Context, engine, cid string) (brokerclient.ContainerList, brokerclient.Code)
	ContainerOwnCheck(ctx context.Context, cid string) ([]brokerclient.OwnImage, brokerclient.Code)
}

const (
	// osPoll is how soon the job of the system looks again while a look runs.
	osPoll = time.Minute
	// restartLoop is how many new restarts between two readings count as
	// "again and again".
	restartLoop = 3
	appEngine   = "podman"
)

// runOS starts os.check and reads the plan at a later wake, so that a look
// that takes minutes holds no other job back.
func (s *Service) runOS(ctx context.Context, now time.Time) jobOutcome {
	out := jobOutcome{checks: map[CheckID]checkState{}}
	at := now.UTC()
	failed := func() jobOutcome {
		out.failed = true
		out.checks[CheckSystem] = checkState{State: StateFailed, At: &at}
		return out
	}
	waiting := func() jobOutcome {
		out.postpone, out.keep, out.retry = true, true, osPoll
		out.checks[CheckSystem] = checkState{State: StateRunning, At: &at}
		return out
	}
	if s.cfg.System == nil {
		return failed()
	}
	status, code := s.cfg.System.Status(ctx, s.cfg.NewID())
	if code != brokerclient.CodeSuccess {
		return failed()
	}
	if !slices.Contains(status.Operations, "os.check") {
		// The root programs of an earlier release.
		out.checks[CheckSystem] = checkState{State: StateAbsent, At: &at}
		return out
	}
	state, code := s.cfg.System.OSState(ctx, s.cfg.NewID())
	if code != brokerclient.CodeSuccess {
		return failed()
	}
	if state.Running != nil {
		return waiting()
	}
	s.mu.Lock()
	started := s.osStarted
	s.osStarted = time.Time{}
	s.mu.Unlock()
	if started.IsZero() {
		switch code := s.cfg.System.OSCheck(ctx, s.cfg.NewID()); code {
		case brokerclient.CodeAccepted:
			s.mu.Lock()
			s.osStarted = now
			s.mu.Unlock()
			return waiting()
		case brokerclient.CodeRateLimited:
			// Somebody looked within the last hours: that plan counts.
		case brokerclient.CodeBusy, brokerclient.CodeOSBusy:
			out.postpone = true
			return out
		default:
			return failed()
		}
	}
	plan := state.Plan
	if plan == nil {
		return failed()
	}
	checked, err := time.Parse(time.RFC3339, plan.CheckedAt)
	if err != nil || !started.IsZero() && checked.Before(started.Truncate(time.Second)) {
		return failed() // the look that was started left no plan
	}
	at = checked.UTC()
	if plan.Incomplete && len(plan.Packages) == 0 {
		return failed() // never "no updates" from lists that could not be read
	}
	cs := checkState{State: StateOK, At: &at}
	if n := max(plan.Total, len(plan.Packages)); n > 0 {
		security := 0
		for _, p := range plan.Packages {
			if p.Kind == "security" {
				security++
			}
		}
		level := metrics.LevelInformational
		if security > 0 {
			level = metrics.LevelRelevant
		}
		cs.State, cs.Params = StateFinding, map[string]any{"count": n, "security": security}
		out.findings = append(out.findings, finding("os_updates", "os_updates", level, at, cs.Params))
	}
	if plan.Reboot {
		cs.State = StateFinding
		out.findings = append(out.findings, finding("os_reboot", "os_reboot", metrics.LevelInformational, at, nil))
	}
	out.checks[CheckSystem] = cs
	return out
}

// runApps reads the apps: one that should run and does not, is unhealthy, or
// restarts again and again is a finding (ORB-MON-010). What a person stopped
// is not a fault. Oarfish restarts nothing.
func (s *Service) runApps(ctx context.Context, now time.Time) jobOutcome {
	out := jobOutcome{checks: map[CheckID]checkState{}}
	at := now.UTC()
	both := func(state string) {
		out.checks[CheckApps] = checkState{State: state, At: &at}
		out.checks[CheckAppUpdates] = checkState{State: state, At: &at}
	}
	if s.cfg.Apps == nil || s.cfg.ContainersOn != nil && !s.cfg.ContainersOn(ctx) {
		both(StateAbsent)
		return out
	}
	list, code := s.cfg.Apps.ContainerList(ctx, appEngine, s.cfg.NewID())
	switch code {
	case brokerclient.CodeSuccess:
	case brokerclient.CodeBusy, brokerclient.CodeRateLimited, brokerclient.CodeOSBusy:
		out.postpone = true
		return out
	case brokerclient.CodeHostNotManaged, brokerclient.CodeEngineMissing:
		both(StateAbsent) // no engine set up: there are no apps
		return out
	default:
		out.failed = true
		both(StateFailed)
		return out
	}
	s.mu.Lock()
	before := s.restarts
	s.restarts = map[string]int{}
	apps, updates := 0, 0
	var memory int64
	var faults []metrics.Alert
	for _, r := range list.Rows {
		name := r.Own
		if name == "" {
			name = r.Template
		}
		if name == "" {
			continue // not an app of Oarfish
		}
		apps++
		memory += r.MemoryKiB
		if r.Update {
			updates++
		}
		s.restarts[name] = r.Restarts
		if !r.Expected {
			continue
		}
		seen, known := before[name]
		params := map[string]any{"app": name}
		switch {
		case r.State == "restarting" || known && r.Restarts-seen >= restartLoop:
			faults = append(faults, finding("app_restarts:"+name, "app_restarts", metrics.LevelRelevant, at, params))
		case r.State != "running" || r.PartDown:
			faults = append(faults, finding("app_down:"+name, "app_down", metrics.LevelRelevant, at, params))
		case r.Health == "unhealthy":
			faults = append(faults, finding("app_unhealthy:"+name, "app_unhealthy", metrics.LevelRelevant, at, params))
		}
	}
	s.mu.Unlock()
	sort.Slice(faults, func(i, j int) bool { return strings.Compare(faults[i].ID, faults[j].ID) < 0 })
	// One place is kept for the hint of the updates.
	faults = faults[:min(len(faults), maxFindingsPerJob-1)]
	state := StateOK
	if apps == 0 {
		state = StateAbsent
	}
	out.checks[CheckApps] = checkState{State: state, At: &at, Params: map[string]any{"apps": apps, "memory_kib": int(memory)}}
	out.checks[CheckAppUpdates] = checkState{State: state, At: &at}
	if len(faults) > 0 {
		out.checks[CheckApps] = checkState{State: StateFinding, At: &at, Params: map[string]any{"apps": apps, "faults": len(faults), "memory_kib": int(memory)}}
	}
	out.findings = faults
	if updates > 0 {
		params := map[string]any{"count": updates}
		out.checks[CheckAppUpdates] = checkState{State: StateFinding, At: &at, Params: params}
		out.findings = append(out.findings, finding("app_updates", "app_updates", metrics.LevelInformational, at, params))
	}
	return out
}

// checkOwnImages adds to the job of the app list what the registries say about
// the tags of the own containers (ORB-MON-011): a hint only, never an update.
// "unknown" is not "current": with one the check is not "in Ordnung".
func (s *Service) checkOwnImages(ctx context.Context, now time.Time, out *jobOutcome) {
	at := now.UTC()
	set := func(state string, params map[string]any) {
		out.checks[CheckOwnImages] = checkState{State: state, At: &at, Params: params}
	}
	if s.cfg.Apps == nil {
		set(StateAbsent, nil)
		return
	}
	images, code := s.cfg.Apps.ContainerOwnCheck(ctx, s.cfg.NewID())
	switch code {
	case brokerclient.CodeSuccess:
	case brokerclient.CodeHostNotManaged, brokerclient.CodeEngineMissing:
		set(StateAbsent, nil)
		return
	case brokerclient.CodeBusy, brokerclient.CodeRateLimited, brokerclient.CodeOSBusy:
		return // the last result stays
	default:
		set(StateFailed, nil)
		return
	}
	newer, unknown := 0, 0
	for _, i := range images {
		switch i.State {
		case "newer":
			newer++
		case "unknown":
			unknown++
		}
	}
	switch {
	case newer > 0:
		params := map[string]any{"count": newer}
		set(StateFinding, params)
		out.findings = append(out.findings, finding("own_image_updates", "own_image_updates", metrics.LevelInformational, at, params))
	case unknown > 0:
		set(StateFailed, nil)
	case len(images) == 0:
		set(StateAbsent, nil)
	default:
		set(StateOK, nil)
	}
}

// finding is a dashboard hint of a job, with the time of its reading.
func finding(id, key, level string, at time.Time, data map[string]any) metrics.Alert {
	params := map[string]any{"read_at": at.Format(time.RFC3339)}
	for k, v := range data {
		params[k] = v
	}
	message := func(part string) metrics.Message {
		return metrics.Message{Key: "alert." + key + "." + part, Params: params}
	}
	return metrics.Alert{ID: id, Level: level, Cause: message("cause"), Impact: message("impact"), NextStep: message("next")}
}

// supersededDrive says whether a stored drive warning was overtaken by a later
// reading, made by the page Speicher, that no longer warns (s.mu held).
func (s *Service) supersededDrive(f metrics.Alert) bool {
	drive, ok := strings.CutPrefix(f.ID, "drive_health:")
	if !ok || s.cfg.DriveWarnings == nil {
		return false
	}
	stamp, _ := f.Cause.Params["read_at"].(string)
	read, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return false
	}
	warn, at := s.cfg.DriveWarnings()
	return at.Truncate(time.Second).After(read) && !slices.Contains(warn, drive)
}

// drivesFineSince says whether every drive warning of the findings was
// overtaken (s.mu held).
func (s *Service) drivesFineSince(findings []metrics.Alert) bool {
	n := 0
	for _, f := range findings {
		if strings.HasPrefix(f.ID, "drive_health:") {
			if !s.supersededDrive(f) {
				return false
			}
			n++
		}
	}
	return n > 0
}
