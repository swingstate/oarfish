package monitor

import (
	"context"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

type fakeUpdates struct {
	rows    []brokerclient.Container
	started []string
	answer  brokerclient.Code
	op      brokerclient.Operation
}

func (f *fakeUpdates) ContainerList(context.Context, string, string) (brokerclient.ContainerList, brokerclient.Code) {
	return brokerclient.ContainerList{Rows: f.rows}, brokerclient.CodeSuccess
}

func (f *fakeUpdates) ContainerAutoUpdate(_ context.Context, id, _ string) brokerclient.Code {
	f.started = append(f.started, id)
	return f.answer
}

func (f *fakeUpdates) OperationStatus(context.Context, string, string) (brokerclient.Operation, brokerclient.Code) {
	return f.op, brokerclient.CodeSuccess
}

func autoRow(id, app string) brokerclient.Container {
	return brokerclient.Container{ID: id, Template: app, State: "running", Auto: true, Update: true}
}

func night(hour int) time.Time { return time.Date(2027, 1, 2, hour, 10, 0, 0, time.Local) }

// Only at night, only with consent, one app after the other, each once.
func TestAutoUpdateWindowAndOrder(t *testing.T) {
	r := newRig(t)
	f := &fakeUpdates{answer: brokerclient.CodeAccepted, rows: []brokerclient.Container{
		autoRow("b", "uptime-kuma"), autoRow("a", "excalidraw"),
		{ID: "own", Own: "web", State: "running", Auto: true, Update: true},
		{ID: "no", Template: "vaultwarden", State: "running", Update: true},
	}}
	var audits []brokerclient.Code
	r.Service.cfg.Updates = f
	r.Service.cfg.Audit = func(_ string, c brokerclient.Code) { audits = append(audits, c) }
	run := func(at time.Time) jobOutcome { return r.runAutoUpdate(context.Background(), at) }

	for _, hour := range []int{2, 5, 14} {
		run(night(hour))
	}
	if len(f.started) != 0 {
		t.Fatalf("outside the window: %v", f.started)
	}
	r.clockSet = false
	run(night(3))
	r.clockSet = true
	if len(f.started) != 0 {
		t.Fatalf("without a set clock: %v", f.started)
	}
	if out := run(night(3)); !out.postpone || len(f.started) != 1 || f.started[0] != "a" {
		t.Fatalf("first: %+v %v", out, f.started)
	}
	f.op = brokerclient.Operation{Done: false}
	run(night(3).Add(time.Minute))
	if len(f.started) != 1 {
		t.Fatalf("while one runs: %v", f.started)
	}
	f.op = brokerclient.Operation{Done: true, Result: brokerclient.CodeUpdateRolledBack}
	run(night(3).Add(2 * time.Minute))
	f.op.Result = brokerclient.CodeSuccess
	run(night(3).Add(3 * time.Minute))
	run(night(4))
	if len(f.started) != 2 || f.started[1] != "b" {
		t.Fatalf("each once: %v", f.started)
	}
	if len(audits) != 2 || audits[0] != brokerclient.CodeUpdateRolledBack || audits[1] != brokerclient.CodeSuccess {
		t.Fatalf("audit %v", audits)
	}
}

// What is left out says why.
func TestAutoUpdateSkips(t *testing.T) {
	r := newRig(t)
	stopped := autoRow("a", "excalidraw")
	stopped.State = "exited"
	held := autoRow("b", "uptime-kuma")
	held.Held = true
	f := &fakeUpdates{answer: brokerclient.CodeNotEnoughSpace, rows: []brokerclient.Container{stopped, held, autoRow("c", "vaultwarden")}}
	r.Service.cfg.Updates = f
	run := func(at time.Time) jobOutcome { return r.runAutoUpdate(context.Background(), at) }
	run(night(3))
	out := run(night(3).Add(time.Minute))
	want := "app_auto_stopped:excalidraw app_auto_held:uptime-kuma app_auto_space:vaultwarden"
	if got := ids(out.findings); got != want || out.checks[CheckAutoUpdate].State != StateFinding || len(f.started) != 1 {
		t.Fatalf("%q %v %+v", got, f.started, out.checks)
	}
	f.rows = nil
	if out := run(night(4)); out.checks[CheckAutoUpdate].State != StateAbsent {
		t.Errorf("no consent: %+v", out.checks)
	}
}
