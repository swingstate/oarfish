package audit

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func rejected(r Result, t Target) Event {
	return Event{User: NoUser, Action: RequestRejected, Target: t, Result: r, CorrelationID: cid}
}

func (f *fixture) files(t *testing.T) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Join(f.dir, DirName))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	slices.Sort(out)
	return out
}

// ADR 0012 N7 "Audit flood": what a client without a session can cause goes to
// rejected.jsonl; the main ring holds nothing of it.
func TestSessionlessEntriesGoToTheSecondRing(t *testing.T) {
	f := newFixture(t)
	f.log.Record(Event{User: NoUser, Action: LoginFailed, Target: TargetSession, Result: InvalidCredentials, CorrelationID: cid})
	f.log.Record(Event{User: NoUser, Action: LoginFailed, Target: TargetSetup, Result: InvalidSetupToken, CorrelationID: cid})
	f.log.Record(rejected(HostRejected, TargetUpdate))
	f.log.Record(Event{User: "admin-test", Action: LoginSucceeded, Target: TargetSession, Result: Success, CorrelationID: cid})
	f.log.Record(Event{User: "admin-test", Action: AdminFailed, Target: TargetAdmin, Result: WrongPassword, CorrelationID: cid})
	f.clock.Advance(AggregateWindow + FlushDelay)
	main := f.lines(t, FileName)
	for _, e := range main {
		if a := e["action"]; a == "login_failed" || a == "request_rejected" {
			t.Errorf("%v in the main ring", e)
		}
	}
	if len(main) != 2 {
		t.Fatalf("main ring: %v", main)
	}
	rej := f.lines(t, RejectedFileName)
	if len(rej) != 3 {
		t.Fatalf("second ring: %v", rej)
	}
	for _, e := range rej {
		if len(e) != 8 { // time, user, plugin, action, target, result, correlation_id, count: no address
			t.Errorf("entry %v has other fields than the fixed ones", e)
		}
	}
	fi, err := os.Stat(filepath.Join(f.dir, DirName, RejectedFileName))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("rejected.jsonl: %v %v", fi, err)
	}
}

// A flood can never rotate an administrative action out of the main ring.
func TestFloodDoesNotRotateTheMainRing(t *testing.T) {
	f := newFixture(t)
	f.log.Record(Event{User: "admin-test", Action: SystemReboot, Target: TargetSystem, Result: Success, CorrelationID: cid})
	f.clock.Advance(FlushDelay)
	targets := []Target{}
	for tg := range targets0() {
		targets = append(targets, tg)
	}
	results := []Result{}
	for r := range results0() {
		results = append(results, r)
	}
	for round := 0; round < 12; round++ {
		for _, tg := range targets {
			for _, r := range results {
				f.log.Record(rejected(r, tg))
				f.log.Record(Event{User: NoUser, Action: LoginFailed, Target: tg, Result: r, CorrelationID: cid})
			}
		}
		f.clock.Advance(AggregateWindow + FlushDelay)
	}
	names := f.files(t)
	if !slices.Contains(names, RejectedFileName+".1") {
		t.Fatalf("the flood did not rotate the second ring: %v", names)
	}
	if slices.Contains(names, FileName+".1") || slices.Contains(names, RejectedFileName+".2") {
		t.Fatalf("unexpected files %v", names)
	}
	for _, n := range []string{RejectedFileName, RejectedFileName + ".1"} {
		if fi, _ := os.Stat(filepath.Join(f.dir, DirName, n)); fi.Size() > RejectedMaxFileSize {
			t.Errorf("%s is %d bytes", n, fi.Size())
		}
	}
	if got := f.lines(t, FileName); len(got) != 1 || got[0]["action"] != "system_reboot" {
		t.Fatalf("the main ring changed: %v", got)
	}
}

func targets0() map[Target]bool { return targets }
func results0() map[Result]bool { return results }

// The window of a kind is one minute and grows to 15 minutes after five windows
// in a row; a quiet window starts it again.
func TestRejectedWindowGrows(t *testing.T) {
	f := newFixture(t)
	e := rejected(HostRejected, TargetNone)
	times := func() []time.Time {
		var out []time.Time
		for _, l := range f.lines(t, RejectedFileName) {
			ts, err := time.Parse(time.RFC3339, l["time"].(string))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, ts)
		}
		return out
	}
	for i := 0; i < 20*6; i++ { // 20 minutes, an attempt every 10 s
		f.log.Record(e)
		f.clock.Advance(10 * time.Second)
	}
	f.clock.Advance(FlushDelay)
	got := times()
	if len(got) < 6 {
		t.Fatalf("%d entries: %v", len(got), got)
	}
	for i := 1; i < WindowsBeforeGrowth; i++ {
		if d := got[i].Sub(got[i-1]); d != AggregateWindow {
			t.Errorf("window %d is %s, want one minute", i, d)
		}
	}
	if d := got[WindowsBeforeGrowth].Sub(got[WindowsBeforeGrowth-1]); d != AggregateWindow {
		t.Errorf("window 5 to 6: %s", d)
	}
	if len(got) > WindowsBeforeGrowth+2 {
		t.Errorf("%d entries in 20 minutes: the window did not grow: %v", len(got), got)
	}
	// 15 minutes of calm: the next attempt starts with a one-minute window.
	f.clock.Advance(GrownWindow + AggregateWindow)
	n := len(times())
	f.log.Record(e)
	f.clock.Advance(AggregateWindow + FlushDelay)
	f.log.Record(e)
	f.clock.Advance(AggregateWindow + FlushDelay)
	if after := len(times()); after-n < 2 {
		t.Fatalf("after a quiet time the window is still long (%d new entries)", after-n)
	}
}

// Close writes the windows that are still open, also a grown one.
func TestCloseWritesTheSecondRing(t *testing.T) {
	f := newFixture(t)
	f.log.Record(rejected(HostRejected, TargetPower))
	f.log.Record(rejected(HostRejected, TargetPower))
	f.log.Close()
	got := f.lines(t, RejectedFileName)
	if len(got) != 1 || got[0]["count"] != float64(2) || got[0]["target"] != "power" {
		t.Fatalf("%v", got)
	}
	if f.clock.Pending() != 0 {
		t.Fatal("a timer left after Close")
	}
}

// The fixed targets are in the set; a host name or an address is not.
func TestFixedTargetsOnly(t *testing.T) {
	f := newFixture(t)
	for _, tg := range []Target{TargetUpdate, TargetServices, TargetPower, TargetSettings, TargetNone} {
		f.log.Record(rejected(HostRejected, tg))
	}
	for _, tg := range []Target{"device.example", "192.0.2.1", "host:8484", "update/../x"} {
		f.log.Record(rejected(HostRejected, tg))
	}
	if st := f.log.Stats(); st.Dropped != 4 {
		t.Fatalf("dropped %d, want 4", st.Dropped)
	}
	f.log.Close()
	if n := len(f.lines(t, RejectedFileName)); n != 5 {
		t.Fatalf("%d entries, want 5", n)
	}
}
