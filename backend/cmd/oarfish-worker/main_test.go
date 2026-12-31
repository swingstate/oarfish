package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testCID = "0123456789abcdef"

// rig makes a state directory like the broker's: requests 0700, results.
func rig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{requestsIn, resultsOut} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func putRequest(t *testing.T, dir, cid, body string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, requestsIn, cid+".json")
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func probeBody(cid, class string) string {
	return `{"v":1,"op":"worker.probe","class":"` + class + `","correlation_id":"` + cid + `"}` + "\n"
}

func runWorker(dir string, args ...string) (int, string) {
	var se bytes.Buffer
	code := run(args, dir, filepath.Join(dir, "no-marker"), productionVendor, packageHost{}, time.Now, &se)
	return code, se.String()
}

func TestProbeWritesTheResult(t *testing.T) {
	dir := rig(t)
	putRequest(t, dir, testCID, probeBody(testCID, "hostread"), 0o600)
	if code, _ := runWorker(dir, "hostread"); code != exitOK {
		t.Fatalf("exit %d", code)
	}
	got, err := os.ReadFile(filepath.Join(dir, resultsOut, testCID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	// The same line is the golden text of the broker's test (decodeResult).
	want := `{"v":1,"correlation_id":"` + testCID + `","op":"worker.probe","class":"hostread","code":"success","catalogue_version":` + strconv.Itoa(catalogueVersion) + `,"worker_version":"worker-34"}` + "\n"
	if string(got) != want {
		t.Fatalf("result %q, want %q", got, want)
	}
	ents, _ := os.ReadDir(filepath.Join(dir, resultsOut))
	if len(ents) != 1 {
		t.Errorf("the results folder holds %d entries, want 1 (no temporary file left)", len(ents))
	}
	if ents, _ := os.ReadDir(filepath.Join(dir, requestsIn)); len(ents) != 1 {
		t.Errorf("the worker changed the requests folder")
	}
}

func TestExitCodes(t *testing.T) {
	dir := rig(t)
	for _, c := range []struct {
		args []string
		want int
	}{
		{nil, exitUsage},
		{[]string{"hostread", "extra"}, exitUsage},
		{[]string{"images"}, exitUnknownClass},
		{[]string{"files"}, exitNoRequest},
		{[]string{""}, exitUnknownClass},
		{[]string{"HOSTREAD"}, exitUnknownClass},
		{[]string{"hostread"}, exitNoRequest}, // no request in the folder
		{[]string{"packages"}, exitNoRequest},
	} {
		if code, _ := runWorker(dir, c.args...); code != c.want {
			t.Errorf("%q: exit %d, want %d", c.args, code, c.want)
		}
	}
	if ents, _ := os.ReadDir(filepath.Join(dir, resultsOut)); len(ents) != 0 {
		t.Error("a failed run wrote a file")
	}
	if exitUnknownClass != 64 {
		t.Error("the exit code of an unknown class is fixed at 64")
	}
}

func TestRequestRules(t *testing.T) {
	bad := map[string]struct {
		body string
		mode os.FileMode
	}{
		"group readable": {probeBody(testCID, "hostread"), 0o640},
		"unknown member": {`{"v":1,"op":"worker.probe","class":"hostread","correlation_id":"` + testCID + `","x":1}`, 0o600},
		"wrong id":       {probeBody("fedcba9876543210", "hostread"), 0o600},
		"wrong version":  {`{"v":2,"op":"worker.probe","class":"hostread","correlation_id":"` + testCID + `"}`, 0o600},
		"trailing data":  {probeBody(testCID, "hostread") + "{}", 0o600},
		"not json":       {"x", 0o600},
		"too large":      {probeBody(testCID, "hostread") + strings.Repeat(" ", maxFileBytes), 0o600},
		"other class":    {probeBody(testCID, "netread"), 0o600},
		// The finding of the CI fuzz test (ADR 0015 A5): a member twice in
		// different case, and twice in the same case.
		"case-variant duplicate": {`{"v":1,"op":"worker.probe","class":"hostread","ClAss":"hostread","correlation_id":"` + testCID + `"}`, 0o600},
		"case variant":           {`{"v":1,"op":"worker.probe","Class":"hostread","correlation_id":"` + testCID + `"}`, 0o600},
		"exact duplicate":        {`{"v":1,"v":1,"op":"worker.probe","class":"hostread","correlation_id":"` + testCID + `"}`, 0o600},
		"null document":          {`null`, 0o600},
	}
	for name, c := range bad {
		dir := rig(t)
		putRequest(t, dir, testCID, c.body, c.mode)
		if code, _ := runWorker(dir, "hostread"); code != exitNoRequest {
			t.Errorf("%s: exit %d, want %d", name, code, exitNoRequest)
		}
		if ents, _ := os.ReadDir(filepath.Join(dir, resultsOut)); len(ents) != 0 {
			t.Errorf("%s: a result was written", name)
		}
	}
	// A link is not followed.
	dir := rig(t)
	target := filepath.Join(t.TempDir(), "x")
	os.WriteFile(target, []byte(probeBody(testCID, "hostread")), 0o600)
	if err := os.Symlink(target, filepath.Join(dir, requestsIn, testCID+".json")); err != nil {
		t.Fatal(err)
	}
	if code, _ := runWorker(dir, "hostread"); code != exitNoRequest {
		t.Errorf("link: exit %d", code)
	}
}

// An operation that the class does not carry writes no result.
func TestOperationOfAnotherClass(t *testing.T) {
	dir := rig(t)
	putRequest(t, dir, testCID, `{"v":1,"op":"worker.probe","class":"packages","correlation_id":"`+testCID+`"}`+"\n", 0o600)
	if code, _ := runWorker(dir, "packages"); code != exitWrongClass {
		t.Errorf("exit %d, want %d", code, exitWrongClass)
	}
	if ents, _ := os.ReadDir(filepath.Join(dir, resultsOut)); len(ents) != 0 {
		t.Error("a result was written")
	}
}

// Of several requests of the class without a result, the newest is served; one
// with a result is skipped; one result per correlation id.
func TestNewestRequestWithoutResult(t *testing.T) {
	dir := rig(t)
	older, newer, done := "1111111111111111", "2222222222222222", "3333333333333333"
	for _, c := range []string{older, newer, done} {
		putRequest(t, dir, c, probeBody(c, "hostread"), 0o600)
	}
	now := time.Now()
	os.Chtimes(filepath.Join(dir, requestsIn, older+".json"), now, now.Add(-2*time.Minute))
	os.Chtimes(filepath.Join(dir, requestsIn, newer+".json"), now, now.Add(-time.Minute))
	os.Chtimes(filepath.Join(dir, requestsIn, done+".json"), now, now) // the newest, but answered
	os.WriteFile(filepath.Join(dir, resultsOut, done+".json"), []byte("{}"), 0o600)
	if code, _ := runWorker(dir, "hostread"); code != exitOK {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, resultsOut, newer+".json")); err != nil {
		t.Errorf("the newest open request was not served: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, resultsOut, older+".json")); err == nil {
		t.Error("the older request was served")
	}
	// Running again serves the older one; a result is never replaced.
	if code, _ := runWorker(dir, "hostread"); code != exitOK {
		t.Fatalf("second exit %d", code)
	}
	if code, _ := runWorker(dir, "hostread"); code != exitNoRequest {
		t.Errorf("third exit %d, want %d", code, exitNoRequest)
	}
	if err := writeResult(filepath.Join(dir, resultsOut), result{CorrelationID: newer}); err == nil {
		t.Error("an existing result was replaced")
	}
}

// programCalls is the one call of each file that runs a program.
var programCalls = map[string]string{
	"tailscale.go":    "exec.CommandContext(ctx, v.program,",
	"system.go":       "exec.CommandContext(ctx, path, args...)",
	"storage_exec.go": "exec.CommandContext(ctx, program, args...)",
	"hostname.go":     "exec.CommandContext(ctx, program, args...)",
	"journal.go":      "exec.CommandContext(ctx, journalctlProgram, args...)",
}

// The program is standard library only, with two exceptions: the reader of the
// app list (ADR 0023: its reader, store, key list and signature check), which
// is standard library only, and the class
// backup (ADR 0022), which takes the file format of this module and argon2 with
// what it needs, the same third-party code the broker carries (ADR 0014 S3).
// It reads neither a flag nor the environment.
var extraImports = map[string]bool{
	"github.com/swingstate/oarfish/backend/internal/applist":       true,
	"github.com/swingstate/oarfish/backend/internal/appstore":      true,
	"github.com/swingstate/oarfish/backend/internal/keystore":      true,
	"github.com/swingstate/oarfish/backend/internal/relverify":     true,
	"github.com/swingstate/oarfish/backend/internal/trustkey":      true,
	"github.com/swingstate/oarfish/backend/internal/backup":        true,
	"github.com/swingstate/oarfish/backend/internal/owncontainer":  true,
	"github.com/swingstate/oarfish/backend/internal/containerview": true,
	// The radio sticks (ADR 0019 A26): the form of an ID and the list of sysfs.
	"github.com/swingstate/oarfish/backend/internal/sticks": true,
	"golang.org/x/crypto/argon2":                            true,
	"golang.org/x/crypto/blake2b":                           true,
	"golang.org/x/crypto/bcrypt":                            true, // PUB1 (ADR 0030 V6): the hash of the extra login, stored only as bcrypt
	"golang.org/x/crypto/blowfish":                          true, // the cipher bcrypt needs
	"golang.org/x/sys/cpu":                                  true,
	// The class journal (ADR 0027): the form of a unit name.
	"github.com/swingstate/oarfish/backend/internal/unitname": true,
}

func TestStandardLibraryOnly(t *testing.T) {
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go")
	out, err := exec.Command(goTool, "list", "-deps", "-f", "{{.ImportPath}} {{.Standard}}", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		path, std, _ := strings.Cut(line, " ")
		if path != "github.com/swingstate/oarfish/backend/cmd/oarfish-worker" && std != "true" && !extraImports[path] {
			t.Errorf("depends on %s", path)
		}
		for _, bad := range []string{"net", "net/http", "plugin", "flag"} {
			if path == bad {
				t.Errorf("depends on %s", path)
			}
		}
	}
	// Three files run another program, each in exactly one place: tailscale.go
	// the vendor's program of the vendor value (ADR 0016 T2), system.go the
	// package tools that packages.go names (class packages), hostname.go the
	// system's program for the device name (ADR 0014 A9.3).
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"os.Getenv", "os.LookupEnv", "os.Environ", "syscall.Exec(", "syscall.ForkExec", "os.StartProcess"} {
			if strings.Contains(string(src), bad) {
				t.Errorf("%s uses %s", name, bad)
			}
		}
		calls := strings.Count(string(src), "exec.Command")
		switch want, runs := programCalls[name]; {
		case !runs && (calls != 0 || strings.Contains(string(src), `"os/exec"`)):
			t.Errorf("%s runs a program", name)
		case runs && (calls != 1 || !strings.Contains(string(src), want)):
			t.Errorf("%s: %d calls", name, calls)
		}
	}
	for _, p := range []string{aptGet, aptCache, dpkgTool, systemctl} {
		if !strings.HasPrefix(p, "/usr/bin/") {
			t.Errorf("program %s", p)
		}
	}
	if productionPackages.root != "" || productionPackages.stateDir != stateDir || productionPackages.updateDir != "/var/lib/oarfish-update" {
		t.Errorf("system %+v", productionPackages)
	}
	if productionVendor.program != "/usr/bin/tailscale" || productionVendor.socket != "/run/tailscale/tailscaled.sock" || productionVendor.timeout >= 10*time.Second {
		t.Errorf("vendor %+v", productionVendor)
	}
}

// FuzzReadRequest: arbitrary bytes as a request file. Nothing panics, and what
// is accepted is the exact form: v 1, the four members, the name of the file as
// the correlation id.
func FuzzReadRequest(f *testing.F) {
	for _, s := range []string{probeBody(testCID, "hostread"), "", "{}", "[", `{"v":1,"op":"a","class":"b","correlation_id":"` + testCID + `"}`,
		probeBody(testCID, "hostread") + probeBody(testCID, "hostread"),
		`{"v":1,"op":"a","class":"b","ClAss":"b","correlation_id":"` + testCID + `"}`, `{"v":1,"v":1,"op":"a","class":"b","correlation_id":"` + testCID + `"}`} {
		f.Add([]byte(s))
	}
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(dir, testCID+".json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chmod(path, 0o600)
		r, _, err := readRequest(path, testCID)
		if err != nil {
			return
		}
		if r.V != 1 || r.CorrelationID != testCID || r.Op == "" || r.Class == "" || len(data) > maxFileBytes {
			t.Fatalf("accepted %q as %+v", data, r)
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(data, &m) != nil || len(m) != 4 {
			t.Fatalf("accepted %q without exactly four members", data)
		}
	})
}

// A class missing from the list would refuse every operation it carries.
func TestEveryClassOfAnOperationIsKnown(t *testing.T) {
	for op, class := range operations {
		if !slices.Contains(classes, class) {
			t.Errorf("%s: the class %s is not known", op, class)
		}
	}
}
