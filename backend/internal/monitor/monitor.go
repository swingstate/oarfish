// Package monitor implements the first-party plugin "Überwachung" (id
// "monitor", ADR 0031, stage M1, ORB-MON-001 to ORB-MON-008): one scheduler of
// the core with a closed, compiled-in job table that runs only while the
// plugin is active, its state file, and the page under Erweiterungen. No new
// root operation is part of this stage; the jobs reuse the existing sources.
package monitor

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/metrics"
	"github.com/swingstate/oarfish/backend/internal/version"
)

// Config is what the service needs. The sources are interfaces so that tests
// can replace them; main.go wires the real ones.
type Config struct {
	// Dir is the state directory of the service; monitor.json lives in it.
	Dir string
	// Clock is the injected clock of the scheduler.
	Clock clock.Clock
	// Active says whether the plugin is switched on (plugins.SwitchedOn).
	Active func(ctx context.Context) bool
	// Sensors, Health, Release and AppList are the sources of the four jobs.
	Sensors SensorReader
	Health  HealthReader
	Release ReleaseChecker
	AppList AppListChecker
	// ContainersOn says whether the containers plugin is active; the app list
	// job has no source without it.
	ContainersOn func(ctx context.Context) bool
	// Busy says whether the system is busy (an update of Oarfish or a running
	// operation); a busy system postpones a job, it is not an error.
	Busy func() bool
	// ClockSet says whether the wall clock can be trusted. The default is the
	// clock rule of the build date (version.BuildDate): a device clock before
	// it is wrong, and nothing is timed by wall clock until it is set.
	ClockSet func(now time.Time) bool
	// Rand is the source of the jitter, in [0, 1). The default is rand.Float64.
	Rand func() float64
	// NewID makes a correlation id for the broker requests of the jobs.
	NewID func() string
}

// Service is the plugin: the scheduler, the state and the answers of the page.
type Service struct {
	cfg Config

	// ctx is canceled at the end of the service; the runs of the jobs derive
	// from it.
	ctx    context.Context
	cancel context.CancelFunc

	mu         sync.Mutex
	st         *fileState
	loaded     bool
	running    bool
	gen        int64 // the generation of the timer chain; stale callbacks drop out
	timer      clock.Timer
	delayStart time.Time // when the start delay began: the activation, or when the clock was first set
	// lastWritten is the canonical form of the last written state; a state
	// equal to it is not written again.
	lastWritten []byte
	// manualAt is the last manual run per job, for the rate limit.
	manualAt map[JobID]time.Time
	// execMu serializes the runs: one job at a time (ORB-MON-002), also
	// against a manual "Jetzt prüfen".
	execMu sync.Mutex
}

// New returns the service. It starts nothing; Sync starts the scheduler when
// the plugin is on.
func New(cfg Config) *Service {
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	if cfg.Rand == nil {
		cfg.Rand = rand.Float64
	}
	if cfg.ClockSet == nil {
		// The clock rule of the build date (ADR 0012 N3): a device clock
		// before it is wrong.
		cfg.ClockSet = func(now time.Time) bool { return !now.Before(version.BuildDate()) }
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{cfg: cfg, ctx: ctx, cancel: cancel, manualAt: map[JobID]time.Time{}}
}

// Sync brings the scheduler to the state of the plugin: it starts when the
// plugin is on and stops when it is off. It is called at the start of the
// service and after every change of the plugin (activation, deactivation,
// removal). Switching off stops the scheduler and removes its alerts; the
// settings and the last results stay in the file.
func (s *Service) Sync(ctx context.Context) {
	on := s.cfg.Active != nil && s.cfg.Active(ctx)
	s.mu.Lock()
	if on == s.running {
		s.mu.Unlock()
		return
	}
	if !on {
		s.stopLocked()
		s.mu.Unlock()
		return
	}
	s.startLocked()
	s.mu.Unlock()
}

// Close stops the scheduler for the end of the service.
func (s *Service) Close() {
	s.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

// startLocked starts the scheduler (s.mu held).
func (s *Service) startLocked() {
	if !s.loaded {
		s.st, s.lastWritten = loadState(s.cfg.Dir)
		s.loaded = true
	}
	s.running = true
	s.gen++
	// The start delay begins at the activation when the clock can already be
	// trusted, otherwise when it is first set (wake).
	s.delayStart = time.Time{}
	if s.cfg.ClockSet(s.cfg.Clock.Now()) {
		s.delayStart = s.cfg.Clock.Now()
	}
	s.armLocked(s.gen, startDelay)
}

// stopLocked stops the scheduler and removes its alerts (s.mu held). The one
// write of the transition clears the findings, so that a later activation does
// not show readings from before the switch-off; while the plugin is off,
// nothing is written (ORB-MON-001).
func (s *Service) stopLocked() {
	if !s.running {
		return
	}
	s.running = false
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.loaded {
		for _, js := range s.st.Jobs {
			js.Findings = nil
		}
		s.saveLocked()
	}
}

// Findings answers the current findings of the checks for the dashboard
// alerts (ORB-MON-007): while the plugin is on, also when no page was open
// before, each with the time of its reading. While the plugin is off there are
// none.
func (s *Service) Findings() []metrics.Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || !s.loaded {
		return nil
	}
	var out []metrics.Alert
	for _, d := range jobTable {
		out = append(out, s.st.Jobs[d.id].Findings...)
	}
	return out
}

// ---- the page -----------------------------------------------------------------

// PageSchemaVersion is the version of the JSON layout of the page answers.
const PageSchemaVersion = 1

// PageData is the answer of GET /api/v1/monitor.
type PageData struct {
	SchemaVersion int       `json:"schema_version"`
	On            bool      `json:"on"`
	Jobs          []JobView `json:"jobs"`
}

// JobView is one job of the page with its checks.
type JobView struct {
	ID       JobID       `json:"id"`
	On       bool        `json:"on"`
	EveryMin int         `json:"every_min"`
	Choices  []int       `json:"choices_min"`
	LastRun  *time.Time  `json:"last_run,omitempty"`
	NextRun  *time.Time  `json:"next_run,omitempty"`
	Checks   []CheckView `json:"checks"`
}

// CheckView is one row of the page: the state of the check, the time of its
// last reading and the data of the reading.
type CheckView struct {
	ID     CheckID        `json:"id"`
	State  string         `json:"state"`
	At     *time.Time     `json:"at,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

// Page answers the data of the page. While the plugin is off it answers the
// settings and the last results as they are, with On false; the routes of the
// page are refused then (whileMonitorOn), so this answer is for the case that
// the plugin was switched off while the page was open.
func (s *Service) Page() PageData {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		s.st, s.lastWritten = loadState(s.cfg.Dir)
		s.loaded = true
	}
	out := PageData{SchemaVersion: PageSchemaVersion, On: s.running, Jobs: []JobView{}}
	for _, d := range jobTable {
		js := s.st.Jobs[d.id]
		jv := JobView{ID: d.id, On: js.On, EveryMin: js.EveryMin, LastRun: js.LastRun, NextRun: js.NextRun, Checks: []CheckView{}}
		for _, c := range d.choices {
			jv.Choices = append(jv.Choices, int(c/time.Minute))
		}
		for _, c := range d.checks {
			cs := js.Checks[c]
			state := cs.State
			if !js.On {
				state = StateOff
			}
			jv.Checks = append(jv.Checks, CheckView{ID: c, State: state, At: cs.At, Params: cs.Params})
		}
		out.Jobs = append(out.Jobs, jv)
	}
	return out
}

// JobSetting is one row of the settings dialog.
type JobSetting struct {
	ID       JobID `json:"id"`
	On       bool  `json:"on"`
	EveryMin int   `json:"every_min"`
}

// The errors of the settings and of a manual run.
var (
	ErrUnknownJob         = errors.New("unknown job")
	ErrIntervalNotOffered = errors.New("interval not offered")
	ErrPluginOff          = errors.New("plugin is off")
	ErrJobOff             = errors.New("job is off")
	ErrBusy               = errors.New("a job is running")
)

// RateLimited is the error of a manual run that comes too soon; Wait is the
// seconds until the next try.
type RateLimited struct{ Wait int }

func (e *RateLimited) Error() string { return "rate limited" }

// SetSettings applies the settings of the dialog: on/off per job and an
// interval from the closed list. A job that is switched on and has never run
// is due at the next wake; a changed interval moves the next run to the last
// run plus the new interval.
func (s *Service) SetSettings(ctx context.Context, settings []JobSetting) error {
	if s.cfg.Active == nil || !s.cfg.Active(ctx) {
		return ErrPluginOff
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		s.st, s.lastWritten = loadState(s.cfg.Dir)
		s.loaded = true
	}
	for _, setting := range settings {
		d, ok := jobByID(setting.ID)
		if !ok {
			return ErrUnknownJob
		}
		every := time.Duration(setting.EveryMin) * time.Minute
		if !d.hasInterval(every) {
			return ErrIntervalNotOffered
		}
		js := s.st.Jobs[d.id]
		if js.On == setting.On && js.EveryMin == setting.EveryMin {
			continue
		}
		wasOn := js.On
		js.On, js.EveryMin = setting.On, setting.EveryMin
		switch {
		case !js.On:
			// Switched off: no next run; the findings of the job go.
			js.NextRun = nil
			js.Findings = nil
		case !wasOn && js.LastRun == nil:
			// Switched on and never run: due at the next wake.
			js.NextRun = nil
		case js.LastRun != nil:
			next := js.LastRun.Add(every)
			js.NextRun = &next
		}
	}
	s.saveLocked()
	if s.running {
		s.rearmLocked()
	}
	return nil
}

// minManualGap is the rate limit of "Jetzt prüfen" per job.
const minManualGap = time.Minute

// RunNow runs one job now, on the click of "Jetzt prüfen". It answers a
// *RateLimited when the job ran manually less than minManualGap ago, ErrBusy
// when a run is in progress, ErrJobOff when the job is switched off and
// ErrPluginOff when the plugin is off.
func (s *Service) RunNow(ctx context.Context, id JobID) error {
	if s.cfg.Active == nil || !s.cfg.Active(ctx) {
		return ErrPluginOff
	}
	d, ok := jobByID(id)
	if !ok {
		return ErrUnknownJob
	}
	s.mu.Lock()
	if !s.loaded {
		s.st, s.lastWritten = loadState(s.cfg.Dir)
		s.loaded = true
	}
	js := s.st.Jobs[d.id]
	if !js.On {
		s.mu.Unlock()
		return ErrJobOff
	}
	now := s.cfg.Clock.Now()
	if at, ok := s.manualAt[d.id]; ok && now.Sub(at) < minManualGap {
		wait := int((minManualGap - now.Sub(at) + time.Second - 1) / time.Second)
		s.mu.Unlock()
		return &RateLimited{Wait: wait}
	}
	s.manualAt[d.id] = now
	s.mu.Unlock()

	if !s.execMu.TryLock() {
		return ErrBusy
	}
	defer s.execMu.Unlock()
	s.runJob(ctx, d, s.cfg.Clock.Now())
	return nil
}

// runJob executes one job and records its outcome in the state (the caller
// holds execMu; s.mu is taken inside). An outcome that arrives after the
// plugin was switched off is discarded: while the plugin is off, nothing is
// written (ORB-MON-001).
func (s *Service) runJob(ctx context.Context, d jobDef, now time.Time) {
	out := d.run(s, ctx, now)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return
	}
	if !s.loaded {
		s.st, s.lastWritten = loadState(s.cfg.Dir)
		s.loaded = true
	}
	js := s.st.Jobs[d.id]
	if out.postpone {
		// A busy system or a rate-limit wait: not an error, the next slot.
		// A real result (the source is not there) is still recorded.
		if out.keep {
			for c, cs := range out.checks {
				js.Checks[c] = cs
			}
		}
		next := now.Add(d.defEveryOf(js) + s.jitter(d.defEveryOf(js)))
		js.NextRun = &next
		s.saveLocked()
		return
	}
	js.LastRun = &now
	for c, cs := range out.checks {
		js.Checks[c] = cs
	}
	js.Findings = out.findings
	if out.failed {
		js.Failures++
		if js.Failures >= 3 {
			// The quiet hint after three failed runs, never "all fine"
			// (ORB-MON-007).
			js.Findings = append(js.Findings, quietHint(d.id, now))
		}
	} else {
		js.Failures = 0
	}
	next := now.Add(d.defEveryOf(js) + s.jitter(d.defEveryOf(js)))
	js.NextRun = &next
	s.saveLocked()
}

// defEveryOf answers the interval of the job as it is set.
func (d jobDef) defEveryOf(js *jobState) time.Duration {
	return time.Duration(js.EveryMin) * time.Minute
}

// quietHint is the still hint of a job that failed three times in a row.
func quietHint(id JobID, at time.Time) metrics.Alert {
	params := map[string]any{"read_at": at.UTC().Format(time.RFC3339)}
	key := "alert.monitor_check_failed." + string(id)
	return metrics.Alert{
		ID:       "monitor_check_failed:" + string(id),
		Level:    metrics.LevelInformational,
		Cause:    metrics.Message{Key: key + ".cause", Params: params},
		Impact:   metrics.Message{Key: key + ".impact", Params: params},
		NextStep: metrics.Message{Key: key + ".next", Params: params},
	}
}
