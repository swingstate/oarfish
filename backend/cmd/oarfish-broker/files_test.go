package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	filesUnit    = "oarfish-op-files.service"
	transferUnit = "oarfish-op-files-transfer.service"
	otherCID     = "fedcba9876543210"
)

// newFilesRig is a rig with the plugin Files active: without it every operation
// of Files and of the network shares is refused (TestFilesNeedThePlugin).
func newFilesRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.activate(t, pluginFiles, capFilesRead, capFilesWrite, capFilesShares)
	return r
}

// activate writes the registry entry of an active plugin.
func (r *rig) activate(t *testing.T, id string, granted ...string) {
	t.Helper()
	body, _ := json.Marshal(registryEntry{Schema: registrySchema, ID: id, Active: true, Granted: append([]string{}, granted...), Changed: "2026-01-02T03:04:05Z", CID: testCID})
	r.putRegistry(t, id, string(body)+"\n")
}

func filesLine(op, cid, members string) string {
	if members != "" {
		members = "," + members
	}
	return `{"v":1,"op":"` + op + `","correlation_id":"` + cid + `"` + members + `}`
}

func listLine(root, path string) string {
	p, _ := json.Marshal(path)
	return filesLine(opFilesList, testCID, `"root":"`+root+`","path":`+string(p)+`,"after":"","hidden":false`)
}

func filesResult(op, class, cid, refusal, member string) string {
	return `{"v":1,"correlation_id":"` + cid + `","op":"` + op + `","class":"` + class + `","code":"success","catalogue_version":26,"worker_version":"worker-26","refusal":"` + refusal + `"` + member + "}\n"
}

func (r *rig) hasRequest(cid string) bool { return exists(filepath.Join(r.requestsDir(), cid+".json")) }

func TestFilesRootsAnswer(t *testing.T) {
	r := newFilesRig(t)
	r.onRun = func(r *rig) {
		r.putResult(t, testCID, filesResult(opFilesRoots, classFiles, testCID, "none", `,"roots":["home","srv"]`))
	}
	a := r.ask(t, filesLine(opFilesRoots, testCID, ""))
	if a.Code != codeSuccess || a.Roots == nil || !slices.Equal(*a.Roots, []string{"home", "srv"}) {
		t.Fatalf("%+v", a)
	}
	c, _ := lookupClass(classFiles)
	if runs := r.runList(); len(runs) != 1 || !slices.Equal(runs[0], workerArgv(c)) {
		t.Fatalf("%q", runs)
	}
	if r.hasRequest(testCID) || exists(filepath.Join(r.resultsDir(), testCID+".json")) {
		t.Error("the files of a finished request stay")
	}
	if fi, err := os.Stat(filepath.Join(r.state, "empty")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the empty folder: %v %v", fi, err)
	}
	for _, bad := range []string{``, `,"roots":null`, `,"roots":["etc"]`, `,"roots":["srv","home"]`, `,"roots":["home","home"]`, `,"roots":["home"],"x":1`} {
		if _, err := decodeResult([]byte(filesResult(opFilesRoots, classFiles, testCID, "none", bad)), testCID, opFilesRoots, classFiles); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if _, err := decodeResult([]byte(filesResult(opFilesRead, classTransfer, testCID, "files_not_text", "")), testCID, opFilesRead, classTransfer); err == nil {
		t.Error("a refusal of another operation accepted")
	}
}

func TestFilesListStartsAndDoesNotWait(t *testing.T) {
	r := newFilesRig(t)
	r.onRun = nil // the worker writes nothing
	if a := r.ask(t, listLine("home", `ada/<b>"x"`)); a.Code != codeAccepted {
		t.Fatalf("%+v", a)
	}
	req, err := os.ReadFile(filepath.Join(r.requestsDir(), testCID+".json"))
	if err != nil || string(req) != `{"v":1,"op":"files.list","class":"files","correlation_id":"`+testCID+`","root":"home","path":"ada/<b>\"x\""}`+"\n" {
		t.Errorf("%v %s", err, req)
	}
	// The next request of the class takes the files of this one away.
	if a := r.ask(t, strings.Replace(listLine("home", "other"), testCID, otherCID, 1)); a.Code != codeAccepted {
		t.Fatalf("%+v", a)
	}
	if r.hasRequest(testCID) || !r.hasRequest(otherCID) {
		t.Error("the request before stays, or this one is missing")
	}
	// A path of the longest form fits, also when each byte is written as two.
	long := strings.Repeat(`"`, 255) + "/" + strings.Repeat(`\`, 255) + "/" + strings.Repeat(`"`, 255) + "/" + strings.Repeat(`<`, 255)
	line := strings.Replace(listLine("home", long[:1022]), `"after":""`, `"after":"`+strings.Repeat(`\"`, 255)+`"`, 1)
	line = strings.NewReplacer(`\u003c`, "<", testCID, "00000000000000aa").Replace(line)
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Errorf("the longest path: %+v (%d bytes)", a, len(line))
	}
	if fi, err := os.Stat(filepath.Join(r.requestsDir(), "00000000000000aa.json")); err != nil || fi.Size() > maxFileBytes {
		t.Errorf("%v %v", fi, err)
	}
}

func TestFilesRefusedBeforeTheWorker(t *testing.T) {
	for line, want := range map[string]code{
		listLine("etc", ""):        codeFilesRootUnknown,
		listLine("", ""):           codeFilesRootUnknown,
		listLine("home", "../etc"): codeFilesPathInvalid,
		listLine("home", "/etc"):   codeFilesPathInvalid,
		listLine("home", "a\x00"):  codeFilesPathInvalid,
		strings.Replace(listLine("home", ""), `"after":""`, `"after":"a/b"`, 1):      codeFilesPathInvalid,
		strings.Replace(listLine("home", ""), `"hidden":false`, `"hidden":"yes"`, 1): codeBadRequest,
		strings.Replace(listLine("home", ""), `,"hidden":false`, ``, 1):              codeBadRequest,
		strings.Replace(listLine("home", ""), `"path":""`, `"path":null`, 1):         codeBadRequest,
		filesLine(opFilesView, testCID, `"root":"home","path":"a","offset":1`):       codeBadRequest,
		filesLine(opFilesView, testCID, `"root":"home","path":"a","after":""`):       codeBadRequest,
		filesLine(opFilesRead, testCID, `"root":"home","path":"a","plugin":"probe"`): codePluginInactive,
		filesLine(opFilesRoots, testCID, `"root":"home"`):                            codeBadRequest,
	} {
		r := newFilesRig(t)
		if a := r.ask(t, line); a.Code != want {
			t.Errorf("%s: %s, want %s", line, a.Code, want)
		}
		if len(r.runList()) != 0 {
			t.Errorf("%s started a worker", line)
		}
	}
}

func TestFilesPathVectors(t *testing.T) {
	data, err := os.ReadFile("../../internal/files/testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Roots   [][2]string `json:"roots"`
		Valid   []string    `json:"path_valid"`
		Invalid []string    `json:"path_invalid"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	for _, p := range v.Valid {
		if !validRelPath(p) {
			t.Errorf("%q refused", p)
		}
	}
	for _, p := range v.Invalid {
		if validRelPath(p) {
			t.Errorf("%q accepted", p)
		}
	}
	var roots [][2]string
	for _, r := range filesRoots {
		if r.Plugin != "" {
			t.Errorf("%s belongs to a plugin (F-11: none in this release)", r.ID)
		}
		roots = append(roots, [2]string{r.ID, r.Path})
	}
	if !slices.Equal(roots, v.Roots) {
		t.Errorf("roots %v", roots)
	}
}

func TestFilesRates(t *testing.T) {
	r := newFilesRig(t)
	r.onRun = nil
	line := filesLine(opFilesRead, testCID, `"root":"home","path":"a"`)
	for i := 0; i < filesRate[opFilesRead]; i++ {
		if a := r.ask(t, line); a.Code != codeAccepted {
			t.Fatalf("%d: %+v", i, a)
		}
	}
	if a := r.ask(t, line); a.Code != codeRateLimited || a.RetryAfterS < 1 {
		t.Errorf("%+v", a)
	}
	// The windows are apart, and the broker keeps them until they are empty.
	if a := r.ask(t, strings.Replace(listLine("home", ""), testCID, otherCID, 1)); a.Code != codeAccepted {
		t.Errorf("%+v", a)
	}
	if r.mayExit() || r.windowEmptyAt().IsZero() {
		t.Error("the broker may exit and forget the rates")
	}
	r.clock.add(rateWindow)
	if !r.mayExit() {
		t.Error("the broker does not exit")
	}
}

func TestFilesOneOfEachClass(t *testing.T) {
	r := newFilesRig(t)
	r.onRun = nil
	r.setActive(transferUnit, true)
	if a := r.ask(t, filesLine(opFilesRead, testCID, `"root":"home","path":"a"`)); a.Code != codeBusy {
		t.Errorf("a second download: %+v", a)
	}
	if a := r.ask(t, listLine("home", "")); a.Code != codeAccepted {
		t.Errorf("a listing beside a download: %+v", a)
	}
	r.setActive(filesUnit, true)
	if a := r.ask(t, filesLine(opFilesView, testCID, `"root":"home","path":"a"`)); a.Code != codeBusy {
		t.Errorf("a view beside a listing: %+v", a)
	}
}

// A download has a start and an end line, a listing is counted, and no line
// holds a path.
func TestFilesRecord(t *testing.T) {
	for name, c := range map[string]struct {
		result string
		want   string
	}{
		"success":    {filesResult(opFilesRead, classTransfer, testCID, "none", ""), "success"},
		"refused":    {filesResult(opFilesRead, classTransfer, testCID, "files_client_gone", ""), "files_client_gone"},
		"no result":  {"", "ended_without_result"},
		"bad result": {"{}", "result_invalid"},
	} {
		r := newFilesRig(t)
		r.onRun = nil
		if a := r.ask(t, filesLine(opFilesRead, testCID, `"root":"srv","path":"private/letter"`)); a.Code != codeAccepted {
			t.Fatalf("%+v", a)
		}
		r.setActive(transferUnit, true)
		next := func(cid string) { r.ask(t, strings.Replace(listLine("home", "private"), testCID, cid, 1)) }
		next("00000000000000a1")
		if rec := r.records(t); len(rec) != 1 || rec[0].Result != "started" || rec[0].Target != "files/srv" || rec[0].CID != testCID {
			t.Fatalf("%s: while it runs: %+v", name, rec)
		}
		r.setActive(transferUnit, false)
		if c.result != "" {
			r.putResult(t, testCID, c.result)
		}
		next("00000000000000a2")
		next("00000000000000a3")
		if rec := r.records(t); len(rec) != 2 || rec[1].Result != c.want || rec[1].Op != opFilesRead || rec[1].Target != "files/srv" || rec[1].CID != testCID {
			t.Fatalf("%s: %+v", name, rec)
		}
		r.recordFailed(request{}, r.rec.flush())
		rec := r.records(t)
		if len(rec) != 3 || rec[2].Op != opFilesList || rec[2].Target != "files/home" || rec[2].Count != 3 || rec[2].Result != "accepted" {
			t.Fatalf("%s: summary %+v", name, rec)
		}
		raw, _ := os.ReadFile(filepath.Join(r.state, recordFile))
		if strings.Contains(string(raw)+r.journal.String(), "private") || strings.Contains(string(raw)+r.journal.String(), "letter") {
			t.Errorf("%s: a path is in the record or the journal", name)
		}
	}
}

func TestFilesStartFailureLeavesNothing(t *testing.T) {
	r := newFilesRig(t)
	r.runExit = 1
	if a := r.ask(t, filesLine(opFilesRead, testCID, `"root":"home","path":"a"`)); a.Code != codeInternal {
		t.Errorf("%+v", a)
	}
	if r.hasRequest(testCID) || exists(filepath.Join(r.state, transferFile)) || len(r.records(t)) != 0 {
		t.Error("something stays of a download that did not start")
	}
}

// ORB-FIL-005 with a table of the test: the released table has no such root.
func TestPluginRootNeedsTheActivePlugin(t *testing.T) {
	table := []filesRoot{{ID: "home", Path: "/home"}, {ID: "probe", Path: "/srv/probe", Plugin: "probe"}}
	r := newFilesRig(t)
	has := func() bool { return slices.Contains(offeredRoots(table, r.pluginActive), "probe") }
	if has() {
		t.Error("offered while the plugin is not installed")
	}
	e := registryEntry{Schema: registrySchema, ID: "probe", Granted: []string{}, Changed: "2026-01-02T03:04:05Z", CID: testCID}
	if err := r.writeRegistry(e); err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Error("offered while the plugin is inactive")
	}
	e.Active = true
	if err := r.writeRegistry(e); err != nil {
		t.Fatal(err)
	}
	if !has() {
		t.Error("not offered while the plugin is active")
	}
	writeFile(t, r.o.noPluginsPath, "", 0o600)
	if has() {
		t.Error("offered with the switch against plugins")
	}
	if got := offeredRoots(table, func(string) bool { return false }); !slices.Equal(got, []string{"home"}) {
		t.Errorf("%v", got)
	}
}

// What the vector of Files must and must not say (ADR 0017 F-4).
func TestReaderVector(t *testing.T) {
	for _, name := range []string{classFiles, classTransfer} {
		c, _ := lookupClass(name)
		v := workerArgv(c)
		for _, want := range []string{"RootDirectory=/var/lib/oarfish-broker/empty", "CapabilityBoundingSet=CAP_DAC_READ_SEARCH", "NoNewPrivileges=yes",
			"PrivateNetwork=yes", "SystemCallFilter=~open_by_handle_at", "BindReadOnlyPaths=-/home", "NoExecPaths=/", "OpenFile=/run/oarfish/files/stream.sock:stream"} {
			if !slices.Contains(v, "--property="+want) {
				t.Errorf("%s lacks %s", name, want)
			}
		}
		for _, a := range v {
			if strings.HasPrefix(a, "--property=BindPaths=") && a != "--property=BindPaths=/var/lib/oarfish-broker/results" ||
				strings.HasPrefix(a, "--property=ProtectHome=") || strings.HasPrefix(a, "--property=RestrictSUIDSGID=") {
				t.Errorf("%s has %s", name, a)
			}
		}
	}
	if c, _ := lookupClass(classTransfer); c.runtimeMax != "1800" || rateWindow != time.Minute {
		t.Error("the times of F-5")
	}
}

// ADR 0017 A4: Files is a plugin. While it is not active no operation of Files
// or of the network shares starts a worker, whatever else the request says.
func TestFilesNeedThePlugin(t *testing.T) {
	lines := map[string]string{
		opFilesRoots:      filesLine(opFilesRoots, testCID, ""),
		opFilesList:       listLine("home", ""),
		opFilesView:       filesLine(opFilesView, testCID, `"root":"home","path":"a"`),
		opFilesRead:       filesLine(opFilesRead, testCID, `"root":"home","path":"a"`),
		opFilesCount:      filesLine(opFilesCount, testCID, `"root":"home","path":"u","names":["a"]`),
		opFilesMkdir:      writeLine(opFilesMkdir, `"root":"home","path":"u","name":"x"`),
		opFilesRename:     writeLine(opFilesRename, `"root":"home","path":"u","names":["a"],"new_name":"c","replace":false`),
		opFilesMove:       writeLine(opFilesMove, `"root":"home","path":"u","names":["a"],"dest_root":"srv","dest_path":"","replace":false,"expect":0`),
		opFilesCopy:       writeLine(opFilesCopy, `"root":"home","path":"u","names":["a"],"dest_root":"srv","dest_path":"","replace":false,"expect":0`),
		opFilesDelete:     writeLine(opFilesDelete, `"root":"home","path":"u","names":["a"],"expect":0,"trash_percent":5,"permanent":false`),
		opFilesTrashList:  writeLine(opFilesTrashList, `"root":"home","path":"u"`),
		opFilesRestore:    writeLine(opFilesRestore, `"root":"home","path":"u","names":["a"]`),
		opFilesTrashEmpty: writeLine(opFilesTrashEmpty, `"root":"home","path":"u"`),
		opFilesUpload:     writeLine(opFilesUpload, `"root":"home","path":"u","name":"x","size":1,"replace":false`),
		opFilesSave:       writeLine(opFilesSave, `"root":"home","path":"u","name":"x","size":1,"base_size":1,"base_mtime":1,"trash_percent":5`),
		opFilesSymlink:    writeLine(opFilesSymlink, `"root":"home","path":"u","name":"x","target":"y"`),
		opFilesChmod:      writeLine(opFilesChmod, `"root":"home","path":"u","names":["a"],"mode":420,"recursive":false,"expect":0`),
		opFilesPack:       writeLine(opFilesPack, `"root":"home","path":"u","names":["a"],"name":"x.zip","expect":0`),
		opFilesUnpack:     writeLine(opFilesUnpack, `"root":"home","path":"u","names":["a.zip"]`),
		opSharesList:      listShares,
		opSharesAdd:       addShare("nas", "smb", "nas.lan", "media", "anna", "secret"),
		opSharesRemove:    shareByID(opSharesRemove, strings.Repeat("a", 32)),
		opSharesMount:     shareByID(opSharesMount, strings.Repeat("a", 32)),
		opSharesUnmount:   shareByID(opSharesUnmount, strings.Repeat("a", 32)),
	}
	for op := range opKeys {
		if _, ok := lines[op]; !ok && (isFilesOp(op) || isFilesWriteOp(op) || isShareOp(op)) {
			t.Errorf("%s is not in this test", op)
		}
	}
	states := map[string]struct {
		set  func(r *rig)
		want code
	}{
		"not installed": {func(*rig) {}, codePluginInactive},
		"not active": {func(r *rig) {
			r.putRegistry(t, pluginFiles, `{"schema":1,"id":"files","active":false,"granted":["files.read","files.shares","files.write"],"changed":"2026-01-02T03:04:05Z","cid":"`+testCID+`"}`+"\n")
		}, codePluginInactive},
		"not granted": {func(r *rig) { r.activate(t, pluginFiles) }, codeCapabilityNotGranted},
		"all plugins off": {func(r *rig) {
			r.activate(t, pluginFiles, capFilesRead, capFilesWrite, capFilesShares)
			writeFile(t, r.o.noPluginsPath, "", 0o644)
		}, codePluginsDisabled},
	}
	for name, s := range states {
		for op, line := range lines {
			if _, err := decodeRequest([]byte(line)); err != nil {
				t.Fatalf("%s: the line has not the form of the operation: %v", op, err)
			}
			r := newRig(t)
			s.set(r)
			if a := r.ask(t, line); a.Code != s.want || a.Shares != nil || a.Roots != nil {
				t.Errorf("%s, %s: %s, want %s", name, op, a.Code, s.want)
			}
			if len(r.runList()) != 0 || len(r.calls) != 0 {
				t.Errorf("%s, %s: something ran", name, op)
			}
		}
	}
}

// A restore of Backup reaches the shares while Files is off, and nothing else
// of Files (ADR 0022).
func TestBackupReachesOnlyTheShares(t *testing.T) {
	s := &shareStore{rig: newRig(t)}
	s.answerShares(t)
	s.activate(t, "backup", capBackupCreate, capFilesShares)
	as := func(line string) string { return strings.TrimSuffix(line, "}") + `,"plugin":"backup"}` }
	if a := s.ask(t, as(addShare("nas", "smb", "nas.lan", "media", "anna", "secret"))); a.Code != codeSuccess {
		t.Errorf("add: %s", a.Code)
	}
	if a := s.ask(t, as(listShares)); a.Code != codeSuccess || len(*a.Shares) != 1 {
		t.Errorf("list: %s", a.Code)
	}
	if a := s.ask(t, listShares); a.Code != codePluginInactive {
		t.Errorf("list without a plugin: %s", a.Code)
	}
	runs := len(s.runList())
	for _, line := range []string{listLine("home", ""), writeLine(opFilesMkdir, `"root":"home","path":"u","name":"x"`)} {
		if a := s.ask(t, as(line)); a.Code != codeCapabilityNotGranted {
			t.Errorf("%s: %s", line, a.Code)
		}
	}
	if len(s.runList()) != runs {
		t.Error("a worker of Files ran for Backup")
	}
}
