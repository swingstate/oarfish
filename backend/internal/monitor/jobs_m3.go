package monitor

// The job of the automatic updates (ADR 0031 M7, ORB-MON-014, -015). It looks
// every quarter of an hour and updates only at night, one app after the other.
// What may be updated is decided at the root side: the stored consent, the
// signed list and the versions that are not to be tried again.

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/metrics"
)

// UpdateBroker is what the job of the automatic updates needs.
// *brokerclient.Client implements it.
type UpdateBroker interface {
	ContainerList(ctx context.Context, engine, cid string) (brokerclient.ContainerList, brokerclient.Code)
	ContainerAutoUpdate(ctx context.Context, id, cid string) brokerclient.Code
	OperationStatus(ctx context.Context, operation, cid string) (brokerclient.Operation, brokerclient.Code)
}

const (
	// The window of the automatic updates, local time.
	autoFrom  = 3
	autoUntil = 5
	// autoPoll is how soon the job looks again while an update runs.
	autoPoll = time.Minute
	// autoGiveUp ends the wait for an update that never reports its end.
	autoGiveUp = time.Hour
)

// autoRun is the memory of the job. Losing it (a restart of the core) costs
// nothing: what must not be tried again is stored by root.
type autoRun struct {
	// cid and app: the update that runs.
	cid, app string
	since    time.Time
	// day is the night the two maps belong to: the apps already tried, and
	// the reason of those left out.
	day     string
	tried   map[string]bool
	skipped map[string]string
}

// skipKind names the plain reason of an update that did not happen.
func skipKind(code brokerclient.Code) string {
	switch code {
	case brokerclient.CodeAppStopped:
		return "stopped"
	case brokerclient.CodeNotEnoughSpace, brokerclient.CodeNoMemoryLimit, brokerclient.CodeHardwareSmall:
		return "space"
	case brokerclient.CodeAccountRequired:
		return "account"
	}
	return "other"
}

func rowApp(r brokerclient.Container) string {
	if r.Own != "" {
		return "" // an own container is never updated by itself
	}
	return r.Template
}

func (s *Service) runAutoUpdate(ctx context.Context, now time.Time) jobOutcome {
	out := jobOutcome{checks: map[CheckID]checkState{}}
	at := now.UTC()
	set := func(state string, params map[string]any) {
		out.checks[CheckAutoUpdate] = checkState{State: state, At: &at, Params: params}
	}
	if s.cfg.Updates == nil || s.cfg.ContainersOn != nil && !s.cfg.ContainersOn(ctx) {
		set(StateAbsent, nil)
		return out
	}
	s.autoMu.Lock()
	defer s.autoMu.Unlock()
	a := &s.auto
	local := now.Local()
	if day := local.Format("2006-01-02"); a.day != day {
		a.day, a.tried, a.skipped = day, map[string]bool{}, map[string]string{}
	}
	wait := func() jobOutcome {
		out.postpone, out.keep, out.retry = true, true, autoPoll
		set(StateRunning, nil)
		return out
	}
	if a.cid != "" {
		op, code := s.cfg.Updates.OperationStatus(ctx, a.cid, s.cfg.NewID())
		if (code != brokerclient.CodeSuccess && code != brokerclient.CodeOperationNotFound || code == brokerclient.CodeSuccess && !op.Done) && now.Sub(a.since) < autoGiveUp {
			return wait()
		}
		result := op.Result
		if result == "" {
			result = brokerclient.CodeEndedWithoutResult
		}
		if s.cfg.Audit != nil {
			s.cfg.Audit(a.cid, result)
		}
		if result != brokerclient.CodeSuccess {
			a.skipped[a.app] = skipKind(result)
		}
		a.cid, a.app = "", ""
	}
	list, code := s.cfg.Updates.ContainerList(ctx, appEngine, s.cfg.NewID())
	switch code {
	case brokerclient.CodeSuccess:
	case brokerclient.CodeBusy, brokerclient.CodeRateLimited, brokerclient.CodeOSBusy:
		out.postpone = true
		return out
	case brokerclient.CodeHostNotManaged, brokerclient.CodeEngineMissing:
		set(StateAbsent, nil)
		return out
	default:
		out.failed = true
		set(StateFailed, nil)
		return out
	}
	rows := list.Rows
	sort.Slice(rows, func(i, j int) bool { return strings.Compare(rowApp(rows[i]), rowApp(rows[j])) < 0 })
	allowed := 0
	var next *brokerclient.Container
	var findings []metrics.Alert
	window := local.Hour() >= autoFrom && local.Hour() < autoUntil && s.cfg.ClockSet(now)
	for i, r := range rows {
		app := rowApp(r)
		if app == "" || !r.Auto {
			continue
		}
		allowed++
		params := map[string]any{"app": app}
		switch {
		case r.Held:
			findings = append(findings, finding("app_auto_held:"+app, "app_auto_held", metrics.LevelRelevant, at, params))
		case !r.Update:
		case a.skipped[app] != "":
			findings = append(findings, finding("app_auto_"+a.skipped[app]+":"+app, "app_auto_"+a.skipped[app], metrics.LevelInformational, at, params))
		case a.tried[app] || !window || next != nil:
		case r.State != "running":
			a.tried[app], a.skipped[app] = true, "stopped"
			findings = append(findings, finding("app_auto_stopped:"+app, "app_auto_stopped", metrics.LevelInformational, at, params))
		default:
			next = &rows[i]
		}
	}
	out.findings = findings[:min(len(findings), maxFindingsPerJob)]
	switch {
	case allowed == 0:
		set(StateAbsent, nil)
	case len(findings) > 0:
		set(StateFinding, map[string]any{"apps": allowed})
	default:
		set(StateOK, map[string]any{"apps": allowed})
	}
	if next == nil {
		return out
	}
	app, cid := rowApp(*next), s.cfg.NewID()
	switch code := s.cfg.Updates.ContainerAutoUpdate(ctx, next.ID, cid); code {
	case brokerclient.CodeAccepted:
		a.tried[app] = true
		a.cid, a.app, a.since = cid, app, now
		return wait()
	case brokerclient.CodeBusy, brokerclient.CodeRateLimited, brokerclient.CodeOSBusy:
		out.postpone = true
		return out
	default:
		// Every refusal is recorded and leaves the app for tonight; the next
		// one follows soon.
		a.tried[app], a.skipped[app] = true, skipKind(code)
		if s.cfg.Audit != nil {
			s.cfg.Audit(cid, code)
		}
		out.postpone, out.keep, out.retry = true, true, autoPoll
		return out
	}
}
