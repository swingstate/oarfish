package monitor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
	"github.com/swingstate/oarfish/backend/internal/metrics"
	"github.com/swingstate/oarfish/backend/internal/securefile"
	"github.com/swingstate/oarfish/backend/internal/updater"
)

// Class C: these tests prove the timing rules, the state file and the closed
// job table against fake sources and a clock that moves by hand. They prove
// nothing about a device.

// fakeSensors answers a fixed snapshot.
type fakeSensors struct {
	snap metrics.Snapshot
	n    int
}

func (f *fakeSensors) CollectSensors(now time.Time) metrics.Snapshot {
	f.n++
	s := f.snap
	s.CollectedAt = now.UTC().Truncate(time.Millisecond)
	return s
}

// fakeHealth answers a fixed reading.
type fakeHealth struct {
	readings []brokerclient.StorageHealth
	code     brokerclient.Code
	n        int
}

func (f *fakeHealth) ReadHealthNow(ctx context.Context, cid string) ([]brokerclient.StorageHealth, time.Time, brokerclient.Code) {
	f.n++
	return f.readings, time.Now(), f.code
}

// fakeRelease answers a fixed result.
type fakeRelease struct {
	available *updater.Available
	err       *updater.Error
	n         int
}

func (f *fakeRelease) RunCheck(ctx context.Context) (*updater.Available, time.Time, *updater.Error) {
	f.n++
	return f.available, time.Now(), f.err
}

// fakeAppList answers a fixed code.
type fakeAppList struct {
	code brokerclient.Code
	n    int
}

func (f *fakeAppList) Check(ctx context.Context) (brokerclient.Code, int, string) {
	f.n++
	return f.code, 0, time.Now().UTC().Format(time.RFC3339)
}

// rig is the service with fake sources and a clock that moves by hand.
type rig struct {
	*Service
	clock          *clocktest.Fake
	sensors        *fakeSensors
	health         *fakeHealth
	release        *fakeRelease
	applist        *fakeAppList
	system         *fakeSystem
	apps           *fakeApps
	dir            string
	active         bool
	busy           bool
	clockSet       bool
	containers     bool
	rand           float64
	registryRead   bool // the plugin registry was read once (the broker answered)
	runningVersion string
	writeCount     int // writes of the state file, counted by the WriteFile fake
}

func newRig(t *testing.T) *rig {
	t.Helper()
	c := clocktest.New()
	r := &rig{clock: c, dir: t.TempDir(), active: true, clockSet: true, containers: true, rand: 0.5, registryRead: true, runningVersion: "dev",
		sensors: &fakeSensors{snap: metrics.Snapshot{
			Temperatures: []metrics.Temperature{{ID: "cpu", Name: "cpu", CPU: true, Celsius: floatPtr(52)}},
			Storage:      []metrics.Storage{{MountPoint: "/", FSType: "ext4", UsedPercent: 41}},
			Fans:         []metrics.Fan{{ID: "fan1", RPM: intPtr(2400)}},
			Power:        metrics.Power{Undervoltage: boolPtr(false)},
			Arrays:       []metrics.Array{{Name: "md0", State: "clean"}},
		}},
		health:  &fakeHealth{readings: []brokerclient.StorageHealth{{Name: "nvme0n1"}}, code: brokerclient.CodeSuccess},
		release: &fakeRelease{},
		applist: &fakeAppList{code: brokerclient.CodeSuccess},
		system: &fakeSystem{ops: []string{"os.check"}, code: brokerclient.CodeRateLimited,
			plan: &brokerclient.OSPlan{CheckedAt: "2027-01-01T00:00:00Z"}},
		apps: &fakeApps{code: brokerclient.CodeSuccess},
	}
	r.Service = New(r.config())
	t.Cleanup(func() { r.Service.Close() })
	return r
}

// config is the Config of the rig; restart builds a new service from it. The
// active question models plugins.SwitchedOn: while the registry was never
// read (the root service not reachable yet), the plugin counts as off.
func (r *rig) config() Config {
	return Config{
		Dir:            r.dir,
		Clock:          r.clock,
		Active:         func(ctx context.Context) bool { return r.active && r.registryRead },
		Sensors:        r.sensors,
		Health:         r.health,
		Release:        r.release,
		AppList:        r.applist,
		System:         r.system,
		Apps:           r.apps,
		ContainersOn:   func(ctx context.Context) bool { return r.containers },
		Busy:           func() bool { return r.busy },
		ClockSet:       func(now time.Time) bool { return r.clockSet },
		Rand:           func() float64 { return r.rand },
		NewID:          func() string { return "0123456789abcdef" },
		RegistryKnown:  func() bool { return r.registryRead },
		RunningVersion: func() string { return r.runningVersion },
		WriteFile: func(path string, data []byte) error {
			r.writeCount++
			return securefile.WriteAtomic(path, data)
		},
	}
}

// restart closes the service and starts a new one on the same state file and
// clock, like a restart of the core.
func (r *rig) restart(t *testing.T) {
	t.Helper()
	r.Service.Close()
	r.Service = New(r.config())
	t.Cleanup(func() { r.Service.Close() })
}

func floatPtr(v float64) *float64 { return &v }
func intPtr(v int) *int           { return &v }
func boolPtr(v bool) *bool        { return &v }

// state reads the state file from disk.
func (r *rig) state(t *testing.T) *fileState {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(r.dir, stateFileName))
	if err != nil {
		t.Fatalf("state file: %v", err)
	}
	st, err := decodeState(raw)
	if err != nil {
		t.Fatalf("state file does not decode: %v", err)
	}
	return st
}

// runs counts the runs of all sources.
func (r *rig) runs() int {
	return r.sensors.n + r.health.n + r.release.n + r.applist.n
}

// TestStartDelay: no job runs in the first 10 minutes after the start; after
// that the overdue jobs run once each, one after the other.
func TestStartDelay(t *testing.T) {
	r := newRig(t)
	r.Sync(context.Background())
	r.clock.Advance(9 * time.Minute)
	if n := r.runs(); n != 0 {
		t.Fatalf("runs before the start delay ended: %d", n)
	}
	// The first wake at the end of the delay, then the overdue jobs one after
	// the other with their small gaps.
	r.clock.Advance(startDelay - 9*time.Minute + 3*time.Minute)
	if r.sensors.n != 1 || r.health.n != 1 || r.release.n != 1 || r.applist.n != 1 {
		t.Errorf("runs: sensors %d health %d release %d applist %d", r.sensors.n, r.health.n, r.release.n, r.applist.n)
	}
	// No catch-up burst: a minute later every job has still run exactly once.
	r.clock.Advance(time.Minute)
	if r.sensors.n != 1 || r.health.n != 1 || r.release.n != 1 || r.applist.n != 1 {
		t.Errorf("a job ran twice for one slot: sensors %d health %d release %d applist %d", r.sensors.n, r.health.n, r.release.n, r.applist.n)
	}
	for _, d := range jobTable {
		if js := r.state(t).Jobs[d.id]; js.LastRun == nil {
			t.Errorf("%s never ran", d.id)
		}
	}
}

// TestIntervalAndJitter: after a run the next run is the interval plus the
// jitter; with a fixed random source the time is exact.
func TestIntervalAndJitter(t *testing.T) {
	r := newRig(t)
	r.rand = 0.5 // half of the bound
	r.Sync(context.Background())
	r.clock.Advance(startDelay + 3*time.Minute)
	st := r.state(t)
	// sensors: every 5 minutes, jitter bound 30 s, drawn 15 s.
	want := st.Jobs[JobSensors].LastRun.Add(5*time.Minute + 15*time.Second)
	if got := st.Jobs[JobSensors].NextRun; got == nil || !got.Equal(want) {
		t.Fatalf("next run of sensors = %v, want %v", got, want)
	}
	// The next run comes at that time, not before.
	next := *st.Jobs[JobSensors].NextRun
	before := r.sensors.n
	r.clock.Advance(next.Sub(r.clock.Now()) - time.Second)
	if r.sensors.n != before {
		t.Error("sensors ran before its next run")
	}
	r.clock.Advance(2 * time.Second)
	if r.sensors.n != before+1 {
		t.Error("sensors did not run at its next run")
	}
}

// TestOverdueRunsOnce: a job whose next run lies in the past runs exactly
// once after the start delay, never a second time for the same slot.
func TestOverdueRunsOnce(t *testing.T) {
	r := newRig(t)
	// A state file from an earlier life: sensors overdue by an hour.
	past := clocktest.Start.Add(-time.Hour)
	st := defaultState()
	st.Jobs[JobSensors].NextRun = &past
	st.Jobs[JobSensors].LastRun = &past
	raw, _ := json.Marshal(st)
	if err := os.WriteFile(filepath.Join(r.dir, stateFileName), append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	r.Sync(context.Background())
	r.clock.Advance(startDelay + 2*time.Minute)
	if r.sensors.n != 1 {
		t.Fatalf("overdue sensors ran %d times, want 1", r.sensors.n)
	}
	// Much later: the next slot comes, but the overdue slot is not repeated.
	r.clock.Advance(6 * time.Minute)
	if r.sensors.n != 2 {
		t.Fatalf("sensors ran %d times, want 2 (one per slot)", r.sensors.n)
	}
}

// TestClockJump: a jump forward makes the passed slots overdue, and each job
// runs once for them; a jump back lets the jobs wait.
func TestClockJump(t *testing.T) {
	r := newRig(t)
	r.Sync(context.Background())
	// Only the sensors job runs, with the longest choice, to keep the wakes few.
	if err := r.SetSettings(context.Background(), []JobSetting{
		{ID: JobSensors, On: true, EveryMin: 60},
		{ID: JobHealth, On: false, EveryMin: 360},
		{ID: JobRelease, On: false, EveryMin: 1440},
		{ID: JobAppList, On: false, EveryMin: 10080},
		{ID: JobOS, On: false, EveryMin: 1440},
		{ID: JobApps, On: false, EveryMin: 5},
		{ID: JobAuto, On: false, EveryMin: 15},
	}); err != nil {
		t.Fatal(err)
	}
	r.clock.Advance(startDelay + 3*time.Minute)
	before := r.runs()
	if before == 0 {
		t.Fatal("no job ran after the start delay")
	}
	// A day forward: the passed slots are overdue and run, one per slot.
	r.clock.Advance(24 * time.Hour)
	if r.runs() <= before {
		t.Fatal("no job ran after the clock jumped forward")
	}
	st := r.state(t)
	for _, d := range jobTable {
		if js := st.Jobs[d.id]; js.On && (js.NextRun == nil || !js.NextRun.After(r.clock.Now())) {
			t.Errorf("%s: next run %v is not in the future", d.id, js.NextRun)
		}
	}
	// A jump back: nothing is due, nothing runs.
	before = r.runs()
	r.clock.Advance(-12 * time.Hour)
	r.clock.Advance(time.Minute)
	if r.runs() != before {
		t.Error("a job ran after the clock jumped back")
	}
}

// TestClockNotSet: while the clock is not set, nothing is timed by wall clock
// and nothing is written; the start delay begins when the clock is set.
func TestClockNotSet(t *testing.T) {
	r := newRig(t)
	r.clockSet = false
	r.Sync(context.Background())
	r.clock.Advance(3 * time.Hour)
	if n := r.runs(); n != 0 {
		t.Fatalf("runs while the clock is not set: %d", n)
	}
	if _, err := os.Stat(filepath.Join(r.dir, stateFileName)); !os.IsNotExist(err) {
		t.Error("the state file was written while the clock is not set")
	}
	// The clock is set: the start delay begins now.
	r.clockSet = true
	r.clock.Advance(clockPoll)
	r.clock.Advance(9 * time.Minute)
	if n := r.runs(); n != 0 {
		t.Fatalf("runs before the delay after the clock was set: %d", n)
	}
	r.clock.Advance(2 * time.Minute)
	if n := r.runs(); n == 0 {
		t.Fatal("no job ran after the delay that began with the clock")
	}
}

// TestBusyPostpones: a busy system postpones a due job to its next slot; that
// is not an error and counts no failure.
func TestBusyPostpones(t *testing.T) {
	r := newRig(t)
	r.busy = true
	r.Sync(context.Background())
	r.clock.Advance(startDelay + time.Minute)
	if n := r.runs(); n != 0 {
		t.Fatalf("runs while busy: %d", n)
	}
	st := r.state(t)
	if js := st.Jobs[JobSensors]; js.Failures != 0 || js.LastRun != nil {
		t.Errorf("busy counted as a run or failure: %+v", js)
	}
	if js := st.Jobs[JobSensors]; js.NextRun == nil || !js.NextRun.After(r.clock.Now()) {
		t.Errorf("busy did not postpone to the next slot: %v", js.NextRun)
	}
	// Not busy any more: the job runs at its next slot.
	r.busy = false
	r.clock.Advance(6 * time.Minute)
	if r.sensors.n == 0 {
		t.Error("the postponed job never ran")
	}
}

// TestPluginOff: while the plugin is off, no job runs, nothing is written and
// there are no findings; switching it off stops the scheduler and removes the
// alerts.
func TestPluginOff(t *testing.T) {
	r := newRig(t)
	r.active = false
	r.Sync(context.Background())
	r.clock.Advance(time.Hour)
	if n := r.runs(); n != 0 {
		t.Fatalf("runs while the plugin is off: %d", n)
	}
	if _, err := os.Stat(filepath.Join(r.dir, stateFileName)); !os.IsNotExist(err) {
		t.Error("the state file was written while the plugin is off")
	}
	if f := r.Findings(); f != nil {
		t.Errorf("findings while off: %v", f)
	}
	// On, a finding exists; off, it is gone and the file carries none.
	r.active = true
	r.Sync(context.Background())
	r.clock.Advance(startDelay + time.Minute)
	r.sensors.snap.Temperatures[0].Celsius = floatPtr(85) // critical
	r.clock.Advance(6 * time.Minute)
	if len(r.Findings()) == 0 {
		t.Fatal("no finding while on")
	}
	r.active = false
	r.Sync(context.Background())
	if f := r.Findings(); f != nil {
		t.Errorf("findings after switching off: %v", f)
	}
	st := r.state(t)
	for _, d := range jobTable {
		if len(st.Jobs[d.id].Findings) != 0 {
			t.Errorf("%s kept findings in the file after switching off", d.id)
		}
	}
	// A later activation does not show the old readings again.
	r.active = true
	r.Sync(context.Background())
	if f := r.Findings(); len(f) != 0 {
		t.Errorf("stale findings after re-activation: %v", f)
	}
}

// TestStateFileBroken: an unreadable file, an unknown schema and a file of a
// release without the plugin mean the defaults and a clean start.
func TestStateFileBroken(t *testing.T) {
	for _, name := range []string{"garbage", "unknown-schema", "unknown-job", "bad-interval"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			var raw []byte
			switch name {
			case "garbage":
				raw = []byte("{not json")
			case "unknown-schema":
				raw = []byte(`{"schema":99,"jobs":{}}`)
			case "unknown-job":
				raw = []byte(`{"schema":1,"jobs":{"teleport":{"on":true,"every_min":5,"failures":0}}}`)
			case "bad-interval":
				raw = []byte(`{"schema":1,"jobs":{"sensors":{"on":true,"every_min":7,"failures":0}}}`)
			}
			if err := os.WriteFile(filepath.Join(r.dir, stateFileName), raw, 0o600); err != nil {
				t.Fatal(err)
			}
			r.Sync(context.Background())
			r.clock.Advance(startDelay + time.Minute)
			if n := r.runs(); n == 0 {
				t.Error("no job ran with the default state")
			}
			st := r.state(t)
			// The defaults: every job on with its default interval.
			for _, d := range jobTable {
				if js := st.Jobs[d.id]; !js.On || js.EveryMin != int(d.defEvery/time.Minute) {
					t.Errorf("%s: defaults not applied: %+v", d.id, js)
				}
			}
		})
	}
}

// TestStepBackStartsCleanly: a state file of a newer schema (a release after a
// step back) is unused; the service starts with defaults and writes its own
// schema.
func TestStepBackStartsCleanly(t *testing.T) {
	r := newRig(t)
	raw := []byte(`{"schema":2,"jobs":{"sensors":{"on":false,"every_min":60,"failures":0}},"future":true}`)
	if err := os.WriteFile(filepath.Join(r.dir, stateFileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r.Sync(context.Background())
	r.clock.Advance(startDelay + time.Minute)
	st := r.state(t)
	if st.Schema != SchemaVersion {
		t.Errorf("schema = %d, want %d", st.Schema, SchemaVersion)
	}
	if js := st.Jobs[JobSensors]; !js.On || js.EveryMin != 5 {
		t.Errorf("the file of the newer release was not replaced by defaults: %+v", js)
	}
}

// TestWriteOnlyOnChange: a run that changes nothing does not write the file; a
// change does.
func TestWriteOnlyOnChange(t *testing.T) {
	r := newRig(t)
	r.Sync(context.Background())
	r.clock.Advance(startDelay + time.Minute)
	path := filepath.Join(r.dir, stateFileName)
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info1, _ := os.Stat(path)
	// The same outcome at the next slot: same readings, same state but for the
	// times. The times change, so the file is written — but a Settings call
	// that changes nothing must not write.
	before, _ := os.ReadFile(path)
	if err := r.SetSettings(context.Background(), []JobSetting{{ID: JobSensors, On: true, EveryMin: 5}}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("an unchanged setting wrote the file")
	}
	_ = first
	_ = info1
	// A real change writes.
	if err := r.SetSettings(context.Background(), []JobSetting{{ID: JobSensors, On: true, EveryMin: 15}}); err != nil {
		t.Fatal(err)
	}
	changed, _ := os.ReadFile(path)
	if string(before) == string(changed) {
		t.Error("a changed setting did not write the file")
	}
}

// TestClosedJobTable: no request and no plugin can add a job; the table is
// exactly the jobs of stages M1 and M2 with their closed intervals.
func TestClosedJobTable(t *testing.T) {
	want := []JobID{JobSensors, JobHealth, JobRelease, JobAppList, JobOS, JobApps, JobAuto}
	got := JobIDs()
	if len(got) != len(want) {
		t.Fatalf("jobs = %v, want %v", got, want)
	}
	for i, id := range want {
		if got[i] != id {
			t.Errorf("job %d = %s, want %s", i, got[i], id)
		}
	}
	r := newRig(t)
	r.active = true
	r.Sync(context.Background())
	// A request with an unknown job is refused; no job appears.
	if err := r.RunNow(context.Background(), "teleport"); err != ErrUnknownJob {
		t.Errorf("RunNow with an unknown job: %v", err)
	}
	if err := r.SetSettings(context.Background(), []JobSetting{{ID: "teleport", On: true, EveryMin: 5}}); err != ErrUnknownJob {
		t.Errorf("SetSettings with an unknown job: %v", err)
	}
	// An interval outside the closed list is refused.
	if err := r.SetSettings(context.Background(), []JobSetting{{ID: JobSensors, On: true, EveryMin: 7}}); err != ErrIntervalNotOffered {
		t.Errorf("SetSettings with a free interval: %v", err)
	}
	if err := r.SetSettings(context.Background(), []JobSetting{{ID: JobHealth, On: true, EveryMin: 5}}); err != ErrIntervalNotOffered {
		t.Errorf("SetSettings with another job's interval: %v", err)
	}
	if len(JobIDs()) != 7 {
		t.Error("the table grew")
	}
}

// TestQuietHint: a failed check is its own quiet hint after three failures and
// goes with the next good run; it never says "all fine".
func TestQuietHint(t *testing.T) {
	r := newRig(t)
	r.health.code = brokerclient.CodeUnavailable
	r.Sync(context.Background())
	// Only the health job runs, to keep the wakes few.
	if err := r.SetSettings(context.Background(), []JobSetting{
		{ID: JobSensors, On: false, EveryMin: 5},
		{ID: JobRelease, On: false, EveryMin: 1440},
		{ID: JobAppList, On: false, EveryMin: 10080},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		r.clock.Advance(startDelay + 7*time.Hour)
	}
	findings := r.Findings()
	if len(findings) != 1 || findings[0].ID != "monitor_check_failed:"+string(JobHealth) {
		t.Fatalf("findings after three failures: %+v", findings)
	}
	if findings[0].Level != metrics.LevelInformational {
		t.Errorf("the quiet hint is not informational: %s", findings[0].Level)
	}
	if !strings.HasPrefix(findings[0].Cause.Key, "alert.monitor_check_failed."+string(JobHealth)) {
		t.Errorf("the quiet hint has no own keys: %s", findings[0].Cause.Key)
	}
	// The next good run clears it.
	r.health.code = brokerclient.CodeSuccess
	r.clock.Advance(7 * time.Hour)
	for _, f := range r.Findings() {
		if strings.HasPrefix(f.ID, "monitor_check_failed:") {
			t.Errorf("the quiet hint stayed after a good run: %+v", f)
		}
	}
}

// TestManualRun: "Jetzt prüfen" runs the job now, is rate limited per job and
// refuses what is off.
func TestManualRun(t *testing.T) {
	r := newRig(t)
	r.Sync(context.Background())
	// Before the start delay a manual run works (it is a click, not the schedule).
	if err := r.RunNow(context.Background(), JobSensors); err != nil {
		t.Fatalf("manual run: %v", err)
	}
	if r.sensors.n != 1 {
		t.Fatal("the manual run did not run the job")
	}
	// Directly again: rate limited with a wait.
	var rl *RateLimited
	if err := r.RunNow(context.Background(), JobSensors); err == nil {
		t.Fatal("the second manual run was not rate limited")
	} else if !errorsAs(err, &rl) {
		t.Fatalf("the second manual run: %T %v", err, err)
	} else if rl.Wait < 1 || rl.Wait > 60 {
		t.Errorf("wait = %d", rl.Wait)
	}
	// Another job is not held back by the first one's limit.
	if err := r.RunNow(context.Background(), JobHealth); err != nil {
		t.Errorf("another job: %v", err)
	}
	// After a minute the same job runs again.
	r.clock.Advance(time.Minute + time.Second)
	if err := r.RunNow(context.Background(), JobSensors); err != nil {
		t.Errorf("after the limit: %v", err)
	}
	// A job that is off and a plugin that is off are refused.
	if err := r.SetSettings(context.Background(), []JobSetting{{ID: JobHealth, On: false, EveryMin: 360}}); err != nil {
		t.Fatal(err)
	}
	if err := r.RunNow(context.Background(), JobHealth); err != ErrJobOff {
		t.Errorf("a job that is off: %v", err)
	}
	r.active = false
	if err := r.RunNow(context.Background(), JobSensors); err != ErrPluginOff {
		t.Errorf("plugin off: %v", err)
	}
}

// TestSensorsAbsent: what the hardware does not have shows as absent, never as
// ok; a finding carries the time of its reading.
func TestSensorsAbsent(t *testing.T) {
	r := newRig(t)
	r.sensors.snap = metrics.Snapshot{
		Temperatures: []metrics.Temperature{{ID: "cpu", CPU: true, Celsius: floatPtr(52)}},
		Storage:      []metrics.Storage{{MountPoint: "/", FSType: "ext4", UsedPercent: 41}},
	}
	r.Sync(context.Background())
	if err := r.RunNow(context.Background(), JobSensors); err != nil {
		t.Fatal(err)
	}
	page := r.Page()
	var fan, power, raid string
	for _, j := range page.Jobs {
		for _, c := range j.Checks {
			switch c.ID {
			case CheckFan:
				fan = c.State
			case CheckPower:
				power = c.State
			case CheckRAID:
				raid = c.State
			}
		}
	}
	if fan != StateAbsent || power != StateAbsent || raid != StateAbsent {
		t.Errorf("absent hardware: fan %s power %s raid %s", fan, power, raid)
	}
	// A finding carries read_at.
	r.sensors.snap.Temperatures[0].Celsius = floatPtr(85)
	r.clock.Advance(time.Minute + time.Second) // the rate limit of a manual run
	if err := r.RunNow(context.Background(), JobSensors); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range r.Findings() {
		if f.ID == "cpu_temperature" {
			found = true
			if f.Cause.Params["read_at"] == nil {
				t.Error("the finding carries no read_at")
			}
		}
	}
	if !found {
		t.Error("no temperature finding")
	}
}

// TestAppListNeedsContainers: without the containers plugin the app list job
// shows absent and does not run.
func TestAppListNeedsContainers(t *testing.T) {
	r := newRig(t)
	r.containers = false
	r.Sync(context.Background())
	if err := r.RunNow(context.Background(), JobAppList); err != nil {
		t.Fatal(err)
	}
	if r.applist.n != 0 {
		t.Error("the app list ran without the containers plugin")
	}
	page := r.Page()
	for _, j := range page.Jobs {
		if j.ID != JobAppList {
			continue
		}
		for _, c := range j.Checks {
			if c.State != StateAbsent {
				t.Errorf("app list without containers: %s", c.State)
			}
		}
	}
}

// TestReleaseFinding: a newer release is a finding with its version and the
// time of the check; none is ok.
func TestReleaseFinding(t *testing.T) {
	r := newRig(t)
	r.release.available = &updater.Available{Version: "v0.2.0", Channel: "stable"}
	r.Sync(context.Background())
	if err := r.RunNow(context.Background(), JobRelease); err != nil {
		t.Fatal(err)
	}
	var found *metrics.Alert
	for i, f := range r.Findings() {
		if f.ID == "update_available" {
			found = &r.Findings()[i]
		}
	}
	if found == nil {
		t.Fatal("no release finding")
	}
	if found.Cause.Params["version"] != "v0.2.0" || found.Cause.Params["read_at"] == nil {
		t.Errorf("release finding params: %v", found.Cause.Params)
	}
	// No newer release: the finding goes.
	r.release.available = nil
	r.clock.Advance(time.Minute + time.Second)
	if err := r.RunNow(context.Background(), JobRelease); err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Findings() {
		if f.ID == "update_available" {
			t.Error("the release finding stayed without a newer release")
		}
	}
}

// TestRestartKeepsFindings: a graceful restart of the core does not delete
// the findings; only switching the plugin off or removing it clears them
// (corrected 2027-01-01).
func TestRestartKeepsFindings(t *testing.T) {
	r := newRig(t)
	r.sensors.snap.Temperatures[0].Celsius = floatPtr(85) // critical
	r.Sync(context.Background())
	r.clock.Advance(startDelay + time.Minute)
	if len(r.Findings()) == 0 {
		t.Fatal("no finding before the restart")
	}
	r.restart(t)
	r.Sync(context.Background())
	if len(r.Findings()) == 0 {
		t.Error("the restart deleted the findings")
	}
	// Switching off still clears them.
	r.active = false
	r.Sync(context.Background())
	if len(r.Findings()) != 0 {
		t.Error("switching off did not clear the findings")
	}
}

// TestDriveWarningSurvivesRestart: a drive warning is stored as a finding of
// the health job with its reading time, so that it survives a restart (the
// cache of the dashboard alert does not); corrected 2027-01-01.
func TestDriveWarningSurvivesRestart(t *testing.T) {
	r := newRig(t)
	r.health.readings = []brokerclient.StorageHealth{{Name: "nvme0n1", Warning: true}}
	r.Sync(context.Background())
	r.clock.Advance(startDelay + time.Minute)
	var found *metrics.Alert
	for i, f := range r.Findings() {
		if f.ID == "drive_health:nvme0n1" {
			found = &r.Findings()[i]
		}
	}
	if found == nil {
		t.Fatal("no drive health finding")
	}
	if found.Cause.Params["read_at"] == nil || found.Cause.Params["drive"] != "nvme0n1" {
		t.Errorf("the drive finding carries no reading time and drive: %+v", found.Cause.Params)
	}
	r.restart(t)
	r.Sync(context.Background())
	still := false
	for _, f := range r.Findings() {
		if f.ID == "drive_health:nvme0n1" {
			still = true
		}
	}
	if !still {
		t.Error("the restart deleted the drive warning")
	}
}

// TestReleaseFindingDroppedWhenInstalled: a stored release finding whose
// version is not newer than the running one is dropped and the row is not a
// finding any more (corrected 2027-01-01).
func TestReleaseFindingDroppedWhenInstalled(t *testing.T) {
	r := newRig(t)
	r.runningVersion = "0.2.0"
	r.release.available = &updater.Available{Version: "0.2.0", Channel: "stable"}
	r.Sync(context.Background())
	if err := r.RunNow(context.Background(), JobRelease); err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Findings() {
		if f.ID == "update_available" {
			t.Errorf("the finding of the installed version is still shown: %+v", f)
		}
	}
	assertReleaseRow(t, r, StateOK)
	// An older running version keeps the finding and the row.
	r.runningVersion = "0.1.0"
	if !hasReleaseFinding(r) {
		t.Error("the finding of a newer version was dropped")
	}
	assertReleaseRow(t, r, StateFinding)
	// A running version that does not parse (a dev build) keeps the finding:
	// nothing is dropped that cannot be proven installed.
	r.runningVersion = "dev"
	if !hasReleaseFinding(r) {
		t.Error("the finding was dropped although the running version cannot be compared")
	}
}

func hasReleaseFinding(r *rig) bool {
	for _, f := range r.Findings() {
		if f.ID == "update_available" {
			return true
		}
	}
	return false
}

func assertReleaseRow(t *testing.T, r *rig, want string) {
	t.Helper()
	for _, j := range r.Page().Jobs {
		if j.ID != JobRelease {
			continue
		}
		for _, c := range j.Checks {
			if c.ID == CheckRelease && c.State != want {
				t.Errorf("release row state = %s, want %s", c.State, want)
			}
		}
	}
}

// TestWritesOver24Hours: a run of the 5-minute sensors job that changed only
// times or good measured values is written at most once an hour, so that the
// microSD card is spared (ORB-MON-003, corrected 2027-01-01); a finding
// writes at once.
func TestWritesOver24Hours(t *testing.T) {
	r := newRig(t)
	// Only the sensors job runs, every 5 minutes.
	if err := r.SetSettings(context.Background(), []JobSetting{
		{ID: JobHealth, On: false, EveryMin: 360},
		{ID: JobRelease, On: false, EveryMin: 1440},
		{ID: JobAppList, On: false, EveryMin: 10080},
		{ID: JobAuto, On: false, EveryMin: 15},
	}); err != nil {
		t.Fatal(err)
	}
	r.Sync(context.Background())
	// 24 hours in 5-minute steps, with a good measured value that changes on
	// every run (never a finding).
	for i := 0; i < 288; i++ {
		r.sensors.snap.Temperatures[0].Celsius = floatPtr(52 + float64(i%5))
		r.clock.Advance(5 * time.Minute)
	}
	if r.sensors.n < 200 {
		t.Fatalf("the sensors job ran only %d times in 24 h", r.sensors.n)
	}
	// About one write an hour, not one per run (about 288).
	if r.writeCount > 26 {
		t.Errorf("writes over 24 h: %d, want at most about one an hour", r.writeCount)
	}
	if r.writeCount < 20 {
		t.Errorf("writes over 24 h: %d, the hourly write is missing", r.writeCount)
	}
	// A finding writes at once, without waiting for the hour.
	before := r.writeCount
	r.sensors.snap.Temperatures[0].Celsius = floatPtr(85)
	r.clock.Advance(6 * time.Minute)
	if r.writeCount != before+1 {
		t.Errorf("a new finding did not write at once: writes %d -> %d", before, r.writeCount)
	}
}

// TestStartAfterBoot: while the registry was never read (the root service not
// reachable yet at the start of the core), the plugin counts as off and Sync
// retries until the registry was read once, so that the scheduler starts
// after boot (corrected 2027-01-01).
func TestStartAfterBoot(t *testing.T) {
	r := newRig(t)
	r.registryRead = false
	r.Sync(context.Background())
	r.clock.Advance(startDelay + time.Minute)
	if n := r.runs(); n != 0 {
		t.Fatalf("jobs ran while the registry was never read: %d", n)
	}
	// The root service comes up: the retry asks again and starts the scheduler.
	r.registryRead = true
	r.clock.Advance(syncRetry)
	r.clock.Advance(startDelay + time.Minute)
	if r.runs() == 0 {
		t.Error("the scheduler never started after the registry was read")
	}
	// While the plugin is genuinely off and the registry was read, nothing
	// retries: a later activation without a sync starts nothing.
	r2 := newRig(t)
	r2.active = false
	r2.Sync(context.Background())
	r2.clock.Advance(10 * syncRetry)
	r2.active = true
	r2.clock.Advance(startDelay + time.Minute + 10*syncRetry)
	if r2.runs() != 0 {
		t.Error("a retry ran although the registry was read and the plugin off")
	}
}

// errorsAs is errors.As for the test.
func errorsAs(err error, target any) bool {
	switch t := target.(type) {
	case **RateLimited:
		if e, ok := err.(*RateLimited); ok {
			*t = e
			return true
		}
	}
	return false
}
