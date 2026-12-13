package main

import (
	"os"
	"strings"
	"testing"
)

// countSyncs counts the fsyncs of the record from now on.
func countSyncs(tb *testBroker) *int {
	n := new(int)
	tb.rec.sync = func(f *os.File) error { *n++; return f.Sync() }
	return n
}

func recordText(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(dir + "/" + recordFile)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const statusLine = `{"v":1,"op":"status","correlation_id":"` + testCID + `"}`

// ADR 0014 S10: a service that is taken over cannot push the record out of its
// two files, or wear the card, with requests that are refused.
func TestRejectedFloodIsSummarised(t *testing.T) {
	tb := newTestBroker(t, &fakeSys{})
	syncs := countSyncs(tb)
	bad := strings.Repeat("e", 64)
	flood := []string{
		svcWith(opServiceStart, demo, bad),
		powerWith(opSystemReboot, bad),
		adminLine(opAdminClose, "grant", testGrant),
		`{"v":1,"op":"admin.close_all","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"nothing.here","correlation_id":"` + testCID + `"}`,
	}
	for i := 0; i < 10000; i++ {
		tb.ask(t, flood[i%len(flood)])
	}
	if got := recordText(t, tb.state); got != "" || *syncs != 0 {
		t.Fatalf("within the window: %d fsyncs, %d bytes", *syncs, len(got))
	}
	tb.clock.add(summaryWindow)
	tb.respond(Caller{UID: testUID}, []byte(statusLine))
	got := recordText(t, tb.state)
	if n := strings.Count(got, "\n"); n != len(flood) || *syncs != 1 {
		t.Fatalf("%d lines and %d fsyncs, want %d and 1:\n%s", n, *syncs, len(flood), got)
	}
	if n := strings.Count(got, `"count":2000`); n != len(flood) {
		t.Fatalf("%d lines count 2000:\n%s", n, got)
	}
	if strings.Contains(got, "nothing.here") || strings.Contains(got, demo) {
		t.Fatalf("a summary carries a name of the caller:\n%s", got)
	}
}

// Beyond summaryKinds kinds everything is one line.
func TestSummaryLinesAreBounded(t *testing.T) {
	tb := newTestBroker(t, &fakeSys{})
	for i := 0; i < 100; i++ {
		if err := tb.rec.reject("op", strings.Repeat("x", 1+i%20), "-", codeBusy); err != nil {
			t.Fatal(err)
		}
	}
	if err := tb.rec.flush(); err != nil {
		t.Fatal(err)
	}
	got := recordText(t, tb.state)
	if n := strings.Count(got, "\n"); n != summaryKinds+1 || !strings.Contains(got, `"result":"other"`) {
		t.Fatalf("%d lines:\n%s", n, got)
	}
}

// An operation that was accepted keeps its own line and fsync, at once, also in
// the middle of a flood.
func TestAcceptedOperationsAreNeverMerged(t *testing.T) {
	var shows []string
	for i := 0; i < 5; i++ {
		shows = append(shows, showOut(demo, "ActiveState", "inactive", "SubState", "dead"), showOut(demo))
	}
	tb := newTestBroker(t, (&fakeSys{}).show(shows...))
	syncs := countSyncs(tb)
	for i := 1; i <= 5; i++ {
		tb.ask(t, svcWith(opServiceStart, demo, strings.Repeat("e", 64)))
		if a := tb.ask(t, svc(opServiceStart, demo)); a.Code != codeSuccess {
			t.Fatalf("start %d: %+v", i, a)
		}
		got := recordText(t, tb.state)
		if n := strings.Count(got, `"result":"success"`); n != i || *syncs != i || strings.Contains(got, `"count"`) {
			t.Fatalf("after %d accepted operations: %d lines, %d fsyncs:\n%s", i, n, *syncs, got)
		}
	}
}

// An accepted power operation writes the pending counts first: the shutdown
// ends the broker.
func TestPowerFlushesTheSummary(t *testing.T) {
	tb := newTestBroker(t, &fakeSys{})
	tb.ask(t, adminLine(opAdminClose, "grant", strings.Repeat("e", 64)))
	if a := tb.ask(t, power(opSystemReboot)); a.Code != codeAccepted {
		t.Fatalf("%+v", a)
	}
	if got := recordText(t, tb.state); !strings.Contains(got, `"count":1`) {
		t.Fatalf("no summary:\n%s", got)
	}
}

// worker.probe needs no grant, so its rate is what bounds its lines.
func TestProbeRateWindow(t *testing.T) {
	tb := newTestBroker(t, &fakeSys{})
	syncs := countSyncs(tb)
	limited := 0
	for i := 0; i < 10000; i++ {
		if a := tb.ask(t, probeLine); a.Code == codeRateLimited {
			if a.RetryAfterS < 1 {
				t.Fatalf("%+v", a)
			}
			limited++
		}
	}
	if limited != 10000-probeMax {
		t.Fatalf("%d refused, want %d", limited, 10000-probeMax)
	}
	got := recordText(t, tb.state)
	if n := strings.Count(got, "\n"); n > 2*probeMax || *syncs > 2*probeMax {
		t.Fatalf("%d lines, %d fsyncs:\n%s", n, *syncs, got)
	}
	if tb.mayExit() {
		t.Fatal("the broker may exit and forget the window")
	}
	tb.clock.add(tb.o.rateWindow)
	if a := tb.ask(t, probeLine); a.Code == codeRateLimited {
		t.Fatal("the window did not open again")
	}
}
