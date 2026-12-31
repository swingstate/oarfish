package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---- the rig: a broker with a fake systemd-run and a fake systemctl --------------

const (
	probeLine   = `{"v":1,"op":"worker.probe","correlation_id":"` + testCID + `"}`
	probeUnit   = "oarfish-op-hostread.service"
	goodResultF = `{"v":1,"correlation_id":"` + testCID + `","op":"worker.probe","class":"hostread","code":"success","catalogue_version":39,"worker_version":"worker-34"}` + "\n"
)

type rig struct {
	*testBroker

	mu      sync.Mutex
	runs    [][]string      // every systemd-run call
	calls   [][]string      // every other call (systemctl)
	active  map[string]bool // unit -> ActiveState is active
	runExit int
	stopOK  bool // systemctl stop succeeds and makes the unit inactive (G8.2)
	// onRun plays the worker: it runs inside the systemd-run call.
	onRun func(r *rig)
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{testBroker: newTestBroker(t, &fakeSys{}), active: map[string]bool{}}
	r.o.runner = r.run
	r.onRun = func(r *rig) { r.putResult(t, testCID, goodResultF) }
	return r
}

func (r *rig) run(path string, _ time.Duration, args []string) (runResult, error) {
	r.mu.Lock()
	switch path {
	case "/fake/systemd-run":
		r.runs = append(r.runs, slices.Clone(args))
		exit, on := r.runExit, r.onRun
		r.mu.Unlock()
		if exit != 0 {
			return runResult{Exit: exit}, nil
		}
		if on != nil {
			on(r)
		}
		return runResult{}, nil
	case "/fake/systemctl":
		defer r.mu.Unlock()
		r.calls = append(r.calls, slices.Clone(args))
		if args[0] == verbStop && r.stopOK {
			r.active[args[len(args)-1]] = false
			return runResult{}, nil
		}
		if args[0] != verbShow {
			return runResult{Exit: 1}, nil
		}
		unit := args[4]
		state := "inactive"
		if r.active[unit] {
			state = "active"
		}
		return runResult{Out: []byte(showOut(unit, "ActiveState", state))}, nil
	}
	r.mu.Unlock()
	panic("unexpected path " + path)
}

func (r *rig) setActive(unit string, on bool) { r.mu.Lock(); r.active[unit] = on; r.mu.Unlock() }
func (r *rig) runList() [][]string            { r.mu.Lock(); defer r.mu.Unlock(); return slices.Clone(r.runs) }

// putResult writes a result file as the worker would.
func (r *rig) putResult(t *testing.T, cid, body string) {
	t.Helper()
	if err := os.MkdirAll(r.resultsDir(), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(r.resultsDir(), cid+".json"), body, 0o640)
}

// records returns the lines of the operations record.
func (r *rig) records(t *testing.T) []recordLine {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.state, recordFile))
	if err != nil {
		return nil
	}
	var out []recordLine
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var rl recordLine
		if err := json.Unmarshal([]byte(l), &rl); err != nil {
			t.Fatalf("record line %q: %v", l, err)
		}
		out = append(out, rl)
	}
	return out
}

// ---- worker.probe end to end -----------------------------------------------------

func TestProbeEndToEnd(t *testing.T) {
	r := newRig(t)
	a := r.ask(t, probeLine)
	if a.Code != codeSuccess || a.Class != "hostread" || a.CatalogueVersion != catalogueVersion || a.WorkerVersion != "worker-34" {
		t.Fatalf("answer %+v", a)
	}
	runs := r.runList()
	if len(runs) != 1 || !slices.Equal(runs[0], workerArgv(workerTable[1])) {
		t.Fatalf("systemd-run calls: %q", runs)
	}
	// The request file: root-only mode, in a folder of mode 0700, the typed form.
	req, err := os.ReadFile(filepath.Join(r.requestsDir(), testCID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(req) != `{"v":1,"op":"worker.probe","class":"hostread","correlation_id":"`+testCID+`"}`+"\n" {
		t.Errorf("request %q", req)
	}
	// The record: a start line and an end line, nothing of the request body or the output.
	rec := r.records(t)
	if len(rec) != 2 || rec[0].Op != opWorkerProbe || rec[0].Target != "worker/hostread" || rec[0].Result != "started" ||
		rec[1].Result != "success" || rec[0].CID != testCID || rec[1].CID != testCID || rec[1].Grant != "-" {
		t.Fatalf("record %+v", rec)
	}
	raw, _ := os.ReadFile(filepath.Join(r.state, recordFile))
	if strings.Contains(string(raw), "worker-34") || strings.Contains(string(raw), "catalogue_version") {
		t.Error("the record holds the worker's output")
	}
	// No systemctl call stops or touches the worker.
	for _, c := range r.calls {
		if c[0] != verbShow {
			t.Errorf("systemctl %v", c)
		}
	}
	if !strings.Contains(r.journal.String(), "op=worker.probe unit=- cid="+testCID+" result=success") {
		t.Errorf("journal %q", r.journal.String())
	}
}

func TestProbeNeedsNoGrantAndTakesNoMember(t *testing.T) {
	r := newRig(t)
	for _, line := range []string{
		`{"v":1,"op":"worker.probe","unit":"a.service","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"worker.probe","grant":"` + testGrant + `","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"worker.probe","class":"packages","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"worker.probe","args":[],"correlation_id":"` + testCID + `"}`,
		`{"v":2,"op":"worker.probe","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"worker.probe"}`,
	} {
		if a := r.ask(t, line); a.Code != codeBadRequest {
			t.Errorf("%s: %+v", line, a)
		}
	}
	if len(r.runList()) != 0 {
		t.Error("something started")
	}
}

func TestUnknownOperation(t *testing.T) {
	r := newRig(t)
	for _, op := range []string{"os.update", "worker.probe_all", "system.halt", "a.b"} {
		line := `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `"}`
		if _, err := decodeRequest([]byte(line)); err != errUnknownOp {
			t.Errorf("%s: %v", op, err)
		}
		if a := r.ask(t, line); a.Code != codeOperationUnknown {
			t.Errorf("%s: %+v", op, a)
		}
	}
	// Not of the form of a name, or with a member: bad_request, as before.
	for _, line := range []string{
		`{"v":1,"op":"OS.update","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"os update","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"os.update.x","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"os.update","correlation_id":"ZZZ"}`,
		`{"v":1,"op":"os.update","unit":"a.service","correlation_id":"` + testCID + `"}`,
	} {
		if a := r.ask(t, line); a.Code != codeBadRequest {
			t.Errorf("%s: %+v", line, a)
		}
	}
	// The name is not journaled.
	if strings.Contains(r.journal.String(), "os.update") {
		t.Error("the unknown name reached the journal")
	}
	if len(r.runList()) != 0 || len(r.records(t)) != 0 {
		t.Error("an unknown operation started or recorded something")
	}
}

func TestStatusNamesTheOperations(t *testing.T) {
	r := newRig(t)
	s := r.status()
	if s.CatalogueVersion != catalogueVersion || !slices.Equal(s.Operations, catalogueNames()) || s.Operations[0] != opWorkerProbe ||
		!slices.Contains(s.Operations, opHostProbe) || !slices.Contains(s.Operations, opPluginRun) || s.PluginsDisabled {
		t.Fatalf("status %+v", s)
	}
}

// ---- the class table and the argument vector ---------------------------------------

func TestClassTable(t *testing.T) {
	for _, c := range []string{"packages", "hostread", "netread", "tailscale", "files", "files-transfer"} {
		if _, ok := lookupClass(c); !ok {
			t.Errorf("class %s missing", c)
		}
	}
	for _, c := range []string{"", "file", "Packages", "packages ", "hostread/../x", "Tailscale", "images"} {
		if _, ok := lookupClass(c); ok {
			t.Errorf("class %q accepted", c)
		}
	}
	if len(workerTable) != len(workerClasses) {
		t.Error("the table and the list of classes differ")
	}
	// Every operation of the catalogue names a class of the table, or the
	// broker itself (G8.2: the plugin operations and host.ledger).
	for _, o := range catalogue {
		if _, ok := lookupClass(o.Class); !ok && o.Class != classBroker {
			t.Errorf("%s: class %q", o.Name, o.Class)
		}
	}
}

func TestOnlyTheFixedVectorsStart(t *testing.T) {
	r := newRig(t)
	if _, err := r.systemdRun(workerClass{name: "containers", runtimeMax: "60", families: "AF_UNIX"}); err != errShape {
		t.Errorf("an unknown class started: %v", err)
	}
	for _, c := range workerTable {
		if c.name == classStorage {
			if allowedWorkerShape(workerArgv(c)) {
				t.Error("storage started without a chosen device")
			}
			c.devices = []string{"/dev/sda rw"}
		}
		v := workerArgv(c)
		if !allowedWorkerShape(v) {
			t.Errorf("%s: its own vector is not allowed", c.name)
		}
		// One changed, added or removed argument is refused.
		for i := range v {
			w := slices.Clone(v)
			w[i] += "x"
			if allowedWorkerShape(w) {
				t.Errorf("%s: argument %d changed was accepted", c.name, i)
			}
			if allowedWorkerShape(slices.Delete(slices.Clone(v), i, i+1)) {
				t.Errorf("%s: argument %d removed was accepted", c.name, i)
			}
		}
		if allowedWorkerShape(append(slices.Clone(v), "x")) {
			t.Errorf("%s: an added argument was accepted", c.name)
		}
		// The whole vector is the same for every request: it holds no correlation id.
		if strings.Contains(strings.Join(v, " "), testCID) {
			t.Errorf("%s: the vector holds a request value", c.name)
		}
	}
	// A vector of one class is not accepted for another unit name.
	v := workerArgv(workerTable[0])
	v[0] = "--unit=oarfish-op-hostread.service"
	if allowedWorkerShape(v) {
		t.Error("a mixed vector was accepted")
	}
}

// The vectors of the code are the vectors of ADR 0014 A4: one fenced block per
// class, one argument per line.
func TestWorkerArgvMatchesTheADR(t *testing.T) {
	doc := readRepo(t, "docs/adr/0014-privileged-system-service.md")
	for _, c := range workerTable {
		_, rest, ok := strings.Cut(doc, "```worker-argv "+c.name+"\n")
		if !ok {
			t.Fatalf("no block for %s in the ADR", c.name)
		}
		block, _, _ := strings.Cut(rest, "```")
		want := strings.Split(strings.TrimRight(block, "\n"), "\n")
		got := workerArgv(c)
		if !slices.Equal(want, got) {
			t.Errorf("class %s\nADR:  %q\ncode: %q", c.name, want, got)
		}
	}
	if !regexp.MustCompile("(?m)^" + regexp.QuoteMeta(systemdRunPath) + "$").MatchString(doc) {
		t.Error("the ADR does not name " + systemdRunPath)
	}
}

// ---- one worker per class ---------------------------------------------------------

func TestSecondStartIsBusyByTheUnit(t *testing.T) {
	r := newRig(t)
	r.setActive(probeUnit, true) // a worker of another broker life is running
	if a := r.ask(t, probeLine); a.Code != codeBusy {
		t.Fatalf("answer %+v", a)
	}
	if len(r.runList()) != 0 {
		t.Error("a second worker started")
	}
	if _, err := os.Stat(filepath.Join(r.requestsDir(), testCID+".json")); err == nil {
		t.Error("a request was written for a refused start")
	}
	if rec := r.records(t); len(rec) != 1 || rec[0].Result != "busy" {
		t.Errorf("record %+v", rec)
	}
}

func TestSecondStartIsBusyInTheProcess(t *testing.T) {
	r := newRig(t)
	in := make(chan struct{})
	release := make(chan struct{})
	r.onRun = func(r *rig) { close(in); <-release; r.putResult(t, testCID, goodResultF) }
	done := make(chan answer)
	go func() { done <- r.ask(t, probeLine) }()
	<-in
	second := `{"v":1,"op":"worker.probe","correlation_id":"fedcba9876543210"}`
	if a := r.ask(t, second); a.Code != codeBusy {
		t.Errorf("second start: %+v", a)
	}
	close(release)
	if a := <-done; a.Code != codeSuccess {
		t.Errorf("first: %+v", a)
	}
	if n := len(r.runList()); n != 1 {
		t.Errorf("%d workers started", n)
	}
	// The slot is free again.
	r.onRun = func(r *rig) {
		r.putResult(t, "fedcba9876543210", strings.ReplaceAll(goodResultF, testCID, "fedcba9876543210"))
	}
	if a := r.ask(t, second); a.Code != codeSuccess {
		t.Errorf("after the end: %+v", a)
	}
}

func TestStartFailureIsInternalAndLeavesNoRequest(t *testing.T) {
	r := newRig(t)
	r.runExit = 1
	if a := r.ask(t, probeLine); a.Code != codeInternal {
		t.Fatalf("answer %+v", a)
	}
	if _, err := os.Stat(filepath.Join(r.requestsDir(), testCID+".json")); err == nil {
		t.Error("the request stays after a failed start")
	}
	r.o.runner = func(string, time.Duration, []string) (runResult, error) { return runResult{}, os.ErrNotExist }
	if a := r.ask(t, strings.ReplaceAll(probeLine, testCID, "fedcba9876543210")); a.Code != codeInternal {
		t.Fatalf("not startable: %+v", a)
	}
}

// ---- the files ----------------------------------------------------------------------

func TestRequestFileModeAndAtomicWrite(t *testing.T) {
	r := newRig(t)
	if err := r.ensureWorkerDirs(); err != nil {
		t.Fatal(err)
	}
	if err := r.writeRequest(workerRequest{Op: opWorkerProbe, Class: classHostRead, CorrelationID: testCID}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(r.requestsDir(), testCID+".json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("request: %v %v", fi, err)
	}
	if fi, _ := os.Stat(r.requestsDir()); fi.Mode()&(os.ModePerm|os.ModeSetgid) != 0o700 {
		t.Errorf("requests folder mode %v", fi.Mode())
	}
	if fi, _ := os.Stat(r.resultsDir()); fi.Mode()&(os.ModePerm|os.ModeSetgid) != 0o750|os.ModeSetgid {
		t.Errorf("results folder mode %v", fi.Mode())
	}
	// No temporary file is left, and a second write with the same id is refused.
	ents, _ := os.ReadDir(r.requestsDir())
	if len(ents) != 1 || ents[0].Name() != testCID+".json" {
		t.Errorf("folder %v", ents)
	}
	if err := r.writeRequest(workerRequest{Op: opWorkerProbe, Class: classHostRead, CorrelationID: testCID}); err != errExists {
		t.Errorf("second write: %v", err)
	}
	// A stale temporary file of the same id (a crash in the middle) blocks nothing
	// forever: the write fails, no half request is ever named <cid>.json.
	other := "fedcba9876543210"
	writeFile(t, filepath.Join(r.requestsDir(), "."+other+".tmp"), "x", 0o600)
	if err := r.writeRequest(workerRequest{Op: opWorkerProbe, Class: classHostRead, CorrelationID: other}); err == nil {
		t.Error("write over a temporary file")
	}
	if exists(filepath.Join(r.requestsDir(), other+".json")) {
		t.Error("a request appeared without a complete write")
	}
	// A used correlation id also covers its result.
	third := "00000000000000aa"
	r.putResult(t, third, "{}")
	if err := r.writeRequest(workerRequest{Op: opWorkerProbe, Class: classHostRead, CorrelationID: third}); err != errExists {
		t.Errorf("an id with a result: %v", err)
	}
}

func TestDuplicateCorrelationIDIsBadRequest(t *testing.T) {
	r := newRig(t)
	if a := r.ask(t, probeLine); a.Code != codeSuccess {
		t.Fatal(a)
	}
	if a := r.ask(t, probeLine); a.Code != codeBadRequest {
		t.Errorf("second use: %+v", a)
	}
	if n := len(r.runList()); n != 1 {
		t.Errorf("%d starts", n)
	}
}

func TestFolderModesAreChecked(t *testing.T) {
	for name, mutate := range map[string]func(r *rig){
		"results without setgid":  func(r *rig) { os.Chmod(r.resultsDir(), 0o750) },
		"results world readable":  func(r *rig) { os.Chmod(r.resultsDir(), 0o755|os.ModeSetgid) },
		"requests group readable": func(r *rig) { os.Chmod(r.requestsDir(), 0o750) },
		"requests a file":         func(r *rig) { os.Remove(r.requestsDir()); os.WriteFile(r.requestsDir(), []byte("x"), 0o600) },
	} {
		r := newRig(t)
		if err := r.ensureWorkerDirs(); err != nil {
			t.Fatal(err)
		}
		mutate(r)
		if a := r.ask(t, probeLine); a.Code != codeInternal {
			t.Errorf("%s: %+v", name, a)
		}
		if len(r.runList()) != 0 {
			t.Errorf("%s: a worker started", name)
		}
	}
	// A group that is not the service user's is refused too.
	r := newRig(t)
	r.o.lookupGID = func(string) (uint32, error) { return uint32(os.Getgid()) + 1, nil }
	if err := r.ensureWorkerDirs(); err == nil {
		t.Error("a folder of another group was accepted")
	}
	r2 := newRig(t)
	r2.o.lookupGID = func(string) (uint32, error) { return 0, os.ErrNotExist }
	if a := r2.ask(t, probeLine); a.Code != codeInternal {
		t.Errorf("no group: %+v", a)
	}
}

// ---- the result -----------------------------------------------------------------------

// The unit has ended and left no file: ended_without_result, never success.
func TestMissingResultIsEndedWithoutResult(t *testing.T) {
	r := newRig(t)
	r.onRun = func(r *rig) {} // the worker writes nothing; the unit is inactive
	a := r.ask(t, probeLine)
	if a.Code != codeEndedWithoutResult || a.Class != "" || a.CatalogueVersion != 0 {
		t.Fatalf("answer %+v", a)
	}
	rec := r.records(t)
	if len(rec) != 2 || rec[0].Result != "started" || rec[1].Result != string(codeEndedWithoutResult) {
		t.Errorf("record %+v", rec)
	}
}

func TestRunningWorkerWithoutResultTimesOut(t *testing.T) {
	r := newRig(t)
	r.o.probeWait = 60 * time.Millisecond
	r.onRun = func(r *rig) { r.setActive(probeUnit, true) } // still running, no file
	if a := r.ask(t, probeLine); a.Code != codeTimeout {
		t.Fatalf("answer %+v", a)
	}
	// The broker did not stop the worker.
	for _, c := range r.calls {
		if c[0] != verbShow {
			t.Errorf("systemctl %v", c)
		}
	}
}

func TestResultIsReadWhenTheUnitEndedAfterWriting(t *testing.T) {
	r := newRig(t)
	r.onRun = func(r *rig) { r.putResult(t, testCID, goodResultF); r.setActive(probeUnit, false) }
	if a := r.ask(t, probeLine); a.Code != codeSuccess {
		t.Fatalf("answer %+v", a)
	}
}

func TestBadResultsAreRefused(t *testing.T) {
	good := goodResultF
	big := strings.Replace(good, `"worker-34"`, `"worker-34"`+strings.Repeat(" ", maxFileBytes), 1)
	for name, body := range map[string]string{
		"oversize":             big,
		"empty":                "",
		"not json":             "success\n",
		"array":                "[]\n",
		"unknown member":       strings.Replace(good, `"v":1,`, `"v":1,"x":1,`, 1),
		"duplicate member":     strings.Replace(good, `"v":1,`, `"v":1,"v":1,`, 1),
		"member in other case": strings.Replace(good, `"code"`, `"Code"`, 1),
		"missing member":       strings.Replace(good, `,"worker_version":"worker-34"`, ``, 1),
		"null member":          strings.Replace(good, `"success"`, `null`, 1),
		"trailing data":        good + "{}",
		"wrong v":              strings.Replace(good, `"v":1`, `"v":2`, 1),
		"v as string":          strings.Replace(good, `"v":1`, `"v":"1"`, 1),
		"other cid":            strings.Replace(good, testCID, "fedcba9876543210", 1),
		"other op":             strings.Replace(good, `"worker.probe"`, `"os.plan"`, 1),
		"other class":          strings.Replace(good, `"hostread"`, `"netread"`, 1),
		"unknown code":         strings.Replace(good, `"success"`, `"ok"`, 1),
		"catalogue as string":  strings.Replace(good, `"catalogue_version":39`, `"catalogue_version":"3"`, 1),
		"catalogue zero":       strings.Replace(good, `"catalogue_version":39`, `"catalogue_version":0`, 1),
		"catalogue float":      strings.Replace(good, `"catalogue_version":39`, `"catalogue_version":1.5`, 1),
		"version with space":   strings.Replace(good, `"worker-34"`, `"worker 2"`, 1),
		"version too long":     strings.Replace(good, `"worker-34"`, `"worker-34-aaaaaaaaaaaaaaaa"`, 1),
	} {
		r := newRig(t)
		r.onRun = func(r *rig) { r.putResult(t, testCID, body) }
		a := r.ask(t, probeLine)
		if a.Code != codeResultInvalid || a.Class != "" || a.WorkerVersion != "" {
			t.Errorf("%s: %+v", name, a)
		}
	}
	// A link or a folder in place of the file is refused as well.
	r := newRig(t)
	r.onRun = func(r *rig) {
		os.MkdirAll(r.resultsDir(), 0o750)
		target := filepath.Join(t.TempDir(), "t")
		writeFile(t, target, goodResultF, 0o600)
		if err := os.Symlink(target, filepath.Join(r.resultsDir(), testCID+".json")); err != nil {
			t.Fatal(err)
		}
	}
	if a := r.ask(t, probeLine); a.Code != codeResultInvalid {
		t.Errorf("link: %+v", a)
	}
}

// A result that the worker itself calls failed is job_failed, with nothing of
// its content.
func TestWorkerFailedResult(t *testing.T) {
	r := newRig(t)
	r.onRun = func(r *rig) { r.putResult(t, testCID, strings.Replace(goodResultF, `"success"`, `"failed"`, 1)) }
	if a := r.ask(t, probeLine); a.Code != codeJobFailed || a.Class != "" {
		t.Fatalf("answer %+v", a)
	}
}

// ---- retention ------------------------------------------------------------------------

func TestRetention(t *testing.T) {
	r := newRig(t)
	if err := r.ensureWorkerDirs(); err != nil {
		t.Fatal(err)
	}
	now := r.clock.Now()
	for _, dir := range []string{r.requestsDir(), r.resultsDir()} {
		// 40 entries from 1 minute to 40 minutes old, two older than a day, one foreign file.
		for i := 1; i <= 40; i++ {
			p := filepath.Join(dir, strings.Repeat("0", 14)+string("0123456789abcdef"[i/16])+string("0123456789abcdef"[i%16])+".json")
			writeFile(t, p, "{}", 0o600)
			os.Chtimes(p, now, now.Add(-time.Duration(i)*time.Minute))
		}
		for _, n := range []string{"aaaaaaaaaaaaaaa1", "aaaaaaaaaaaaaaa2"} {
			p := filepath.Join(dir, n+".json")
			writeFile(t, p, "{}", 0o600)
			os.Chtimes(p, now, now.Add(-retainAge-time.Minute))
		}
		old := filepath.Join(dir, ".bbbbbbbbbbbbbbbb.tmp")
		writeFile(t, old, "x", 0o600)
		os.Chtimes(old, now, now.Add(-retainAge-time.Hour))
		foreign := filepath.Join(dir, "README")
		writeFile(t, foreign, "x", 0o600)
		os.Chtimes(foreign, now, now.Add(-100*retainAge))
	}
	r.pruneFiles()
	for _, dir := range []string{r.requestsDir(), r.resultsDir()} {
		ents, _ := os.ReadDir(dir)
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		if len(names) != retainCount+1 || !slices.Contains(names, "README") {
			t.Fatalf("%s: %d entries left: %v", filepath.Base(dir), len(names), names)
		}
		// The newest ones stay, the oldest of the 40 and the aged ones go.
		if !slices.Contains(names, "0000000000000001.json") && !slices.Contains(names, strings.Repeat("0", 14)+"01.json") {
			t.Errorf("%s: the newest entry went", filepath.Base(dir))
		}
		for _, gone := range []string{"aaaaaaaaaaaaaaa1.json", "aaaaaaaaaaaaaaa2.json", ".bbbbbbbbbbbbbbbb.tmp", strings.Repeat("0", 14) + "28.json"} {
			if slices.Contains(names, gone) {
				t.Errorf("%s: %s stays", filepath.Base(dir), gone)
			}
		}
	}
	if retainCount != 32 || retainAge != 24*time.Hour {
		t.Error("the retention numbers of ADR 0014 A4 changed")
	}
}

// A start prunes before it writes, so the folders never grow beyond the limit plus one.
func TestStartPrunes(t *testing.T) {
	r := newRig(t)
	if err := r.ensureWorkerDirs(); err != nil {
		t.Fatal(err)
	}
	now := r.clock.Now()
	for i := 0; i < retainCount+8; i++ {
		p := filepath.Join(r.resultsDir(), strings.Repeat("1", 14)+string("0123456789abcdef"[i/16])+string("0123456789abcdef"[i%16])+".json")
		writeFile(t, p, "{}", 0o600)
		os.Chtimes(p, now, now.Add(-time.Duration(i+1)*time.Minute))
	}
	if a := r.ask(t, probeLine); a.Code != codeSuccess {
		t.Fatal(a)
	}
	ents, _ := os.ReadDir(r.resultsDir())
	if len(ents) > retainCount+1 {
		t.Errorf("%d results", len(ents))
	}
}

// ---- the catalogue --------------------------------------------------------------------

var updateCatalogue = flag.Bool("update-catalogue", false, "rewrite install/catalogue.json from the code")

const catalogueFileName = "install/catalogue.json"

// compareCatalogue is the check of the file against the code table.
func compareCatalogue(file []byte) error {
	if !bytes.Equal(file, catalogueJSON()) {
		return errCatalogueDiffers
	}
	return nil
}

var errCatalogueDiffers = os.ErrInvalid

func TestCatalogueFileEqualsCode(t *testing.T) {
	path := filepath.Join("..", "..", "..", catalogueFileName)
	if *updateCatalogue {
		if err := os.WriteFile(path, catalogueJSON(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := compareCatalogue(file); err != nil {
		t.Fatalf("%s differs from the code table; run: go test ./cmd/oarfish-broker -run TestCatalogueFileEqualsCode -update-catalogue", catalogueFileName)
	}
	// The form: version, and per operation name, version, class, risk, proof.
	var f struct {
		CatalogueVersion int `json:"catalogue_version"`
		Operations       []map[string]any
	}
	if err := json.Unmarshal(file, &f); err != nil {
		t.Fatal(err)
	}
	if f.CatalogueVersion != catalogueVersion || len(f.Operations) != len(catalogue) {
		t.Fatalf("catalogue.json %+v", f)
	}
	for _, o := range f.Operations {
		if len(o) != 5 {
			t.Errorf("operation members: %v", o)
		}
	}
}

// The comparison fails on a changed code table: the test of the test.
func TestCatalogueComparisonDetectsAChangedTable(t *testing.T) {
	file := catalogueJSON()
	if err := compareCatalogue(file); err != nil {
		t.Fatal(err)
	}
	saved := catalogue
	defer func() { catalogue = saved }()
	for name, mutate := range map[string]func(){
		"an operation added": func() {
			catalogue = append(slices.Clone(saved), catalogueOp{Name: "os.plan", Version: 1, Class: classHostRead, Risk: "L", Proof: "session"})
		},
		"a risk changed": func() {
			catalogue = []catalogueOp{{Name: opWorkerProbe, Version: 1, Class: classHostRead, Risk: "H", Proof: "session"}}
		},
		"a class changed": func() {
			catalogue = []catalogueOp{{Name: opWorkerProbe, Version: 1, Class: classNetRead, Risk: "L", Proof: "session"}}
		},
		"a version changed": func() {
			catalogue = []catalogueOp{{Name: opWorkerProbe, Version: 2, Class: classHostRead, Risk: "L", Proof: "session"}}
		},
		"an operation removed": func() { catalogue = nil },
	} {
		catalogue = saved
		mutate()
		if compareCatalogue(file) == nil {
			t.Errorf("%s: the file still equals the code", name)
		}
	}
}

// The worker program's constant is the broker's.
func TestWorkerCatalogueVersionIsTheBrokers(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "oarfish-worker", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*catalogueVersion\s*=\s*(\d+)$`).FindSubmatch(src)
	if m == nil || string(m[1]) != strconv.Itoa(catalogueVersion) {
		t.Fatalf("worker constant %q, broker %d", m, catalogueVersion)
	}
	if !regexp.MustCompile(`"worker.probe": +"hostread"`).Match(src) || !regexp.MustCompile(`"host.probe": +"hostread"`).Match(src) {
		t.Error("the worker's table does not carry worker.probe and host.probe in class hostread")
	}
}
