package monitor

import (
	"context"
	"math"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/metrics"
	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/updater"
)

// The closed job table (ADR 0031 M1, M2, ORB-MON-002, ORB-MON-005): four jobs
// of stage M1, each with the checks of the page, a default interval and the
// closed list of intervals a person may choose. No request and no plugin can
// add a job; a test proves the table is closed.
type JobID string

const (
	JobSensors JobID = "sensors"
	JobHealth  JobID = "health"
	JobRelease JobID = "release"
	JobAppList JobID = "applist"
	JobOS      JobID = "os"
	JobApps    JobID = "apps"
	JobAuto    JobID = "auto"
)

// CheckID is one row of the page (ORB-MON-008).
type CheckID string

const (
	CheckTemperature CheckID = "temperature"
	CheckFan         CheckID = "fan"
	CheckPower       CheckID = "power"
	CheckDisk        CheckID = "disk"
	CheckRAID        CheckID = "raid"
	CheckDriveHealth CheckID = "drive_health"
	CheckRelease     CheckID = "release"
	CheckAppList     CheckID = "applist"
	CheckOwnImages   CheckID = "own_images"
	CheckSystem      CheckID = "system"
	CheckApps        CheckID = "apps"
	CheckAppUpdates  CheckID = "app_updates"
	CheckAutoUpdate  CheckID = "auto_update"
)

// jobDef is one job of the closed table.
type jobDef struct {
	id       JobID
	checks   []CheckID
	defEvery time.Duration
	choices  []time.Duration
	run      func(s *Service, ctx context.Context, now time.Time) jobOutcome
}

// jobTable is the closed table, in the order of the page.
var jobTable = []jobDef{
	{
		id:       JobSensors,
		checks:   []CheckID{CheckTemperature, CheckFan, CheckPower, CheckDisk, CheckRAID},
		defEvery: 5 * time.Minute,
		choices:  []time.Duration{5 * time.Minute, 15 * time.Minute, 60 * time.Minute},
		run:      (*Service).runSensors,
	},
	{
		id:       JobHealth,
		checks:   []CheckID{CheckDriveHealth},
		defEvery: 6 * time.Hour,
		choices:  []time.Duration{6 * time.Hour, 24 * time.Hour},
		run:      (*Service).runHealth,
	},
	{
		id:       JobRelease,
		checks:   []CheckID{CheckRelease},
		defEvery: 24 * time.Hour,
		choices:  []time.Duration{24 * time.Hour, 7 * 24 * time.Hour},
		run:      (*Service).runRelease,
	},
	{
		id:       JobAppList,
		checks:   []CheckID{CheckAppList, CheckOwnImages},
		defEvery: 7 * 24 * time.Hour,
		choices:  []time.Duration{24 * time.Hour, 3 * 24 * time.Hour, 7 * 24 * time.Hour, 14 * 24 * time.Hour, 30 * 24 * time.Hour},
		run:      (*Service).runAppList,
	},
	{
		id:       JobOS,
		checks:   []CheckID{CheckSystem},
		defEvery: 24 * time.Hour,
		choices:  []time.Duration{24 * time.Hour, 7 * 24 * time.Hour},
		run:      (*Service).runOS,
	},
	{
		id:       JobApps,
		checks:   []CheckID{CheckApps, CheckAppUpdates},
		defEvery: 5 * time.Minute,
		choices:  []time.Duration{5 * time.Minute, 15 * time.Minute, 60 * time.Minute},
		run:      (*Service).runApps,
	},
	{
		// Every quarter of an hour: the window is from 03:00 to 05:00.
		id:       JobAuto,
		checks:   []CheckID{CheckAutoUpdate},
		defEvery: 15 * time.Minute,
		choices:  []time.Duration{15 * time.Minute},
		run:      (*Service).runAutoUpdate,
	},
}

// jobByID finds a job of the table.
func jobByID(id JobID) (jobDef, bool) {
	for _, d := range jobTable {
		if d.id == id {
			return d, true
		}
	}
	return jobDef{}, false
}

// JobIDs lists the closed job table, in the order of the page. No request and
// no plugin can add a job (ORB-MON-002).
func JobIDs() []JobID {
	out := make([]JobID, 0, len(jobTable))
	for _, d := range jobTable {
		out = append(out, d.id)
	}
	return out
}

// hasInterval says whether the interval is one of the closed choices.
func (d jobDef) hasInterval(every time.Duration) bool {
	for _, c := range d.choices {
		if c == every {
			return true
		}
	}
	return false
}

// hasCheck says whether the check belongs to the job.
func (d jobDef) hasCheck(c CheckID) bool {
	for _, x := range d.checks {
		if x == c {
			return true
		}
	}
	return false
}

// jobOutcome is what one run of a job found.
type jobOutcome struct {
	checks   map[CheckID]checkState
	findings []metrics.Alert
	// failed counts towards the quiet hint after three failures; postpone
	// (a busy system or a rate-limit wait) is not a failure and tries again
	// at the next slot. keep says that the checks are a real result (the
	// source is not there) and are recorded even while the job waits.
	failed   bool
	postpone bool
	keep     bool
	// retry is when a postponed job looks again, if sooner than its interval.
	retry time.Duration
}

// ---- the sources of the jobs -------------------------------------------------

// SensorReader reads the sensors of the device: temperature, fan, power, disk
// space and RAID state, and nothing else (ADR 0031 M2). *metrics.Collector
// implements it.
type SensorReader interface {
	CollectSensors(now time.Time) metrics.Snapshot
}

// HealthReader is the drive health reading of the page Speicher, so that a
// sleeping disk is never woken (ADR 0018 ST-6a). *server.StorageManager
// implements it.
type HealthReader interface {
	ReadHealthNow(ctx context.Context, cid string) ([]brokerclient.StorageHealth, time.Time, brokerclient.Code)
}

// ReleaseChecker is the release check of the updater on the chosen channel,
// run to its end (ADR 0010 A11.1). *updater.Updater implements it.
type ReleaseChecker interface {
	RunCheck(ctx context.Context) (available *updater.Available, at time.Time, err *updater.Error)
}

// AppListChecker downloads the signed app list and lets the root side accept
// it (ADR 0023 A3). *server.AppList implements it; at is the time of the check.
type AppListChecker interface {
	Check(ctx context.Context) (code brokerclient.Code, wait int, at string)
}

// ---- the runners ---------------------------------------------------------------

// runSensors reads the sensors and evaluates the thresholds of
// backend/internal/metrics/alerts.go on them (ORB-MON-007). What the hardware
// does not have is "nicht vorhanden", never "in Ordnung" (ORB-MON-006).
func (s *Service) runSensors(ctx context.Context, now time.Time) jobOutcome {
	snap := s.cfg.Sensors.CollectSensors(now)
	s.mu.Lock()
	limits := s.thresholdsLocked()
	s.mu.Unlock()
	alerts := metrics.Evaluate(snap, metrics.AlertContext{Thresholds: &limits})
	// Every finding carries the time of its reading (ORB-MON-007).
	for i := range alerts {
		addReadAt(&alerts[i], now)
	}
	out := jobOutcome{checks: map[CheckID]checkState{}, findings: alerts}
	at := now.UTC()
	// A run at which not one reading could be obtained has failed; a device
	// without a sensor, a fan or an array is not a failure (ORB-MON-006).
	if len(snap.Temperatures) == 0 && len(snap.Storage) == 0 && len(snap.Fans) == 0 && len(snap.Arrays) == 0 &&
		snap.Power.Undervoltage == nil && snap.Power.SupplyMaxMilliamps == nil && snap.Power.ClockBatteryMillivolts == nil {
		out.failed = true
		for _, c := range []CheckID{CheckTemperature, CheckFan, CheckPower, CheckDisk, CheckRAID} {
			out.checks[c] = checkState{State: StateFailed, At: &at}
		}
		return out
	}
	has := func(id string) *metrics.Alert {
		for i := range alerts {
			if alerts[i].ID == id {
				return &alerts[i]
			}
		}
		return nil
	}
	// Temperature: the hottest sensor that stands for the processor.
	if t, ok := hottestCPU(snap.Temperatures); ok {
		cs := checkState{State: StateOK, At: &at, Params: map[string]any{"celsius": t}}
		if a := has("cpu_temperature"); a != nil {
			cs.State = StateFinding
		}
		out.checks[CheckTemperature] = cs
	} else {
		out.checks[CheckTemperature] = checkState{State: StateAbsent, At: &at}
	}
	// Fan: a board without a fan has no reading.
	if len(snap.Fans) == 0 {
		out.checks[CheckFan] = checkState{State: StateAbsent, At: &at}
	} else {
		params := map[string]any{}
		if snap.Fans[0].RPM != nil {
			params["rpm"] = *snap.Fans[0].RPM
		}
		out.checks[CheckFan] = checkState{State: StateOK, At: &at, Params: params}
	}
	// Power: claimed only where the kernel reports something (ORB-MON-006).
	if snap.Power.Undervoltage == nil && snap.Power.SupplyMaxMilliamps == nil && snap.Power.ClockBatteryMillivolts == nil {
		out.checks[CheckPower] = checkState{State: StateAbsent, At: &at}
	} else if snap.Power.Undervoltage != nil && *snap.Power.Undervoltage {
		out.checks[CheckPower] = checkState{State: StateFinding, At: &at}
	} else {
		out.checks[CheckPower] = checkState{State: StateOK, At: &at}
	}
	// Disk space: the fullest real file system.
	if len(snap.Storage) == 0 {
		out.checks[CheckDisk] = checkState{State: StateAbsent, At: &at}
	} else {
		max := 0.0
		volumes := map[string]any{}
		for _, st := range snap.Storage {
			if len(volumes) < 8 {
				volumes[st.MountPoint] = math.Round(st.UsedPercent*10) / 10
			}
			if st.UsedPercent > max {
				max = st.UsedPercent
			}
		}
		cs := checkState{State: StateOK, At: &at, Params: map[string]any{"percent": max, "volumes": volumes}}
		for i := range alerts {
			if len(alerts[i].ID) > len("storage_usage:") && alerts[i].ID[:len("storage_usage:")] == "storage_usage:" {
				cs.State = StateFinding
			}
		}
		out.checks[CheckDisk] = cs
	}
	// RAID state: no array is not a fault.
	if len(snap.Arrays) == 0 {
		out.checks[CheckRAID] = checkState{State: StateAbsent, At: &at}
	} else {
		cs := checkState{State: StateOK, At: &at, Params: map[string]any{"arrays": len(snap.Arrays)}}
		for i := range alerts {
			if len(alerts[i].ID) > len("raid_") && alerts[i].ID[:len("raid_")] == "raid_" {
				cs.State = StateFinding
			}
		}
		out.checks[CheckRAID] = cs
	}
	return out
}

// hottestCPU is the hottest sensor that stands for the processor.
func hottestCPU(ts []metrics.Temperature) (float64, bool) {
	best, ok := 0.0, false
	for _, t := range ts {
		if t.CPU && t.Celsius != nil && (!ok || *t.Celsius > best) {
			best, ok = *t.Celsius, true
		}
	}
	return best, ok
}

// addReadAt puts the time of the reading into the params of a finding, so
// that the dashboard shows when it was measured (ORB-MON-007).
func addReadAt(a *metrics.Alert, at time.Time) {
	stamp := at.UTC().Format(time.RFC3339)
	for _, m := range []*metrics.Message{&a.Cause, &a.Impact, &a.NextStep} {
		if m.Params == nil {
			m.Params = map[string]any{}
		}
		if _, ok := m.Params["read_at"]; !ok {
			m.Params["read_at"] = stamp
		}
	}
}

// runHealth reads the drive health through the same path as the page Speicher;
// the reading updates the cache the dashboard alert of ADR 0008 ST2 reuses.
// A warning is also stored as a finding of the job (below), so that it
// survives a restart of the core.
func (s *Service) runHealth(ctx context.Context, now time.Time) jobOutcome {
	readings, at, code := s.cfg.Health.ReadHealthNow(ctx, s.cfg.NewID())
	out := jobOutcome{checks: map[CheckID]checkState{}}
	at = at.UTC()
	switch code {
	case brokerclient.CodeSuccess:
		if len(readings) == 0 {
			// No drive with health data (a microSD card has none): "nicht
			// vorhanden", never "in Ordnung" (ORB-MON-006).
			out.checks[CheckDriveHealth] = checkState{State: StateAbsent, At: &at}
			return out
		}
		warn := []string{}
		for _, r := range readings {
			if r.Warning {
				warn = append(warn, r.Name)
			}
		}
		if len(warn) > 0 {
			out.checks[CheckDriveHealth] = checkState{State: StateFinding, At: &at, Params: map[string]any{"drives": len(warn)}}
			// The warning is stored as a finding with its reading time, so
			// that it survives a restart (the cache of the dashboard alert does
			// not); the cache reading of the same drive is not alerted a second
			// time (shown once, corrected 2027-01-01).
			for _, name := range warn {
				out.findings = append(out.findings, driveHealthFinding(name, at))
			}
		} else {
			out.checks[CheckDriveHealth] = checkState{State: StateOK, At: &at, Params: map[string]any{"drives": len(readings)}}
		}
	case brokerclient.CodeBusy, brokerclient.CodeRateLimited:
		out.postpone = true
	default:
		out.failed = true
		out.checks[CheckDriveHealth] = checkState{State: StateFailed, At: &at}
	}
	return out
}

// driveHealthFinding is the dashboard hint of a drive whose last health
// reading warns, with the time of the reading (ORB-MON-007). It is stored in
// the job so that it survives a restart; the shape is the one of the cache
// alert of metrics.Evaluate (step 4b), which is not alerted a second time.
func driveHealthFinding(drive string, at time.Time) metrics.Alert {
	params := map[string]any{"drive": drive, "read_at": at.UTC().Format(time.RFC3339)}
	return metrics.Alert{
		ID:       "drive_health:" + drive,
		Level:    metrics.LevelRelevant,
		Cause:    metrics.Message{Key: "alert.drive_health.cause", Params: params},
		Impact:   metrics.Message{Key: "alert.drive_health.impact", Params: params},
		NextStep: metrics.Message{Key: "alert.drive_health.next", Params: params},
	}
}

// newerVersion says whether candidate is strictly newer than running, in the
// version order of the release verification (relverify). A version that does
// not parse — a dev build — cannot be compared: the finding stays, nothing is
// dropped that cannot be proven installed (corrected 2027-01-01).
func newerVersion(candidate, running string) bool {
	c, errC := relverify.ParseVersion(candidate)
	r, errR := relverify.ParseVersion(running)
	if errC != nil || errR != nil {
		return true
	}
	return relverify.Compare(c, r) > 0
}

// findingVersion reads the version of a stored release finding.
func findingVersion(f metrics.Alert) string {
	return paramVersion(f.Cause.Params)
}

// paramVersion reads a version string from params.
func paramVersion(params map[string]any) string {
	if v, ok := params["version"].(string); ok {
		return v
	}
	return ""
}

// runRelease runs the existing release check on the chosen channel (ORB-MON-005).
func (s *Service) runRelease(ctx context.Context, now time.Time) jobOutcome {
	available, at, err := s.cfg.Release.RunCheck(ctx)
	out := jobOutcome{checks: map[CheckID]checkState{}}
	at = at.UTC()
	if err != nil {
		switch err.Code {
		case updater.CodeBusy, updater.CodeRateLimited:
			out.postpone = true
		default:
			out.failed = true
			out.checks[CheckRelease] = checkState{State: StateFailed, At: &at}
		}
		return out
	}
	if available != nil {
		out.checks[CheckRelease] = checkState{State: StateFinding, At: &at, Params: map[string]any{"version": available.Version}}
		out.findings = []metrics.Alert{releaseFinding(available.Version, at)}
	} else {
		out.checks[CheckRelease] = checkState{State: StateOK, At: &at}
	}
	return out
}

// releaseFinding is the dashboard hint of a newer Oarfish release, with the
// time of the check (ORB-MON-007). Installing stays a click (ORB-UPD-002).
func releaseFinding(version string, at time.Time) metrics.Alert {
	params := map[string]any{"version": version, "read_at": at.Format(time.RFC3339)}
	return metrics.Alert{
		ID:       "update_available",
		Level:    metrics.LevelInformational,
		Cause:    metrics.Message{Key: "alert.update_available.cause", Params: params},
		Impact:   metrics.Message{Key: "alert.update_available.impact", Params: params},
		NextStep: metrics.Message{Key: "alert.update_available.next", Params: params},
	}
}

// runAppList downloads the signed app list and lets the root side accept it.
// Without the containers plugin there are no apps the list is for: the check
// shows "nicht vorhanden" and the job waits for its next slot.
func (s *Service) runAppList(ctx context.Context, now time.Time) jobOutcome {
	out := jobOutcome{checks: map[CheckID]checkState{}}
	at := now.UTC()
	if s.cfg.ContainersOn != nil && !s.cfg.ContainersOn(ctx) {
		out.checks[CheckAppList] = checkState{State: StateAbsent, At: &at}
		out.checks[CheckOwnImages] = checkState{State: StateAbsent, At: &at}
		out.postpone = true
		out.keep = true
		return out
	}
	s.checkOwnImages(ctx, now, &out)
	code, _, stamp := s.cfg.AppList.Check(ctx)
	if t, err := time.Parse(time.RFC3339, stamp); err == nil {
		at = t.UTC()
	}
	switch code {
	case brokerclient.CodeSuccess, brokerclient.CodeAppListOld:
		// An older download also says that there is nothing newer.
		out.checks[CheckAppList] = checkState{State: StateOK, At: &at}
	case brokerclient.CodeBusy, brokerclient.CodeRateLimited:
		out.postpone = true
	default:
		out.failed = true
		out.checks[CheckAppList] = checkState{State: StateFailed, At: &at}
	}
	return out
}
