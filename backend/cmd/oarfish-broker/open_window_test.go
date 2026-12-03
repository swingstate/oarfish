package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The open window: at most openMax Argon2id computations per minute for
// admin.open and admin.change together.

// windowBroker is an enrolled broker with the production limit. hashes counts
// the computations since the enrolment (release runs after each one).
func windowBroker(t *testing.T) (tb *testBroker, hashes *int) {
	t.Helper()
	tb = enrolledBroker(t, &fakeSys{})
	tb.admin.openMax = productionOptions().openMax
	hashes = new(int)
	tb.admin.release = func() { *hashes++ }
	return tb, hashes
}

var (
	rightOpen = adminLine(opAdminOpen, "password", testPassword)
	wrongOpen = adminLine(opAdminOpen, "password", "wrong-fake-password")
)

func TestOpenWindowRefusesTheSeventh(t *testing.T) {
	if got := productionOptions().openMax; got != 6 {
		t.Fatalf("production limit %d, want 6", got)
	}
	tb, hashes := windowBroker(t)
	for range 6 {
		tb.open(t)
	}
	a := tb.ask(t, rightOpen)
	if a.Code != codeOpenRateLimited || a.RetryAfterS != 0 || a.Grant != "" {
		t.Fatalf("7th: %+v", a)
	}
	if *hashes != 6 {
		t.Fatalf("%d hashes, want 6", *hashes)
	}
}

func TestOpenWindowIsSharedWithChange(t *testing.T) {
	const fakeNew = "brand-new-fake-password"
	badChange := adminLine(opAdminChange, "password", "wrong-fake-password", "new_password", fakeNew)
	change := adminLine(opAdminChange, "password", testPassword, "new_password", fakeNew)
	tb, hashes := windowBroker(t)
	for range 3 {
		wantCode(t, tb.ask(t, badChange), codeWrongPassword, "")
	}
	for range 3 {
		tb.open(t)
	}
	for _, line := range []string{rightOpen, change} {
		wantCode(t, tb.ask(t, line), codeOpenRateLimited, "")
	}
	if *hashes != 6 {
		t.Fatalf("%d hashes, want 6", *hashes)
	}
	// A change that succeeds computes two hashes and counts both. With one
	// place left it is refused before the first.
	tb, hashes = windowBroker(t)
	for range 5 {
		tb.open(t)
	}
	wantCode(t, tb.ask(t, change), codeOpenRateLimited, "")
	if *hashes != 5 {
		t.Fatalf("%d hashes, want 5", *hashes)
	}
	tb, hashes = windowBroker(t)
	wantCode(t, tb.ask(t, change), codeSuccess, "")
	for range 4 {
		wantCode(t, tb.ask(t, wrongOpen), codeWrongPassword, "")
	}
	wantCode(t, tb.ask(t, wrongOpen), codeOpenRateLimited, "")
	if *hashes != 6 {
		t.Fatalf("%d hashes, want 6", *hashes)
	}
}

func TestOpenWindowCountsEveryOutcome(t *testing.T) {
	tb, hashes := windowBroker(t) // the preset test grant is one of the 8
	for i := range maxGrants - 1 {
		tb.storeGrant(t, strings.Repeat("0", 63)+string(rune('1'+i)), tb.boot.d+grantLifetime)
	}
	wantCode(t, tb.ask(t, rightOpen), codeTooManyGrants, "")
	wantCode(t, tb.ask(t, rightOpen), codeTooManyGrants, "")
	wantCode(t, tb.ask(t, wrongOpen), codeWrongPassword, "")
	wantCode(t, tb.ask(t, wrongOpen), codeWrongPassword, "")
	if err := tb.admin.removeGrants(); err != nil {
		t.Fatal(err)
	}
	tb.open(t)
	tb.open(t)
	wantCode(t, tb.ask(t, rightOpen), codeOpenRateLimited, "")
	if *hashes != 6 {
		t.Fatalf("%d hashes, want 6", *hashes)
	}
}

func TestOpenWindowResetsAfterAMinute(t *testing.T) {
	tb, _ := windowBroker(t)
	for range 6 {
		tb.open(t)
	}
	if tb.mayExit() {
		t.Fatal("the broker may exit with a slot in the window")
	}
	if got, want := tb.windowEmptyAt(), tb.clock.Now().Add(time.Minute); !got.Equal(want) {
		t.Fatalf("window empty at %v, want %v", got, want)
	}
	tb.boot.add(time.Minute - time.Nanosecond)
	wantCode(t, tb.ask(t, rightOpen), codeOpenRateLimited, "") // a refusal takes no slot
	tb.boot.add(time.Nanosecond)
	if !tb.mayExit() {
		t.Fatal("an empty window keeps the broker")
	}
	for range 6 {
		tb.open(t)
		tb.admin.removeGrants()
	}
}

func TestOpenWindowSurvivesARestart(t *testing.T) {
	tb, _ := windowBroker(t)
	for range 6 {
		tb.open(t)
	}
	o, _, j := testOptions(t, &fakeSys{})
	o.grantsDir, o.stateDir = tb.grants, tb.state
	o.boot = tb.boot.Now
	o.openMax = productionOptions().openMax
	fresh := newBroker(o, testUID, &journal{w: j})
	if a := decodeAnswer(t, fresh.respond(Caller{UID: testUID}, []byte(rightOpen))); a.Code != codeOpenRateLimited {
		t.Fatalf("a new broker forgot the window: %+v", a)
	}
}

// A window that cannot be written lets no hash run.
func TestOpenWindowThatCannotBeWritten(t *testing.T) {
	tb, hashes := windowBroker(t)
	if err := os.Mkdir(tb.grants+"/"+openFile, 0o700); err != nil {
		t.Fatal(err)
	}
	wantCode(t, tb.ask(t, rightOpen), codeInternal, "")
	if *hashes != 0 {
		t.Fatalf("%d hashes", *hashes)
	}
}

// Refusals are counted in the summary; accepted opens keep their own line.
func TestOpenWindowInTheRecord(t *testing.T) {
	tb, _ := windowBroker(t)
	if err := os.Remove(tb.state + "/" + recordFile); err != nil {
		t.Fatal(err)
	}
	syncs := countSyncs(tb)
	for range 6 {
		tb.open(t)
	}
	for range 100 {
		tb.ask(t, rightOpen)
	}
	got := recordText(t, tb.state)
	if n := strings.Count(got, `"result":"success"`); n != 6 || *syncs != 6 || strings.Count(got, "\n") != 6 || strings.Contains(got, `"count"`) {
		t.Fatalf("%d success lines, %d fsyncs:\n%s", n, *syncs, got)
	}
	tb.clock.add(summaryWindow)
	tb.respond(Caller{UID: testUID}, []byte(statusLine))
	got = recordText(t, tb.state)
	if strings.Count(got, "\n") != 7 || !strings.Contains(got, `"op":"admin.open","target":"admin","result":"open_rate_limited","cid":"-","grant":"-","count":100}`) {
		t.Fatalf("no summary:\n%s", got)
	}
}
