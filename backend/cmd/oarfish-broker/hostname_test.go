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

func setNameLine(name string) string {
	b, _ := json.Marshal(name)
	return `{"v":1,"op":"` + opHostnameSet + `","correlation_id":"` + testCID + `","grant":"` + testGrant + `","name":` + string(b) + `}`
}

func bareNameLine(op string) string {
	return `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `"}`
}

func nameResult(op, refusal string) string {
	return `{"v":1,"correlation_id":"` + testCID + `","op":"` + op + `","class":"hostname","code":"success","catalogue_version":18,"worker_version":"worker-18","refusal":"` + refusal + `"}` + "\n"
}

// nameRig is a device whose static name is current, with a worker that sets
// the name of its request the way the real one does: it writes the file.
func nameRig(t *testing.T, current string) *rig {
	t.Helper()
	r := newRig(t)
	writeFile(t, r.o.hostnameFile, current+"\n", 0o644)
	r.onRun = func(r *rig) {
		req := r.workerRequest(t)
		name, _ := req["name"].(string)
		if err := os.WriteFile(r.o.hostnameFile, []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		r.putResult(t, testCID, nameResult(req["op"].(string), "none"))
	}
	return r
}

func (r *rig) kept(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.state, hostnameMarker))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (r *rig) staticName(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(r.o.hostnameFile)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(string(data), "\n")
}

// The broker's copy of the rule follows the shared vector.
func TestHostnameRuleFollowsTheVector(t *testing.T) {
	data, err := os.ReadFile("../../internal/hostname/testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Valid, Invalid []string }
	if err := json.Unmarshal(data, &v); err != nil || len(v.Valid) < 5 || len(v.Invalid) < 20 {
		t.Fatalf("vector: %v", err)
	}
	for _, n := range v.Valid {
		if !validHostname(n) {
			t.Errorf("%q must be valid", n)
		}
	}
	for _, n := range v.Invalid {
		if validHostname(n) {
			t.Errorf("%q must be invalid", n)
		}
	}
}

// A change keeps the previous name, hands the worker the new one and nothing
// else, and leaves no request file behind. Confirm drops the kept name.
func TestHostnameSetKeepsThePreviousName(t *testing.T) {
	r := nameRig(t, "oarfish-test")
	inner := r.onRun
	var sent map[string]any
	var keptAtStart string
	r.onRun = func(r *rig) { sent = r.workerRequest(t); keptAtStart = r.kept(t); inner(r) }
	if a := r.ask(t, setNameLine("oarfish-test-a")); a.Code != codeSuccess {
		t.Fatalf("set: %s", a.Code)
	}
	if keptAtStart != "oarfish-test\n" {
		t.Errorf("the previous name was not kept before the worker started: %q", keptAtStart)
	}
	if sent["name"] != "oarfish-test-a" || sent["op"] != opHostnameSet || sent["class"] != classHostname || len(sent) != 5 {
		t.Errorf("the worker got %v", sent)
	}
	if r.staticName(t) != "oarfish-test-a" || r.kept(t) != "oarfish-test\n" {
		t.Errorf("after the set: name %q, kept %q", r.staticName(t), r.kept(t))
	}
	if r.hasRequest(testCID) {
		t.Error("the request file with the name stayed on the card")
	}
	if got := opLines(r, t, opHostnameSet); !slices.Equal(got, []string{"started", "success"}) {
		t.Errorf("record %v", got)
	}
	// A second change while the first waits is refused.
	r.again()
	if a := r.ask(t, setNameLine("oarfish-test-b")); a.Code != codeHostnamePending {
		t.Errorf("second set: %s", a.Code)
	}
	if a := r.ask(t, bareNameLine(opHostnameConfirm)); a.Code != codeSuccess || r.kept(t) != "" {
		t.Errorf("confirm: %s, kept %q", a.Code, r.kept(t))
	}
	if a := r.ask(t, bareNameLine(opHostnameConfirm)); a.Code != codeAlreadyInState {
		t.Errorf("second confirm: %s", a.Code)
	}
}

// Revert sets the kept name again, without a grant and without an argument.
func TestHostnameRevert(t *testing.T) {
	r := nameRig(t, "oarfish-test")
	if a := r.ask(t, bareNameLine(opHostnameRevert)); a.Code != codeAlreadyInState {
		t.Fatalf("revert without a kept name: %s", a.Code)
	}
	if n := len(r.runList()); n != 0 {
		t.Fatalf("%d workers started", n)
	}
	if a := r.ask(t, setNameLine("oarfish-test-a")); a.Code != codeSuccess {
		t.Fatalf("set: %s", a.Code)
	}
	r.again()
	inner := r.onRun
	var sent map[string]any
	r.onRun = func(r *rig) { sent = r.workerRequest(t); inner(r) }
	if a := r.ask(t, bareNameLine(opHostnameRevert)); a.Code != codeSuccess {
		t.Fatalf("revert: %s", a.Code)
	}
	if sent["name"] != "oarfish-test" || sent["op"] != opHostnameRevert {
		t.Errorf("the worker got %v", sent)
	}
	if r.staticName(t) != "oarfish-test" || r.kept(t) != "" {
		t.Errorf("after the revert: name %q, kept %q", r.staticName(t), r.kept(t))
	}
}

// What is refused starts no worker and changes nothing.
func TestHostnameRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		current string
		line    string
		prep    func(r *rig)
		want    code
	}{
		"invalid name":      {"oarfish-test", setNameLine("Oarfish"), nil, codeHostnameInvalid},
		"shell characters":  {"oarfish-test", setNameLine("a;reboot"), nil, codeHostnameInvalid},
		"line break":        {"oarfish-test", setNameLine("a\nb"), nil, codeHostnameInvalid},
		"all digits":        {"oarfish-test", setNameLine("12345"), nil, codeHostnameInvalid},
		"localhost":         {"oarfish-test", setNameLine("localhost"), nil, codeHostnameInvalid},
		"too long":          {"oarfish-test", setNameLine(strings.Repeat("a", 64)), nil, codeHostnameInvalid},
		"the name it has":   {"oarfish-test", setNameLine("oarfish-test"), nil, codeAlreadyInState},
		"no grant":          {"oarfish-test", strings.Replace(setNameLine("oarfish-test-a"), testGrant, strings.Repeat("b", 64), 1), nil, codeAdminRequired},
		"previous not kept": {"Device.Example", setNameLine("oarfish-test-a"), nil, codeHostnameUnsupported},
		"no name file":      {"oarfish-test", setNameLine("oarfish-test-a"), func(r *rig) { os.Remove(r.o.hostnameFile) }, codeHostnameUnsupported},
		"name file a link": {"oarfish-test", setNameLine("oarfish-test-a"), func(r *rig) {
			os.Remove(r.o.hostnameFile)
			os.Symlink(filepath.Join(r.state, "elsewhere"), r.o.hostnameFile)
		}, codeHostnameUnsupported},
		"worker running": {"oarfish-test", setNameLine("oarfish-test-a"), func(r *rig) { r.setActive(workerUnit(classHostname), true) }, codeBusy},
	} {
		r := nameRig(t, c.current)
		if c.prep != nil {
			c.prep(r)
		}
		if a := r.ask(t, c.line); a.Code != c.want {
			t.Errorf("%s: %s, want %s", name, a.Code, c.want)
		}
		if n := len(r.runList()); n != 0 {
			t.Errorf("%s: %d workers started", name, n)
		}
		if r.kept(t) != "" {
			t.Errorf("%s: a previous name was kept", name)
		}
	}
}

// A request in another form is refused by the decoder: a member too many (a
// plugin, a path, a unit), the name in another type, or a missing grant.
func TestHostnameRequestForm(t *testing.T) {
	r := nameRig(t, "oarfish-test")
	good := setNameLine("oarfish-test-a")
	for name, line := range map[string]string{
		"plugin":         strings.Replace(good, `}`, `,"plugin":"tailscale"}`, 1),
		"path":           strings.Replace(good, `}`, `,"path":"/etc/hostname"}`, 1),
		"unit":           strings.Replace(good, `}`, `,"unit":"ssh.service"}`, 1),
		"name a number":  strings.Replace(good, `"oarfish-test-a"`, `7`, 1),
		"name null":      strings.Replace(good, `"oarfish-test-a"`, `null`, 1),
		"name a list":    strings.Replace(good, `"oarfish-test-a"`, `["a"]`, 1),
		"name very long": setNameLine(strings.Repeat("a", 300)),
		"no grant":       `{"v":1,"op":"` + opHostnameSet + `","correlation_id":"` + testCID + `","name":"oarfish-test-a"}`,
		"revert + name":  strings.Replace(bareNameLine(opHostnameRevert), `}`, `,"name":"oarfish-test-a"}`, 1),
		"revert + grant": strings.Replace(bareNameLine(opHostnameRevert), `}`, `,"grant":"`+testGrant+`"}`, 1),
		"confirm + name": strings.Replace(bareNameLine(opHostnameConfirm), `}`, `,"name":"oarfish-test-a"}`, 1),
	} {
		if a := r.ask(t, line); a.Code != codeBadRequest {
			t.Errorf("%s: %s", name, a.Code)
		}
	}
	if len(r.runList()) != 0 || r.staticName(t) != "oarfish-test" {
		t.Error("a malformed request changed something")
	}
}

// A caller that names a plugin never reaches the operations.
func TestHostnameIsNotForAPlugin(t *testing.T) {
	r := nameRig(t, "oarfish-test")
	for _, op := range []string{opHostnameSet, opHostnameRevert, opHostnameConfirm} {
		if ok, _ := r.policy.Allow(Caller{UID: testUID, Plugin: "tailscale"}, Operation(op), ""); ok {
			t.Errorf("%s is allowed for a plugin", op)
		}
		if _, has := opKeys[op]; !has || slices.Contains(opKeys[op], "plugin") || optionalPlugin[op] {
			t.Errorf("%s may carry the member plugin", op)
		}
	}
}

// The limit: not within 30 s of the last change, at most 6 in an hour.
func TestHostnameRate(t *testing.T) {
	r := nameRig(t, "oarfish-test")
	next := func(i int) answer {
		r.again()
		os.Remove(filepath.Join(r.state, hostnameMarker))
		return r.ask(t, setNameLine("oarfish-test-"+string(rune('a'+i))))
	}
	if a := next(0); a.Code != codeSuccess {
		t.Fatalf("first: %s", a.Code)
	}
	if a := next(1); a.Code != codeRateLimited || a.RetryAfterS < 1 || a.RetryAfterS > 30 {
		t.Fatalf("within the spacing: %s, retry %d", a.Code, a.RetryAfterS)
	}
	for i := 1; i < hostnamePerHour; i++ {
		r.clock.add(hostnameSpacing)
		if a := next(i); a.Code != codeSuccess {
			t.Fatalf("change %d: %s", i+1, a.Code)
		}
	}
	r.clock.add(hostnameSpacing)
	if a := next(7); a.Code != codeRateLimited || a.RetryAfterS < 60 {
		t.Fatalf("the seventh in an hour: %s, retry %d", a.Code, a.RetryAfterS)
	}
	r.clock.add(time.Hour)
	if a := next(8); a.Code != codeSuccess {
		t.Fatalf("after the hour: %s", a.Code)
	}
}

// A worker that fails before it changed the name leaves no kept name; one that
// changed it and then failed leaves it, so that a revert still works.
func TestHostnameWorkerFailure(t *testing.T) {
	r := nameRig(t, "oarfish-test")
	r.onRun = func(r *rig) { r.putResult(t, testCID, nameResult(opHostnameSet, string(codeHostnameUnsupported))) }
	if a := r.ask(t, setNameLine("oarfish-test-a")); a.Code != codeHostnameUnsupported || r.kept(t) != "" {
		t.Errorf("refused before the change: %s, kept %q", a.Code, r.kept(t))
	}
	r = nameRig(t, "oarfish-test")
	r.onRun = func(r *rig) {
		os.WriteFile(r.o.hostnameFile, []byte("oarfish-test-a\n"), 0o644)
		r.putResult(t, testCID, nameResult(opHostnameSet, string(codeHostnameFailed)))
	}
	if a := r.ask(t, setNameLine("oarfish-test-a")); a.Code != codeHostnameFailed || r.kept(t) != "oarfish-test\n" {
		t.Errorf("failed after the change: %s, kept %q", a.Code, r.kept(t))
	}
	r = nameRig(t, "oarfish-test")
	r.runExit = 1
	if a := r.ask(t, setNameLine("oarfish-test-a")); a.Code != codeInternal || r.kept(t) != "" {
		t.Errorf("worker not started: %s, kept %q", a.Code, r.kept(t))
	}
	// A refusal that is not one of the class makes the result invalid.
	r = nameRig(t, "oarfish-test")
	r.onRun = func(r *rig) { r.putResult(t, testCID, nameResult(opHostnameSet, string(codeUnitDenied))) }
	if a := r.ask(t, setNameLine("oarfish-test-a")); a.Code != codeResultInvalid {
		t.Errorf("foreign refusal: %s", a.Code)
	}
}

// The kept name in another form: a link is not followed, and a name that does
// not pass the rule is never handed to a worker.
func TestHostnameMarkerForms(t *testing.T) {
	for name, put := range map[string]func(r *rig){
		"not a name": func(r *rig) { writeFile(t, filepath.Join(r.state, hostnameMarker), "a;reboot\n", 0o600) },
		"empty":      func(r *rig) { writeFile(t, filepath.Join(r.state, hostnameMarker), "", 0o600) },
		"a link": func(r *rig) {
			writeFile(t, filepath.Join(r.state, "other"), "oarfish-old\n", 0o600)
			os.Symlink(filepath.Join(r.state, "other"), filepath.Join(r.state, hostnameMarker))
		},
		"a folder": func(r *rig) { os.Mkdir(filepath.Join(r.state, hostnameMarker), 0o700) },
	} {
		r := nameRig(t, "oarfish-test")
		put(r)
		if a := r.ask(t, bareNameLine(opHostnameRevert)); a.Code != codeHostnameUnsupported {
			t.Errorf("%s: revert %s", name, a.Code)
		}
		if a := r.ask(t, setNameLine("oarfish-test-a")); a.Code != codeHostnamePending {
			t.Errorf("%s: set %s", name, a.Code)
		}
		if len(r.runList()) != 0 {
			t.Errorf("%s: a worker started", name)
		}
	}
}

// The responder is restarted when it runs and left alone otherwise; its
// failure does not fail the operation.
func TestHostnameRestartsTheResponder(t *testing.T) {
	restarts := func(r *rig) int {
		n := 0
		r.mu.Lock()
		calls := slices.Clone(r.calls)
		r.mu.Unlock()
		for _, c := range calls {
			if c[0] == verbRestart && c[len(c)-1] == responderUnit {
				n++
				if !slices.Equal(c, shapeUnitJob(verbRestart, responderUnit)) {
					t.Errorf("restart shape %v", c)
				}
			}
		}
		return n
	}
	r := nameRig(t, "oarfish-test")
	if a := r.ask(t, setNameLine("oarfish-test-a")); a.Code != codeSuccess || restarts(r) != 0 {
		t.Errorf("responder not active: %s, %d restarts", a.Code, restarts(r))
	}
	r = nameRig(t, "oarfish-test")
	r.setActive(responderUnit, true)
	if a := r.ask(t, setNameLine("oarfish-test-a")); a.Code != codeSuccess || restarts(r) != 1 {
		t.Errorf("responder active: %s, %d restarts", a.Code, restarts(r))
	}
}

// No name reaches the record or the journal: not the old one, not the new
// one, not one that was refused.
func TestHostnameLeavesNoNameInRecords(t *testing.T) {
	r := nameRig(t, "oarfish-old-name")
	r.setActive(responderUnit, true)
	r.ask(t, setNameLine("oarfish-new-name"))
	r.again()
	r.ask(t, setNameLine("Refused-Name"))
	r.ask(t, bareNameLine(opHostnameRevert))
	r.again()
	r.ask(t, bareNameLine(opHostnameConfirm))
	record, _ := os.ReadFile(filepath.Join(r.state, recordFile))
	for _, text := range []string{string(record), r.journal.String()} {
		for _, n := range []string{"oarfish-old-name", "oarfish-new-name", "Refused-Name", "refused-name"} {
			if strings.Contains(text, n) {
				t.Errorf("%q is in a record:\n%s", n, text)
			}
		}
	}
	if !strings.Contains(string(record), hostnameTarget) {
		t.Errorf("the record lacks the target:\n%s", record)
	}
	ents, _ := os.ReadDir(r.requestsDir())
	if len(ents) != 0 {
		t.Errorf("%d request files stayed", len(ents))
	}
}

// FuzzHostnameRequest: whatever the line, the broker starts a worker only
// with a name of the rule.
func FuzzHostnameRequest(f *testing.F) {
	f.Add("oarfish-test-a")
	f.Add("a;reboot")
	f.Add("../../etc")
	f.Add(strings.Repeat("a", 64))
	f.Add("\x00")
	f.Fuzz(func(t *testing.T, name string) {
		req, err := decodeRequest([]byte(setNameLine(name)))
		if err != nil {
			return
		}
		if req.Op != opHostnameSet {
			t.Fatalf("decoded as %q", req.Op)
		}
		if validHostname(req.Name) {
			for i := 0; i < len(req.Name); i++ {
				c := req.Name[i]
				if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
					t.Fatalf("%q passed the rule", req.Name)
				}
			}
		}
	})
}
