package monitor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/metrics"
)

type fakeSystem struct {
	ops     []string
	code    brokerclient.Code
	plan    *brokerclient.OSPlan
	running *brokerclient.OSRunning
	checks  int
}

func (f *fakeSystem) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	return brokerclient.Status{Operations: f.ops}, brokerclient.CodeSuccess
}

func (f *fakeSystem) OSState(context.Context, string) (brokerclient.OSState, brokerclient.Code) {
	return brokerclient.OSState{Plan: f.plan, Running: f.running}, brokerclient.CodeSuccess
}

func (f *fakeSystem) OSCheck(context.Context, string) brokerclient.Code {
	f.checks++
	return f.code
}

type fakeApps struct {
	rows   []brokerclient.Container
	images []brokerclient.OwnImage
	code   brokerclient.Code
}

func (f *fakeApps) ContainerList(context.Context, string, string) (brokerclient.ContainerList, brokerclient.Code) {
	return brokerclient.ContainerList{Rows: f.rows}, f.code
}

func (f *fakeApps) ContainerOwnCheck(context.Context, string) ([]brokerclient.OwnImage, brokerclient.Code) {
	return f.images, f.code
}

func ids(alerts []metrics.Alert) string {
	var out []string
	for _, a := range alerts {
		out = append(out, a.ID)
	}
	return strings.Join(out, " ")
}

// A started look is read at a later wake; a look that left no plan failed.
func TestSystemJob(t *testing.T) {
	r := newRig(t)
	now := r.clock.Now()
	run := func() jobOutcome { return r.runOS(context.Background(), now) }
	stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339) }

	r.system.code = brokerclient.CodeAccepted
	if out := run(); !out.postpone || out.retry != osPoll || out.checks[CheckSystem].State != StateRunning {
		t.Fatalf("started: %+v", out)
	}
	r.system.running = &brokerclient.OSRunning{Name: "os.check"}
	if out := run(); !out.postpone || r.system.checks != 1 {
		t.Fatalf("while it runs: %+v", out)
	}
	r.system.running = nil
	r.system.plan = &brokerclient.OSPlan{CheckedAt: stamp(now), Total: 2, Reboot: true,
		Packages: []brokerclient.OSPackage{{Name: "openssl", Kind: "security"}, {Name: "vim", Kind: "regular"}}}
	out := run()
	if out.checks[CheckSystem].State != StateFinding || ids(out.findings) != "os_updates os_reboot" || out.findings[0].Level != metrics.LevelRelevant || r.system.checks != 1 {
		t.Fatalf("read: %+v", out)
	}
	// The look that was started left the old plan: failed, not "in Ordnung".
	r.system.plan = &brokerclient.OSPlan{CheckedAt: stamp(now.Add(-24 * time.Hour))}
	run()
	if out := run(); !out.failed {
		t.Fatalf("no new plan: %+v", out)
	}
	// Somebody else looked recently: that plan counts.
	r.system.code = brokerclient.CodeRateLimited
	if out := run(); out.checks[CheckSystem].State != StateOK || len(out.findings) != 0 {
		t.Fatalf("rate limited: %+v", out)
	}
	r.system.plan.Incomplete = true
	if out := run(); !out.failed {
		t.Errorf("incomplete and empty: %+v", out)
	}
	r.system.ops = nil
	if out := run(); out.checks[CheckSystem].State != StateAbsent {
		t.Errorf("old root programs: %+v", out)
	}
}

func TestAppsJob(t *testing.T) {
	r := newRig(t)
	run := func() jobOutcome { return r.runApps(context.Background(), r.clock.Now()) }
	app := func(name, state string, expected bool) brokerclient.Container {
		return brokerclient.Container{Template: name, State: state, Expected: expected}
	}
	r.apps.rows = []brokerclient.Container{
		app("down", "exited", true), app("stopped", "exited", false), {Name: "web", State: "exited"},
		{Own: "sick", State: "running", Expected: true, Health: "unhealthy", Restarts: 1},
		{Template: "fine", State: "running", Expected: true, Update: true},
	}
	out := run()
	if got := ids(out.findings); got != "app_down:down app_unhealthy:sick app_updates" {
		t.Fatalf("findings %q", got)
	}
	// Restarting again and again, counted between two readings.
	r.apps.rows[3].Restarts = 1 + restartLoop
	if got := ids(run().findings); !strings.Contains(got, "app_restarts:sick") {
		t.Errorf("restarts: %q", got)
	}
	r.apps.rows = nil
	if out := run(); out.checks[CheckApps].State != StateAbsent || len(out.findings) != 0 {
		t.Errorf("no apps: %+v", out)
	}
	r.containers = false
	if out := run(); out.checks[CheckApps].State != StateAbsent {
		t.Errorf("plugin off: %+v", out)
	}
	r.containers, r.apps.code = true, brokerclient.CodeInternal
	if out := run(); !out.failed {
		t.Errorf("failure: %+v", out)
	}
}

func TestOwnImages(t *testing.T) {
	r := newRig(t)
	run := func() jobOutcome { return r.runAppList(context.Background(), r.clock.Now()) }
	for _, c := range []struct {
		states []string
		want   string
		hints  int
	}{
		{nil, StateAbsent, 0},
		{[]string{"current", "pinned"}, StateOK, 0},
		{[]string{"current", "unknown"}, StateFailed, 0},
		{[]string{"newer", "unknown"}, StateFinding, 1},
	} {
		r.apps.images = nil
		for _, s := range c.states {
			r.apps.images = append(r.apps.images, brokerclient.OwnImage{Name: "web", State: s})
		}
		out := run()
		if out.checks[CheckOwnImages].State != c.want || len(out.findings) != c.hints {
			t.Errorf("%v: %+v", c.states, out)
		}
	}
}

// A drive warning goes when the page Speicher has read the drive as good since.
func TestDriveWarningOvertaken(t *testing.T) {
	r := newRig(t)
	at := r.clock.Now()
	var warn []string
	var read time.Time
	r.cfg.DriveWarnings = func() ([]string, time.Time) { return warn, read }
	f := driveHealthFinding("sda", at)
	for _, c := range []struct {
		warn []string
		read time.Time
		gone bool
	}{
		{nil, time.Time{}, false},
		{nil, at.Add(-time.Hour), false},
		{[]string{"sda"}, at.Add(time.Hour), false},
		{nil, at.Add(time.Hour), true},
	} {
		warn, read = c.warn, c.read
		if got := r.supersededDrive(f); got != c.gone {
			t.Errorf("%v %v: %v", c.warn, c.read, got)
		}
	}
}

// A finding that stays is not written with every reading.
func TestStandingFindingIsNotWrittenAlways(t *testing.T) {
	r := newRig(t)
	r.sensors.snap.Storage[0].UsedPercent = 90
	r.Sync(context.Background())
	used := 90.0
	for range 24 * 12 {
		used += 0.01
		r.sensors.snap.Storage[0].UsedPercent = used
		r.clock.Advance(5 * time.Minute)
	}
	if r.writeCount > 80 {
		t.Errorf("%d writes in 24 h", r.writeCount)
	}
}
