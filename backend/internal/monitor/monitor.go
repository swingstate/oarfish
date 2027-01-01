// Package monitor implements the first-party plugin "Überwachung" (id
// "monitor", ADR 0031, stage M1, ORB-MON-001 to ORB-MON-008): one scheduler of
// the core with a closed, compiled-in job table that runs only while the
// plugin is active, its state file, and the page under Erweiterungen. No new
// root operation is part of this stage; the jobs reuse the existing sources.
package monitor

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/metrics"
	"github.com/swingstate/oarfish/backend/internal/securefile"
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
	// System and Apps are the sources of the jobs of stage M2, both the root
	// service.
	System SystemBroker
	Apps   AppsBroker
	// Updates is the source of the automatic updates; Audit records the end
	// of each of them, with the actor "scheduler".
	Updates UpdateBroker
	Audit   func(cid string, result brokerclient.Code)
	// Places copies the history to a drive; DriveRoot is where drives are
	// mounted (default /mnt).
	Places    PlaceBroker
	DriveRoot string
	// DriveWarnings is the last reading of the drives that anybody made (the
	// page Speicher too): the drives that warn, and when it was read.
	DriveWarnings func() ([]string, time.Time)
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
	// RegistryKnown says whether the plugin registry was read once (the plugin
	// host read the broker successfully). While it is false, Sync retries: at
	// the start of the core the root service may not be reachable yet, and the
	// plugin must not count as off forever (start after boot). Nil means
	// known, so nothing retries.
	RegistryKnown func() bool
	// RunningVersion is the version of the running service. A stored release
	// finding whose version is not newer than it is dropped: the version was
	// installed meanwhile. Nil means version.Version.
	RunningVersion func() string
	// WriteFile writes the state file atomically. The default is
	// securefile.WriteAtomic; tests replace it to count writes.
	WriteFile func(path string, data []byte) error
}

// Service is the plugin: the scheduler, the state and the answers of the page.
type Service struct {
	cfg Config

	// auto is the memory of the automatic updates (autoMu).
	autoMu sync.Mutex
	auto   autoRun
	// hist is the bounded history (mu).
	hist history
	// stores are the copies to a drive in progress.
	stores sync.WaitGroup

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
	// lastWriteAt is the time of the last write; a run of a short-interval job
	// that changed only times or good values is written at most once an hour
	// (ORB-MON-003, SD card).
	lastWriteAt time.Time
	// osStarted is when the job of the system started a look that is not read
	// yet; restarts is the restart count of each app at its last reading. Both
	// are kept in memory only.
	osStarted time.Time
	restarts  map[string]int
	// retryTimer is the retry of Sync while the registry was never read.
	retryTimer clock.Timer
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
	if cfg.RunningVersion == nil {
		cfg.RunningVersion = func() string { return version.Version }
	}
	if cfg.WriteFile == nil {
		cfg.WriteFile = securefile.WriteAtomic
	}
	if cfg.DriveRoot == "" {
		cfg.DriveRoot = "/mnt"
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{cfg: cfg, ctx: ctx, cancel: cancel, manualAt: map[JobID]time.Time{}}
}

// Sync brings the scheduler to the state of the plugin: it starts when the
// plugin is on and stops when it is off. It is called at the start of the
// service and after every change of the plugin (activation, deactivation,
// removal). Switching off stops the scheduler and removes its alerts; the
// settings and the last results stay in the file. While the plugin counts as
// off only because the registry was never read (the root service may not be
// reachable yet at the start of the core), Sync retries until the registry
// was read once, so that the scheduler starts after boot.
func (s *Service) Sync(ctx context.Context) {
	on := s.cfg.Active != nil && s.cfg.Active(ctx)
	s.mu.Lock()
	if on == s.running {
		if !on && !s.registryReadLocked() {
			s.armRetryLocked()
		} else {
			s.stopRetryLocked()
		}
		s.mu.Unlock()
		return
	}
	s.stopRetryLocked()
	if !on {
		s.stopLocked()
		s.mu.Unlock()
		return
	}
	s.startLocked()
	s.mu.Unlock()
}

// syncRetry is how often Sync asks again while the registry of the plugins
// was never read (start after boot).
const syncRetry = time.Minute

// registryReadLocked says whether the registry was read once; nil Config means
// known, so that nothing retries (s.mu held).
func (s *Service) registryReadLocked() bool {
	return s.cfg.RegistryKnown == nil || s.cfg.RegistryKnown()
}

// armRetryLocked arms the retry of Sync (s.mu held). One timer at a time.
func (s *Service) armRetryLocked() {
	if s.retryTimer != nil {
		return
	}
	s.retryTimer = s.cfg.Clock.AfterFunc(syncRetry, func() {
		s.mu.Lock()
		s.retryTimer = nil
		s.mu.Unlock()
		if s.ctx.Err() != nil {
			return // the service is closed
		}
		s.Sync(s.ctx)
	})
}

// stopRetryLocked stops the retry of Sync (s.mu held).
func (s *Service) stopRetryLocked() {
	if s.retryTimer != nil {
		s.retryTimer.Stop()
		s.retryTimer = nil
	}
}

// Close stops the scheduler for the end of the service. The findings stay in
// the state file: a restart must not delete them — only switching the plugin
// off or removing it clears them (stopLocked).
func (s *Service) Close() {
	s.cancel()
	defer s.stores.Wait() // after the lock is given back
	s.mu.Lock()
	defer s.mu.Unlock()
	// An orderly stop writes the running day of the history.
	if s.running && s.st != nil && s.st.History {
		s.stopHistoryLocked()
	}
	s.running = false
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.stopRetryLocked()
}

// startLocked starts the scheduler (s.mu held).
func (s *Service) startLocked() {
	s.loadLocked()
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

// stopLocked stops the scheduler and clears the findings (s.mu held). It is
// called when the plugin is switched off or removed: the one write of the
// transition clears the findings, so that a later activation does not show
// readings from before the switch-off; while the plugin is off, nothing is
// written (ORB-MON-001). A restart of the core does not come here (Close) and
// keeps the findings.
func (s *Service) stopLocked() {
	s.running = false
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.stopRetryLocked()
	if s.loaded {
		for _, js := range s.st.Jobs {
			js.Findings = nil
		}
		s.saveLocked(true)
	}
}

// Findings answers the current findings of the checks for the dashboard
// alerts (ORB-MON-007): while the plugin is on, also when no page was open
// before, each with the time of its reading. While the plugin is off there are
// none. A stored release finding whose version is not newer than the running
// one is dropped: the version was installed meanwhile (corrected 2027-01-01).
func (s *Service) Findings() []metrics.Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || !s.loaded {
		return nil
	}
	running := s.cfg.RunningVersion()
	var out []metrics.Alert
	for _, d := range jobTable {
		for _, f := range s.st.Jobs[d.id].Findings {
			if f.ID == "update_available" && !newerVersion(findingVersion(f), running) {
				continue
			}
			if s.supersededDrive(f) {
				continue
			}
			out = append(out, f)
		}
	}
	return out
}

// ---- the warning limits -------------------------------------------------------

func (s *Service) thresholdsLocked() metrics.Thresholds {
	if s.st.Thresholds == nil || !s.st.Thresholds.Valid() {
		return metrics.DefaultThresholds()
	}
	return *s.st.Thresholds
}

// Limits are the limits of the dashboard alerts: the set ones while the plugin
// runs, else the defaults (ORB-MON-021).
func (s *Service) Limits() metrics.Thresholds {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || !s.loaded {
		return metrics.DefaultThresholds()
	}
	return s.thresholdsLocked()
}

// SetLimits stores the limits of the settings dialog.
func (s *Service) SetLimits(ctx context.Context, t metrics.Thresholds) error {
	if s.cfg.Active == nil || !s.cfg.Active(ctx) {
		return ErrPluginOff
	}
	if !t.Valid() {
		return ErrLimits
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if t != s.thresholdsLocked() {
		s.st.Thresholds = &t
		s.saveLocked(true)
	}
	return nil
}

// ---- the page -----------------------------------------------------------------

// PageSchemaVersion is the version of the JSON layout of the page answers.
const PageSchemaVersion = 1

// PageData is the answer of GET /api/v1/monitor.
type PageData struct {
	SchemaVersion int       `json:"schema_version"`
	On            bool      `json:"on"`
	Jobs          []JobView `json:"jobs"`
	History       bool      `json:"history"`
	// Limits are the warning limits in force.
	Limits metrics.Thresholds `json:"limits"`
	// Place: where the history is kept.
	Place Place `json:"place"`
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
	s.loadLocked()
	out := PageData{SchemaVersion: PageSchemaVersion, On: s.running, Jobs: []JobView{}, History: s.st.History, Limits: s.thresholdsLocked(), Place: s.placeLocked()}
	running := s.cfg.RunningVersion()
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
			} else if c == CheckRelease && state == StateFinding && !newerVersion(paramVersion(cs.Params), running) {
				// The stored version was installed meanwhile: the row is not a
				// finding any more (corrected 2027-01-01).
				state = StateOK
			} else if c == CheckDriveHealth && state == StateFinding && s.drivesFineSince(js.Findings) {
				state = StateOK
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
	ErrLimits             = errors.New("the warning limits are out of bounds")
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
	s.loadLocked()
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
	s.saveLocked(true) // a setting is significant: written at once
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
	s.loadLocked()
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
	s.loadLocked()
	js := s.st.Jobs[d.id]
	if !out.postpone {
		s.recordLocked(now, out.checks)
	}
	before := significantState(js)
	every := d.defEveryOf(js)
	if out.postpone {
		// A busy system or a rate-limit wait: not an error, the next slot.
		// A real result (the source is not there) is still recorded.
		if out.keep {
			for c, cs := range out.checks {
				js.Checks[c] = cs
			}
		}
		next := now.Add(every + s.jitter(every))
		if out.retry > 0 && out.retry < every {
			next = now.Add(out.retry)
		}
		js.NextRun = &next
		s.saveLocked(!bytes.Equal(before, significantState(js)) || every >= time.Hour)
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
	next := now.Add(every + s.jitter(every))
	js.NextRun = &next
	// Written at once when a state, a value that is a finding or a finding
	// changed, and always for a job whose interval is an hour or more; a run
	// of a shorter-interval job that changed only times or good values is
	// written at most once an hour (ORB-MON-003, SD card).
	s.saveLocked(!bytes.Equal(before, significantState(js)) || every >= time.Hour)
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

// loadLocked reads the state file once (s.mu held).
func (s *Service) loadLocked() {
	if !s.loaded {
		s.st, s.lastWritten = loadState(s.cfg.Dir)
		s.loaded = true
	}
}
