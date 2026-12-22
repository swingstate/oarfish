package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Throwaway values only. No fixture holds a value of a real device.
const (
	testUID = 4100
	testCID = "0123456789abcdef"

	// testGrant is a grant that newTestBroker has stored as live (the boot
	// clock reads one hour). Not a real secret.
	testGrant = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	// testPassword is a visibly fake password for the verifier tests.
	testPassword = "fake-test-password-1"
)

// fastKDF keeps the tests quick; one test uses productionKDF for the form.
var fastKDF = kdfParams{memKiB: 8, iters: 1, threads: 1}

// bootClock is the fake CLOCK_BOOTTIME.
type bootClock struct {
	mu sync.Mutex
	d  time.Duration
}

func (c *bootClock) Now() (time.Duration, error) { c.mu.Lock(); defer c.mu.Unlock(); return c.d, nil }
func (c *bootClock) add(d time.Duration)         { c.mu.Lock(); c.d += d; c.mu.Unlock() }
func (c *bootClock) set(d time.Duration)         { c.mu.Lock(); c.d = d; c.mu.Unlock() }

// ---- show fixtures -----------------------------------------------------------

// fixtureOrder is the order of the show fixtures: systemctl prints the
// service properties before the unit properties, not in the order of
// --property= (ADR 0011 A2 S7).
var fixtureOrder = []string{
	"Type", "Result", "MainPID", "ExecMainStartTimestampMonotonic",
	"Id", "Names", "LoadState", "ActiveState", "SubState", "UnitFileState",
	"RefuseManualStart", "RefuseManualStop", "Transient",
}

// showOut returns a show output for name with the given overrides. A value
// "<omit>" leaves the key out.
func showOut(name string, kv ...string) string {
	v := map[string]string{
		"Type": "exec", "Result": "success", "MainPID": "4242", "ExecMainStartTimestampMonotonic": "1000000",
		"Id": name, "Names": sdQuote(name), "LoadState": "loaded", "ActiveState": "active", "SubState": "running",
		"UnitFileState": "enabled", "RefuseManualStart": "no", "RefuseManualStop": "no", "Transient": "no",
	}
	for i := 0; i+1 < len(kv); i += 2 {
		v[kv[i]] = kv[i+1]
	}
	var b strings.Builder
	for _, k := range fixtureOrder {
		if v[k] == "<omit>" {
			continue
		}
		b.WriteString(k + "=" + v[k] + "\n")
	}
	return b.String()
}

// notFoundOut is what show answers, with exit code 0, for a name systemd does
// not know (A2 S7).
// sdQuote is shell_maybe_quote(s, 0) of systemd 257 for printable ASCII, the
// way systemctl show prints each entry of Names (ADR 0011 A8), written from
// the systemd source and independent of splitNames: unchanged unless s holds
// white space or one of "\`$*?['()<>|&;!, else in double quotes with a
// backslash before each of "\`$.
func sdQuote(s string) string {
	if !strings.ContainsAny(s, " \t\n\r\"\\`$*?['()<>|&;!") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		if strings.IndexByte("\"\\`$", s[i]) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	b.WriteByte('"')
	return b.String()
}

// sdNames is the value of Names for these entries, as systemctl show prints it.
func sdNames(names ...string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = sdQuote(n)
	}
	return strings.Join(q, " ")
}

func notFoundOut(name string) string {
	return showOut(name, "Type", "simple", "MainPID", "0", "ExecMainStartTimestampMonotonic", "0",
		"LoadState", "not-found", "ActiveState", "inactive", "SubState", "dead", "UnitFileState", "")
}

// ---- the Go-level fake systemctl ---------------------------------------------

// fakeSys stands in for runProgram. It records every argument list and
// answers show from a queue (the last entry repeats) and every job with job.
type fakeSys struct {
	mu    sync.Mutex
	calls [][]string
	times []time.Time
	shows []runResult
	job   runResult
	// during runs while a job (not show) call is in progress.
	during func()
}

func (f *fakeSys) run(path string, _ time.Duration, args []string) (runResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, slices.Clone(args))
	f.times = append(f.times, time.Now())
	if path != "/fake/systemctl" {
		f.mu.Unlock()
		panic("unexpected path " + path)
	}
	if args[0] == verbShow {
		if len(f.shows) == 0 {
			f.mu.Unlock()
			return runResult{Exit: 1}, nil
		}
		r := f.shows[0]
		if len(f.shows) > 1 {
			f.shows = f.shows[1:]
		}
		f.mu.Unlock()
		return r, nil
	}
	during, job := f.during, f.job
	f.mu.Unlock()
	if during != nil {
		during()
	}
	return job, nil
}

func (f *fakeSys) show(outs ...string) *fakeSys {
	for _, o := range outs {
		f.shows = append(f.shows, runResult{Out: []byte(o)})
	}
	return f
}

func (f *fakeSys) callList() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// verbs returns the first argument of every call.
func (f *fakeSys) verbs() []string {
	var v []string
	for _, c := range f.callList() {
		v = append(v, c[0])
	}
	return v
}

// ---- a broker under test -------------------------------------------------------

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type testBroker struct {
	*broker
	sys     *fakeSys
	clock   *clock
	boot    *bootClock
	journal *syncBuffer
	dir     string // the fake root's update directory
	grants  string // the fake grants directory
	state   string // the fake /var/lib/oarfish-broker
}

func testOptions(t *testing.T, sys *fakeSys) (options, *clock, *syncBuffer) {
	t.Helper()
	c := &clock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	j := &syncBuffer{}
	o := productionOptions()
	o.getenv = func(string) string { return "" }
	o.lookupUID = func(string) (uint32, error) { return testUID, nil }
	o.peerUID = func(net.Conn) (uint32, error) { return testUID, nil }
	o.journal = j
	o.now = c.Now
	o.systemctlPath = "/fake/systemctl"
	o.systemdRunPath = "/fake/systemd-run"
	o.hostnameFile = filepath.Join(t.TempDir(), "hostname")
	o.lookupGID = func(string) (uint32, error) { return uint32(os.Getgid()), nil }
	o.rootUID, o.rootGID = uint32(os.Getuid()), uint32(os.Getgid()) // the test user stands in for root
	o.probeWait = 2 * time.Second
	o.controlWait = 2 * time.Second
	o.pollEvery = 2 * time.Millisecond
	o.runner = sys.run
	o.updateDir = filepath.Join(t.TempDir(), "var-lib-oarfish-update") // absent: no helper
	// The vendor's program is there and Oarfish's source file is not: a test
	// of a removal or an installation changes that.
	o.vendorPrograms = []string{filepath.Join(t.TempDir(), "tailscale")}
	writeFile(t, o.vendorPrograms[0], "", 0o755)
	o.ownSourcePath = filepath.Join(t.TempDir(), "oarfish-tailscale.list")
	o.verifyDelay = 20 * time.Millisecond
	o.idle = 200 * time.Millisecond
	o.grantsDir = filepath.Join(t.TempDir(), "grants")
	if err := os.Mkdir(o.grantsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	o.stateDir = t.TempDir()
	bc := &bootClock{d: time.Hour}
	o.boot = bc.Now
	o.kdf = fastKDF
	o.release = nil
	o.openMax = 1000 // tests of other rules make more attempts; open_window_test.go uses the real limit
	// The plugin system: the switch is absent, the platform is a Raspberry
	// Pi OS of arm64, and the private state folder is a temporary one.
	o.noPluginsPath = filepath.Join(t.TempDir(), "no-plugins")
	o.platform = func() platformFacts { return platformFacts{Arch: "arm64", ID: "debian"} }
	o.privateStateDir = t.TempDir()
	storeGrantFile(t, o.grantsDir, testGrant, time.Hour+grantLifetime)
	testBoot = bc
	return o, c, j
}

// storeGrantFile writes a grant file by hand: the deadline is a boot time.
func storeGrantFile(t *testing.T, dir, grant string, deadline time.Duration) {
	t.Helper()
	writeFile(t, filepath.Join(dir, grantName(grant)), strconv.FormatInt(seconds(deadline), 10)+"\n", 0o600)
}

// testBoot is the boot clock of the broker the last testOptions call made.
var testBoot *bootClock

func newTestBroker(t *testing.T, sys *fakeSys) *testBroker {
	t.Helper()
	o, c, j := testOptions(t, sys)
	tb := &testBroker{broker: newBroker(o, testUID, &journal{w: j}), sys: sys, clock: c, boot: testBoot, journal: j,
		dir: o.updateDir, grants: o.grantsDir, state: o.stateDir}
	return tb
}

func (tb *testBroker) storeGrant(t *testing.T, grant string, deadline time.Duration) {
	t.Helper()
	storeGrantFile(t, tb.grants, grant, deadline)
}

// ask sends one request line as the core caller and decodes the answer.
func (tb *testBroker) ask(t *testing.T, line string) answer {
	t.Helper()
	out := tb.respond(Caller{UID: testUID}, []byte(line))
	return decodeAnswer(t, out)
}

func decodeAnswer(t *testing.T, out []byte) answer {
	t.Helper()
	if !bytes.HasSuffix(out, []byte("\n")) || bytes.Count(out, []byte("\n")) != 1 {
		t.Fatalf("answer is not one line: %q", out)
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.DisallowUnknownFields()
	var a answer
	if err := dec.Decode(&a); err != nil {
		t.Fatalf("answer %q: %v", out, err)
	}
	if a.V != 1 {
		t.Fatalf("answer v = %d", a.V)
	}
	return a
}

func svc(op, unit string) string {
	return svcWith(op, unit, testGrant)
}

func svcWith(op, unit, grant string) string {
	return `{"v":1,"op":"` + op + `","unit":` + jsonString(unit) + `,"correlation_id":"` + testCID + `","grant":"` + grant + `"}`
}

func power(op string) string {
	return powerWith(op, testGrant)
}

func powerWith(op, grant string) string {
	return `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `","grant":"` + grant + `"}`
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// writeFile writes a test file, failing the test on error.
func writeFile(t *testing.T, path, data string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}

// shortDir is a directory whose path is short enough for a Unix socket.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "ob")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}
