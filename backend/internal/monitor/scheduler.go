package monitor

import (
	"context"
	"sort"
	"time"
)

// The timing rules of the scheduler (ADR 0031 M1, ORB-MON-004):
//   - no job runs in the first 10 minutes after the start;
//   - after that an overdue job runs once, overdue jobs one after the other
//     with jitter, never more than one run per job (no catch-up burst);
//   - nothing is timed by wall clock before the clock is set;
//   - a busy system postpones a job to its next slot, which is not an error.
const (
	startDelay = 10 * time.Minute
	// clockPoll is how often the scheduler looks whether the clock is set
	// while it is not; nothing else is timed then.
	clockPoll = time.Minute
	// minWake is the smallest delay a wake is armed with; a wake never runs
	// immediately, so that overdue jobs keep their jitter gap.
	minWake = time.Second
	// jitterCap bounds the jitter of long intervals.
	jitterCap = 10 * time.Minute
	// runTimeout bounds one run of a job.
	runTimeout = 2 * time.Minute
)

// jitter answers a random spread in [0, bound), so that runs do not line up on
// the same minute. The bound is a tenth of the interval, at most jitterCap.
func (s *Service) jitter(every time.Duration) time.Duration {
	bound := every / 10
	if bound > jitterCap {
		bound = jitterCap
	}
	if bound < minWake {
		bound = minWake
	}
	return time.Duration(s.cfg.Rand() * float64(bound))
}

// overdueGap answers the small jittered pause between two overdue jobs: they
// run one after the other, not minutes apart (ADR 0031 M1).
func (s *Service) overdueGap(every time.Duration) time.Duration {
	bound := every / 10
	if bound > 30*time.Second {
		bound = 30 * time.Second
	}
	if bound < minWake {
		bound = minWake
	}
	return time.Duration(s.cfg.Rand() * float64(bound))
}

// armLocked arms the next wake of the chain (s.mu held). A delay below minWake
// is raised to it; a stale generation drops out in wake.
func (s *Service) armLocked(gen int64, d time.Duration) {
	if d < minWake {
		d = minWake
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = s.cfg.Clock.AfterFunc(d, func() { s.wake(gen) })
}

// rearmLocked ends the current chain and arms the next wake from the state
// (s.mu held). It is called when the settings change.
func (s *Service) rearmLocked() {
	if !s.running {
		return
	}
	now := s.cfg.Clock.Now()
	if d, ok := s.nextWakeLocked(now); ok {
		s.armLocked(s.gen, d)
	} else if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

// dueLocked answers the jobs that are due at now: switched on and never run,
// or with a next run in the past. Never-run jobs come first, then the earliest
// next run (s.mu held).
func (s *Service) dueLocked(now time.Time) []jobDef {
	var due []jobDef
	for _, d := range jobTable {
		js := s.st.Jobs[d.id]
		if !js.On {
			continue
		}
		if js.NextRun == nil || !js.NextRun.After(now) {
			due = append(due, d)
		}
	}
	sort.SliceStable(due, func(i, j int) bool {
		a, b := s.st.Jobs[due[i].id].NextRun, s.st.Jobs[due[j].id].NextRun
		if a == nil || b == nil {
			return a == nil && b != nil
		}
		return a.Before(*b)
	})
	return due
}

// untilNextLocked answers the delay until the earliest next run of a switched
// on job; ok is false when no job is switched on (s.mu held).
func (s *Service) untilNextLocked(now time.Time) (time.Duration, bool) {
	var earliest *time.Time
	for _, d := range jobTable {
		js := s.st.Jobs[d.id]
		if !js.On || js.NextRun == nil {
			continue
		}
		if earliest == nil || js.NextRun.Before(*earliest) {
			earliest = js.NextRun
		}
	}
	if earliest == nil {
		return 0, false
	}
	return earliest.Sub(now), true
}

// nextWakeLocked answers the delay of the next wake after a run: another due
// job after its small jitter gap, or the earliest next run (s.mu held).
func (s *Service) nextWakeLocked(now time.Time) (time.Duration, bool) {
	if due := s.dueLocked(now); len(due) > 0 {
		// Overdue jobs run one after the other, with a small jitter gap.
		return s.overdueGap(due[0].defEveryOf(s.st.Jobs[due[0].id])), true
	}
	return s.untilNextLocked(now)
}

// wake is one step of the scheduler chain. It runs at most one job; the next
// wake is armed at its end.
func (s *Service) wake(gen int64) {
	s.mu.Lock()
	if gen != s.gen || !s.running {
		s.mu.Unlock()
		return
	}
	now := s.cfg.Clock.Now()
	if !s.cfg.ClockSet(now) {
		// Nothing is timed by wall clock before the clock is set; the delay
		// starts when the clock can be trusted.
		s.armLocked(gen, clockPoll)
		s.mu.Unlock()
		return
	}
	if s.delayStart.IsZero() {
		s.delayStart = now
	}
	if now.Before(s.delayStart.Add(startDelay)) {
		s.armLocked(gen, s.delayStart.Add(startDelay).Sub(now))
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	// One job at a time, also against a manual "Jetzt prüfen".
	s.execMu.Lock()
	defer s.execMu.Unlock()

	s.mu.Lock()
	if gen != s.gen || !s.running {
		s.mu.Unlock()
		return
	}
	now = s.cfg.Clock.Now()
	due := s.dueLocked(now)
	if len(due) == 0 {
		if d, ok := s.untilNextLocked(now); ok {
			s.armLocked(gen, d)
		}
		s.mu.Unlock()
		return
	}
	if s.cfg.Busy != nil && s.cfg.Busy() {
		// A busy system postpones the due jobs to their next slot; that is
		// not an error and counts no failure. Only the next-run times change:
		// written at once for a job whose interval is an hour or more,
		// throttled otherwise (ORB-MON-003).
		atOnce := false
		for _, d := range due {
			js := s.st.Jobs[d.id]
			every := d.defEveryOf(js)
			next := now.Add(every + s.jitter(every))
			js.NextRun = &next
			if every >= time.Hour {
				atOnce = true
			}
		}
		s.saveLocked(atOnce)
		if d, ok := s.nextWakeLocked(now); ok {
			s.armLocked(gen, d)
		}
		s.mu.Unlock()
		return
	}
	d := due[0]
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(s.ctx, runTimeout)
	s.runJob(ctx, d, now)
	cancel()

	s.mu.Lock()
	if gen == s.gen && s.running {
		if d, ok := s.nextWakeLocked(s.cfg.Clock.Now()); ok {
			s.armLocked(gen, d)
		}
	}
	s.mu.Unlock()
}
