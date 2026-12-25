package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Class C (ADR 0011 B9): the administration mode against a fake boot clock and
// temporary directories. Throwaway passwords only; nothing here is a real
// secret.

func adminLine(op string, members ...string) string {
	s := `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `"`
	for i := 0; i+1 < len(members); i += 2 {
		s += `,"` + members[i] + `":` + jsonString(members[i+1])
	}
	return s + "}"
}

// enrolled returns a broker with a verifier for testPassword.
func enrolledBroker(t *testing.T, sys *fakeSys) *testBroker {
	t.Helper()
	tb := newTestBroker(t, sys)
	wantCode(t, tb.ask(t, adminLine(opAdminEnroll, "password", testPassword)), codeSuccess, "")
	return tb
}

func (tb *testBroker) open(t *testing.T) string {
	t.Helper()
	a := tb.ask(t, adminLine(opAdminOpen, "password", testPassword))
	if a.Code != codeSuccess || !validGrant(a.Grant) || a.ExpiresInS != 900 {
		t.Fatalf("open: %+v", a)
	}
	return a.Grant
}

// The lifetime a request may ask for (ADR 0014 A15): 5 to 60 whole minutes or
// the longest life of a session; without it 15 minutes.
func TestOpenWithMinutes(t *testing.T) {
	open := func(minutes string) string {
		return `{"v":1,"op":"admin.open","correlation_id":"` + testCID + `","password":` + jsonString(testPassword) + `,"minutes":` + minutes + `}`
	}
	for minutes, seconds := range map[string]int{"5": 300, "15": 900, "60": 3600, "720": 43200} {
		tb := enrolledBroker(t, &fakeSys{})
		wantCode(t, tb.ask(t, adminLine(opAdminClose, "grant", testGrant)), codeSuccess, "") // the fixture's own
		a := tb.ask(t, open(minutes))
		if a.Code != codeSuccess || a.ExpiresInS != seconds {
			t.Fatalf("minutes %s: %+v", minutes, a)
		}
		tb.boot.add(time.Duration(seconds-1) * time.Second)
		if live, err := tb.admin.liveGrants(tb.boot.d); err != nil || live != 1 {
			t.Errorf("minutes %s: %d grants just before the end (%v)", minutes, live, err)
		}
		tb.boot.add(2 * time.Second)
		if live, err := tb.admin.liveGrants(tb.boot.d); err != nil || live != 0 {
			t.Errorf("minutes %s: %d grants after the end (%v)", minutes, live, err)
		}
	}
	tb := enrolledBroker(t, &fakeSys{})
	for _, bad := range []string{"0", "4", "61", "719", "721", "-5", "5.5", `"15"`, "null", "1e9"} {
		wantCode(t, tb.ask(t, open(bad)), codeBadRequest, "")
	}
	// Only admin.open takes it.
	wantCode(t, tb.ask(t, strings.Replace(open("15"), "admin.open", "admin.enroll", 1)), codeBadRequest, "")
}

func TestEnrollOpenClose(t *testing.T) {
	tb := newTestBroker(t, (&fakeSys{}).show(showOut(demo, "ActiveState", "inactive", "SubState", "dead"), showOut(demo)))
	// Nothing is enrolled: no mode can be opened or changed.
	wantCode(t, tb.ask(t, adminLine(opAdminOpen, "password", testPassword)), codeNotEnrolled, "")
	wantCode(t, tb.ask(t, adminLine(opAdminChange, "password", testPassword, "new_password", "other-fake-password")), codeNotEnrolled, "")
	wantCode(t, tb.ask(t, adminLine(opAdminEnroll, "password", testPassword)), codeSuccess, "")
	fi, err := os.Stat(filepath.Join(tb.state, verifierFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("verifier: %v %v", fi, err)
	}
	g := tb.open(t)
	// A changing operation with that grant runs; without one it does not.
	wantCode(t, tb.ask(t, svcWith(opServiceStart, demo, g)), codeSuccess, "active")
	if names, _ := os.ReadDir(tb.grants); !hasEntry(names, grantName(g)) {
		t.Fatal("the grant file is not named by the hash of the grant")
	}
	wantCode(t, tb.ask(t, adminLine(opAdminClose, "grant", g)), codeSuccess, "")
	n := len(tb.sys.callList())
	wantCode(t, tb.ask(t, svcWith(opServiceStart, demo, g)), codeAdminRequired, "")
	if len(tb.sys.callList()) != n {
		t.Fatal("a closed grant reached systemctl")
	}
	// Closing again, or closing a grant that never existed, is not an error.
	wantCode(t, tb.ask(t, adminLine(opAdminClose, "grant", g)), codeSuccess, "")
}

func hasEntry(es []os.DirEntry, name string) bool {
	for _, e := range es {
		if e.Name() == name {
			return true
		}
	}
	return false
}

func TestEnrollOnlyOnce(t *testing.T) {
	tb := enrolledBroker(t, &fakeSys{})
	wantCode(t, tb.ask(t, adminLine(opAdminEnroll, "password", "another-fake-password")), codeAlreadyEnrolled, "")
	// The first verifier still holds.
	tb.open(t)
}

// BF-A1: a grant lives 15 minutes from the password and use does not extend it.
func TestGrantExpiresAndIsNotExtended(t *testing.T) {
	sys := (&fakeSys{}).show(showOut(demo, "ActiveState", "inactive", "SubState", "dead"), showOut(demo))
	tb := enrolledBroker(t, sys)
	g := tb.open(t)
	tb.boot.add(10 * time.Minute)
	wantCode(t, tb.ask(t, svcWith(opServiceStart, demo, g)), codeSuccess, "active") // use at minute 10
	tb.boot.add(4*time.Minute + 58*time.Second)                                     // 14:58
	if live, _ := tb.admin.check(g); !live {
		t.Fatal("the grant ended early")
	}
	tb.boot.add(2 * time.Second) // 15:00 sharp: gone, although it was used at minute 10
	if live, _ := tb.admin.check(g); live {
		t.Fatal("use extended the grant")
	}
	n := len(tb.sys.callList())
	wantCode(t, tb.ask(t, svcWith(opServiceStop, demo, g)), codeAdminRequired, "")
	wantCode(t, tb.ask(t, powerWith(opSystemReboot, g)), codeAdminRequired, "")
	if len(tb.sys.callList()) != n {
		t.Fatal("an expired grant reached systemctl")
	}
}

// BF-A2: no grant, a grant of the wrong form, an unknown one and an expired one
// are all refused before any systemctl call, for every changing operation.
func TestChangingOperationsNeedAGrant(t *testing.T) {
	tb := newTestBroker(t, &fakeSys{})
	other := strings.Repeat("b", 64)
	tb.storeGrant(t, strings.Repeat("c", 64), tb.boot.d-time.Second) // expired
	for _, g := range []string{other, strings.Repeat("c", 64)} {
		for _, line := range []string{svcWith(opServiceStart, demo, g), svcWith(opServiceStop, demo, g), svcWith(opServiceRestart, demo, g),
			powerWith(opSystemReboot, g), powerWith(opSystemPoweroff, g)} {
			wantCode(t, tb.ask(t, line), codeAdminRequired, "")
		}
	}
	for _, line := range []string{
		`{"v":1,"op":"service.start","unit":"` + demo + `","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"system.reboot","correlation_id":"` + testCID + `"}`,
		svcWith(opServiceStart, demo, strings.Repeat("B", 64)),
		svcWith(opServiceStart, demo, "abc"),
		svcWith(opServiceStart, demo, strings.Repeat("a", 65)),
	} {
		wantCode(t, tb.ask(t, line), codeBadRequest, "")
	}
	if len(tb.sys.callList()) != 0 || len(tb.window) != 0 {
		t.Fatalf("a refused request ran something: %q %v", tb.sys.callList(), tb.window)
	}
	// A grant file that is not a plain decimal number never counts.
	for _, junk := range []string{"", "x\n", "99999999999\nmore", "-5\n", "0099999999\n", "99999999999"} {
		g := strings.Repeat("d", 64)
		writeFile(t, filepath.Join(tb.grants, grantName(g)), junk, 0o600)
		wantCode(t, tb.ask(t, svcWith(opServiceStart, demo, g)), codeAdminRequired, "")
	}
}

func TestNinthGrantRefused(t *testing.T) {
	tb := enrolledBroker(t, &fakeSys{})
	tb.admin.removeGrants() // the preset test grant
	var first string
	for i := 0; i < maxGrants; i++ {
		g := tb.open(t)
		if i == 0 {
			first = g
		}
	}
	wantCode(t, tb.ask(t, adminLine(opAdminOpen, "password", testPassword)), codeTooManyGrants, "")
	wantCode(t, tb.ask(t, adminLine(opAdminClose, "grant", first)), codeSuccess, "")
	tb.open(t)
	// Expired grants do not count against the 8.
	tb.boot.add(grantLifetime + time.Second)
	for i := 0; i < maxGrants; i++ {
		tb.open(t)
	}
}

func TestCloseAll(t *testing.T) {
	tb := enrolledBroker(t, &fakeSys{})
	g1, g2 := tb.open(t), tb.open(t)
	wantCode(t, tb.ask(t, adminLine(opAdminCloseAll)), codeSuccess, "")
	for _, g := range []string{g1, g2, testGrant} {
		if live, _ := tb.admin.check(g); live {
			t.Fatal("close_all left a grant")
		}
	}
}

// BF-A3: a password change needs the old password and deletes every grant.
func TestChangeDeletesAllGrants(t *testing.T) {
	tb := enrolledBroker(t, &fakeSys{})
	g1, g2 := tb.open(t), tb.open(t)
	wantCode(t, tb.ask(t, adminLine(opAdminChange, "password", "not-the-password", "new_password", "brand-new-fake-password")), codeWrongPassword, "")
	for _, g := range []string{g1, g2} {
		if live, _ := tb.admin.check(g); !live {
			t.Fatal("a refused change deleted a grant")
		}
	}
	wantCode(t, tb.ask(t, adminLine(opAdminChange, "password", testPassword, "new_password", "brand-new-fake-password")), codeSuccess, "")
	for _, g := range []string{g1, g2, testGrant} {
		if live, _ := tb.admin.check(g); live {
			t.Fatal("a change left a grant")
		}
	}
	wantCode(t, tb.ask(t, adminLine(opAdminOpen, "password", testPassword)), codeWrongPassword, "")
	a := tb.ask(t, adminLine(opAdminOpen, "password", "brand-new-fake-password"))
	if a.Code != codeSuccess {
		t.Fatalf("new password: %+v", a)
	}
}

// BF-A4: from the 5th consecutive wrong password 1 s, doubling to 1 minute.
func TestLimiterSteps(t *testing.T) {
	tb := enrolledBroker(t, &fakeSys{})
	bad := adminLine(opAdminOpen, "password", "wrong-fake-password")
	for i := 1; i <= 4; i++ {
		wantCode(t, tb.ask(t, bad), codeWrongPassword, "") // no wait yet
	}
	wantCode(t, tb.ask(t, bad), codeWrongPassword, "") // the 5th: answered, then 1 s
	for _, wait := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		wait *= time.Second
		a := tb.ask(t, bad)
		if a.Code != codeRateLimited || a.RetryAfterS != int(wait/time.Second) {
			t.Fatalf("expected a wait of %s: %+v", wait, a)
		}
		// The right password is not tried inside the wait either.
		if a := tb.ask(t, adminLine(opAdminOpen, "password", testPassword)); a.Code != codeRateLimited {
			t.Fatalf("the right password inside the wait: %+v", a)
		}
		tb.boot.add(wait - time.Millisecond)
		if a := tb.ask(t, bad); a.Code != codeRateLimited || a.RetryAfterS != 1 {
			t.Fatalf("one millisecond early: %+v", a)
		}
		tb.boot.add(time.Millisecond)
		wantCode(t, tb.ask(t, bad), codeWrongPassword, "")
	}
	// A new broker process keeps the state: it is on disk.
	o, _, j := testOptions(t, &fakeSys{})
	o.grantsDir, o.stateDir = tb.grants, tb.state
	o.boot = tb.boot.Now
	fresh := newBroker(o, testUID, &journal{w: j})
	if a := fresh.respond(Caller{UID: testUID}, []byte(adminLine(opAdminOpen, "password", testPassword))); !strings.Contains(string(a), `"rate_limited"`) {
		t.Fatalf("a new broker forgot the limiter: %s", a)
	}
	// The right password after the wait works and resets the count.
	tb.boot.add(time.Minute)
	tb.open(t)
	for i := 1; i <= 4; i++ {
		wantCode(t, tb.ask(t, bad), codeWrongPassword, "")
	}
	tb.open(t) // four wrong in a row after a success: still no wait
}

// BF-A5 (S8): no reboot or shutdown in the first 180 s after boot.
func TestPowerRefusedBeforeBootWindow(t *testing.T) {
	for _, op := range []string{opSystemReboot, opSystemPoweroff} {
		tb := newTestBroker(t, &fakeSys{})
		tb.storeGrant(t, testGrant, 24*time.Hour)
		tb.boot.set(bootWindow - time.Nanosecond)
		wantCode(t, tb.ask(t, power(op)), codeTooEarly, "")
		if len(tb.sys.callList()) != 0 || tb.status().PowerRequested {
			t.Fatal("a power operation before 180 s ran")
		}
		tb.boot.set(bootWindow)
		wantCode(t, tb.ask(t, power(op)), codeAccepted, "")
	}
	// Service operations have no such window.
	tb := newTestBroker(t, (&fakeSys{}).show(showOut(demo, "ActiveState", "inactive", "SubState", "dead"), showOut(demo)))
	tb.storeGrant(t, testGrant, 24*time.Hour)
	tb.boot.set(time.Second)
	wantCode(t, tb.ask(t, svc(opServiceStart, demo)), codeSuccess, "active")
}

// The verifier is an Argon2id PHC string with the parameters of S3; another
// string, also a valid one with other parameters, is not used.
func TestVerifierFormat(t *testing.T) {
	phc, err := productionKDF.hash(testRandom{}, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(phc, "$argon2id$v=19$m=19456,t=2,p=1$") || strings.Count(phc, "$") != 5 {
		t.Fatalf("not the PHC string of S3: %q", phc)
	}
	if ok, err := productionKDF.verify(phc, testPassword); !ok || err != nil {
		t.Fatalf("verify: %v %v", ok, err)
	}
	if ok, _ := productionKDF.verify(phc, testPassword+"x"); ok {
		t.Fatal("a wrong password verified")
	}
	if _, err := fastKDF.verify(phc, testPassword); err == nil {
		t.Fatal("a verifier with other parameters was used")
	}
	for _, bad := range []string{"", "x", phc + "$", phc[:len(phc)-1], strings.Replace(phc, "$argon2id$", "$argon2i$", 1), strings.Replace(phc, "p=1", "p=2", 1)} {
		if _, err := productionKDF.verify(bad, testPassword); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

type testRandom struct{}

func (testRandom) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(i*7 + 1)
	}
	return len(p), nil
}

// A verifier file that is not a plain file of mode 0600 or is too long is not
// used: the broker answers internal and tries no password.
func TestVerifierFileChecks(t *testing.T) {
	tb := enrolledBroker(t, &fakeSys{})
	path := filepath.Join(tb.state, verifierFile)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	wantCode(t, tb.ask(t, adminLine(opAdminOpen, "password", testPassword)), codeInternal, "")
	os.Remove(path)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	wantCode(t, tb.ask(t, adminLine(opAdminOpen, "password", testPassword)), codeInternal, "")
	wantCode(t, tb.ask(t, adminLine(opAdminEnroll, "password", testPassword)), codeInternal, "") // never enrolled over it
}

// No temporary file is left behind and the files have mode 0600.
func TestFilesAreWrittenAtomically(t *testing.T) {
	tb := enrolledBroker(t, &fakeSys{})
	tb.open(t)
	tb.ask(t, adminLine(opAdminOpen, "password", "wrong-fake-password"))
	for _, dir := range []string{tb.grants, tb.state} {
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			if strings.HasPrefix(e.Name(), tmpPrefix) {
				t.Errorf("left over: %s", e.Name())
			}
			if fi, _ := e.Info(); fi.Mode().Perm() != 0o600 {
				t.Errorf("%s has mode %v", e.Name(), fi.Mode().Perm())
			}
		}
	}
	// A temporary file of a broker that died is removed with the next grant.
	writeFile(t, filepath.Join(tb.grants, tmpPrefix+"dead"), "1\n", 0o600)
	tb.open(t)
	if es, _ := os.ReadDir(tb.grants); hasEntry(es, tmpPrefix+"dead") {
		t.Error("a stale temporary file stayed")
	}
}

// ---- the operations record (S10) -----------------------------------------------

func readRecord(t *testing.T, dir string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, recordFile))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func TestOperationsRecord(t *testing.T) {
	tb := enrolledBroker(t, (&fakeSys{}).show(showOut(demo, "ActiveState", "inactive", "SubState", "dead"), showOut(demo)))
	g := tb.open(t)
	tb.ask(t, svcWith(opServiceStart, demo, g))
	tb.ask(t, svcWith(opServiceStart, demo, strings.Repeat("e", 64)))
	tb.ask(t, adminLine(opAdminOpen, "password", "wrong-fake-password"))
	tb.ask(t, adminLine(opAdminClose, "grant", g))
	tb.respond(Caller{UID: testUID}, []byte(`{"v":1,"op":"status","correlation_id":"`+testCID+`"}`)) // not a changing operation
	tb.respond(Caller{UID: testUID}, []byte(`{"v":2}`))                                              // not a request
	tb.clock.add(summaryWindow)
	tb.respond(Caller{UID: testUID}, []byte(`{"v":2}`)) // the next request writes the due summary
	lines := readRecord(t, tb.state)
	want := []struct{ op, target, result, grant string }{
		{opAdminEnroll, "admin", "success", "-"},
		{opAdminOpen, "admin", "success", grantTag(g)},
		{opServiceStart, "service/" + demo, "success", grantTag(g)},
		{opAdminOpen, "admin", "wrong_password", "-"},
		// The summary: what was refused without a grant, and admin.close.
		{opServiceStart, "service", "admin_required", "-"},
		{opAdminClose, "admin", "success", "-"},
	}
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(want), strings.Join(lines, "\n"))
	}
	for i, w := range want {
		cid := testCID
		if i >= 4 {
			cid = "-"
		}
		for _, part := range []string{`"op":"` + w.op + `"`, `"target":"` + w.target + `"`, `"result":"` + w.result + `"`, `"grant":"` + w.grant + `"`, `"cid":"` + cid + `"`, `"time":"2026-01-02T03:04:05Z"`} {
			if !strings.Contains(lines[i], part) {
				t.Errorf("line %d lacks %s: %s", i, part, lines[i])
			}
		}
	}
	if fi, _ := os.Stat(filepath.Join(tb.state, recordFile)); fi.Mode().Perm() != 0o600 {
		t.Errorf("record mode %v", fi.Mode().Perm())
	}
}

func TestRecordRotation(t *testing.T) {
	o, _, j := testOptions(t, &fakeSys{})
	o.recordMax = 1024
	b := newBroker(o, testUID, &journal{w: j})
	for i := 0; i < 40; i++ {
		if err := b.rec.add(opAdminOpen, "admin", "-", codeSuccess, testCID, "-"); err != nil {
			t.Fatal(err)
		}
	}
	cur, _ := os.Stat(filepath.Join(o.stateDir, recordFile))
	prev, err := os.Stat(filepath.Join(o.stateDir, recordFile+".1"))
	if err != nil {
		t.Fatalf("no previous file: %v", err)
	}
	if cur.Size() > 1024 || prev.Size() > 1024 || cur.Size() == 0 || prev.Size() == 0 {
		t.Fatalf("sizes %d %d, want 1 to 1024 each", cur.Size(), prev.Size())
	}
	es, _ := os.ReadDir(o.stateDir)
	if len(es) != 2 {
		t.Fatalf("the state directory holds %d files, want the two of the record", len(es))
	}
	if productionOptions().recordMax != 256<<10 {
		t.Fatal("the production bound is not 256 KiB")
	}
}

// BF-A6: no password and no grant is in any answer, journal line or file, and
// the grants directory holds hashes only.
func TestNothingSecretIsKept(t *testing.T) {
	const fakeNew = "brand-new-fake-password"
	tb := enrolledBroker(t, (&fakeSys{}).show(showOut(demo, "ActiveState", "inactive", "SubState", "dead"), showOut(demo)))
	var answers []string
	say := func(line string) {
		answers = append(answers, string(tb.respond(Caller{UID: testUID}, []byte(line))))
	}
	say(adminLine(opAdminOpen, "password", "wrong-fake-password"))
	g := tb.open(t)
	say(svcWith(opServiceStart, demo, g))
	say(powerWith(opSystemReboot, g))
	say(adminLine(opAdminChange, "password", testPassword, "new_password", fakeNew))
	say(adminLine(opAdminOpen, "password", fakeNew))
	say(adminLine(opAdminOpen, "password", ""))                     // bad request
	say(adminLine(opAdminOpen, "password", testPassword, "x", "y")) // bad request
	secrets := []string{testPassword, fakeNew, "wrong-fake-password", g}
	check := func(where, text string) {
		for _, s := range secrets {
			if strings.Contains(text, s) {
				t.Errorf("%s holds a secret", where)
			}
		}
	}
	for i, a := range answers {
		if !strings.Contains(a, `"grant"`) { // only a successful admin.open answers a grant
			check("answer "+string(rune('0'+i)), a)
		}
	}
	check("journal", tb.journal.String())
	for _, dir := range []string{tb.grants, tb.state} {
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			check(e.Name(), e.Name()+"\n"+string(b))
		}
	}
	if !strings.Contains(tb.journal.String(), "op=admin.open") {
		t.Error("the journal has no line for admin.open")
	}
}

func TestAdminRequestsAreStrict(t *testing.T) {
	long := strings.Repeat("p", maxPassword+1)
	for name, line := range map[string]string{
		"open without password":    adminLine(opAdminOpen),
		"open with grant":          adminLine(opAdminOpen, "password", testPassword, "grant", testGrant),
		"close without grant":      adminLine(opAdminClose),
		"close with password":      adminLine(opAdminClose, "grant", testGrant, "password", testPassword),
		"close_all with grant":     adminLine(opAdminCloseAll, "grant", testGrant),
		"change without new":       adminLine(opAdminChange, "password", testPassword),
		"enroll with new_password": adminLine(opAdminEnroll, "password", testPassword, "new_password", testPassword),
		"password too long":        adminLine(opAdminOpen, "password", long),
		"empty password":           adminLine(opAdminEnroll, "password", ""),
		"null password":            `{"v":1,"op":"admin.open","correlation_id":"` + testCID + `","password":null}`,
		"number password":          `{"v":1,"op":"admin.open","correlation_id":"` + testCID + `","password":12}`,
		"upper case member":        `{"v":1,"op":"admin.open","correlation_id":"` + testCID + `","Password":"x"}`,
		"repeated member":          `{"v":1,"op":"admin.open","correlation_id":"` + testCID + `","password":"x","password":"y"}`,
		"close, short grant":       adminLine(opAdminClose, "grant", "abc"),
	} {
		tb := enrolledBroker(t, &fakeSys{})
		if a := tb.ask(t, line); a.Code != codeBadRequest {
			t.Errorf("%s: %+v", name, a)
		}
	}
	// The longest password of the service (128 code points of 4 bytes) fits in one request with two of them.
	two := strings.Repeat("\U0001F40B", 128)
	line := adminLine(opAdminChange, "password", two, "new_password", two)
	if _, err := decodeRequest([]byte(line)); err != nil {
		t.Fatalf("two longest passwords: %v", err)
	}
}

// Without the user the broker has no verifier and no grants to read: an unreadable
// directory is internal, never a pass.
func TestUnreadableGrantsDirectoryRefuses(t *testing.T) {
	tb := newTestBroker(t, &fakeSys{})
	tb.admin.grantsDir = filepath.Join(tb.grants, "missing")
	wantCode(t, tb.ask(t, svc(opServiceStart, demo)), codeAdminRequired, "")
	tb.admin.boot = func() (time.Duration, error) { return 0, os.ErrInvalid }
	wantCode(t, tb.ask(t, svc(opServiceStart, demo)), codeInternal, "")
}
