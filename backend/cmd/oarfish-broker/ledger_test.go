package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The preflight id of the diagnostic object in state absent (the vector of the
// worker's and of the core's host package tests).
const testPreflight = "565906efbce335142b9e1665d7407261e279fe0d766069d101d930d55f5af5fa"

func hostProbeLine(action string) string {
	return `{"v":1,"op":"host.probe","correlation_id":"` + testCID + `","action":"` + action + `","preflight":"` + testPreflight + `"}`
}

const hostLedgerLine = `{"v":1,"op":"host.ledger","correlation_id":"` + testCID + `"}`

// hostResult is the result file of host.probe as the worker writes it.
func hostResult(refusal, state string) string {
	return `{"v":1,"correlation_id":"` + testCID + `","op":"host.probe","class":"hostread","code":"success","catalogue_version":4,"worker_version":"worker-4","refusal":"` + refusal + `","host_state":"` + state + `"}` + "\n"
}

func (r *rig) ledgerPath() string { return filepath.Join(r.state, ledgerFile) }

func (r *rig) ledger(t *testing.T) []ledgerEntry {
	t.Helper()
	a := r.ask(t, hostLedgerLine)
	if a.Code != codeSuccess || a.Ledger == nil {
		t.Fatalf("host.ledger: %+v", a)
	}
	return *a.Ledger
}

// The request the broker gave the worker.
func (r *rig) workerRequest(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.requestsDir(), testCID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestHostLedgerEmptyAndStrict(t *testing.T) {
	r := newRig(t)
	if got := r.ledger(t); len(got) != 0 {
		t.Fatalf("a missing ledger is not empty: %+v", got)
	}
	// The answer carries an empty list, not null.
	out := string(r.respond(Caller{UID: testUID}, []byte(hostLedgerLine)))
	if !strings.Contains(out, `"ledger":[]`) {
		t.Errorf("answer %s", out)
	}
	good := `{"schema":1,"entries":[{"kind":"diagnostic","ref":"probe","state":"managed","cid":"` + testCID + `","plugin":"-","time":"2026-01-02T03:04:05Z"}]}`
	if _, err := decodeLedger([]byte(good)); err != nil {
		t.Fatalf("good ledger: %v", err)
	}
	for name, bad := range map[string]string{
		"schema 2":       strings.Replace(good, `"schema":1`, `"schema":2`, 1),
		"extra member":   strings.Replace(good, `"entries"`, `"x":1,"entries"`, 1),
		"duplicate":      strings.Replace(good, `"schema":1`, `"schema":1,"schema":1`, 1),
		"null entries":   `{"schema":1,"entries":null}`,
		"unknown kind":   strings.Replace(good, `"diagnostic"`, `"unit"`, 1),
		"unknown ref":    strings.Replace(good, `"ref":"probe"`, `"ref":"x"`, 1),
		"state foreign":  strings.Replace(good, `"managed"`, `"foreign"`, 1),
		"bad cid":        strings.Replace(good, testCID, "zz", 1),
		"bad plugin":     strings.Replace(good, `"plugin":"-"`, `"plugin":"A B"`, 1),
		"bad time":       strings.Replace(good, "2026-01-02T03:04:05Z", "yesterday", 1),
		"row twice":      strings.Replace(good, `}]}`, `},`+good[strings.Index(good, `{"kind"`):len(good)-2]+`]}`, 1),
		"trailing data":  good + "x",
		"missing member": strings.Replace(good, `,"plugin":"-"`, "", 1),
		"too large":      good + strings.Repeat(" ", maxLedgerSize),
	} {
		if _, err := decodeLedger([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A broken ledger is internal for host.ledger and never reset.
	writeFile(t, r.ledgerPath(), `{"schema":2,"entries":[]}`, 0o600)
	if a := r.ask(t, hostLedgerLine); a.Code != codeInternal {
		t.Fatalf("%+v", a)
	}
	if data, _ := os.ReadFile(r.ledgerPath()); string(data) != `{"schema":2,"entries":[]}` {
		t.Error("the broken ledger was changed")
	}
}

// The transitions of H3: a foreign object is taken over only by a confirmed
// request (D-C130), and only a confirmed use leads to in_use.
func TestHostTransitions(t *testing.T) {
	for _, from := range []hostState{hostForeign, hostInUse} {
		if hostTransitionAllowed(from, hostManaged, byOperation) || hostTransitionAllowed(from, hostManaged, byObservation) {
			t.Errorf("%s is taken over without a confirmation", from)
		}
		if !hostTransitionAllowed(from, hostManaged, byConfirmedUse) {
			t.Errorf("%s cannot be taken over", from)
		}
	}
	for _, from := range hostStates {
		for _, how := range []hostHow{byOperation, byObservation} {
			if hostTransitionAllowed(from, hostInUse, how) {
				t.Errorf("%s to in_use without a confirmed use", from)
			}
		}
	}
	if !hostTransitionAllowed(hostForeign, hostInUse, byConfirmedUse) || !hostTransitionAllowed(hostAbsent, hostManaged, byOperation) {
		t.Error("an allowed transition is missing")
	}
	for k := range hostTransitions {
		if k[0] == k[1] {
			t.Errorf("transition %s to itself", k[0])
		}
	}
}

// claim then release, end to end with a fake worker: the ledger gets the row
// and loses it, the worker gets the ledger's view, the record has the lines.
func TestHostProbeClaimAndRelease(t *testing.T) {
	r := newRig(t)
	r.onRun = func(r *rig) { r.putResult(t, testCID, hostResult("none", "managed")) }
	a := r.ask(t, hostProbeLine(hostActionClaim))
	if a.Code != codeSuccess || a.HostState != "managed" {
		t.Fatalf("claim: %+v", a)
	}
	req := r.workerRequest(t)
	if req["action"] != "claim" || req["preflight"] != testPreflight || req["managed"] != false || req["op"] != "host.probe" {
		t.Errorf("worker request %v", req)
	}
	l := r.ledger(t)
	if len(l) != 1 || l[0].Kind != diagnosticKind || l[0].Ref != diagnosticRef || l[0].State != "managed" || l[0].CID != testCID || l[0].Plugin != "-" {
		t.Fatalf("ledger %+v", l)
	}
	info, err := os.Stat(r.ledgerPath())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("ledger mode: %v %v", info, err)
	}
	// Release: a new correlation id is not needed by the rig; clear the files.
	os.Remove(filepath.Join(r.requestsDir(), testCID+".json"))
	os.Remove(filepath.Join(r.resultsDir(), testCID+".json"))
	r.onRun = func(r *rig) { r.putResult(t, testCID, hostResult("none", "absent")) }
	a = r.ask(t, hostProbeLine(hostActionRelease))
	if a.Code != codeSuccess || a.HostState != "absent" {
		t.Fatalf("release: %+v", a)
	}
	if req := r.workerRequest(t); req["managed"] != true {
		t.Errorf("the worker did not see the managed row: %v", req)
	}
	if l := r.ledger(t); len(l) != 0 {
		t.Fatalf("ledger after release %+v", l)
	}
	rec := r.records(t)
	var ends []string
	for _, l := range rec {
		if l.Op == opHostProbe && l.Result != "started" {
			ends = append(ends, l.Result)
			if l.Target != "worker/hostread" || l.Plugin != "-" {
				t.Errorf("record line %+v", l)
			}
		}
	}
	if strings.Join(ends, ",") != "success,success" {
		t.Errorf("record %+v", rec)
	}
}

// A refusal of the worker passes through with its code and the state the
// worker found; the ledger is not touched.
func TestHostProbeRefusalsPassThrough(t *testing.T) {
	for _, c := range hostCodes {
		r := newRig(t)
		want := c
		r.onRun = func(r *rig) { r.putResult(t, testCID, hostResult(string(want), "foreign")) }
		a := r.ask(t, hostProbeLine(hostActionClaim))
		if a.Code != c || a.HostState != "foreign" {
			t.Errorf("%s: %+v", c, a)
		}
		if _, err := os.Stat(r.ledgerPath()); err == nil {
			t.Errorf("%s: the ledger was written", c)
		}
	}
	// A refusal outside the set makes the result invalid.
	r := newRig(t)
	r.onRun = func(r *rig) { r.putResult(t, testCID, hostResult("unit_denied", "foreign")) }
	if a := r.ask(t, hostProbeLine(hostActionClaim)); a.Code != codeResultInvalid {
		t.Errorf("%+v", a)
	}
	r = newRig(t)
	r.onRun = func(r *rig) { r.putResult(t, testCID, hostResult("none", "gone")) }
	if a := r.ask(t, hostProbeLine(hostActionClaim)); a.Code != codeResultInvalid {
		t.Errorf("%+v", a)
	}
	// The result of worker.probe is not a result of host.probe.
	r = newRig(t)
	if a := r.ask(t, hostProbeLine(hostActionClaim)); a.Code != codeResultInvalid {
		t.Errorf("%+v", a)
	}
}

// A ledger that cannot be read is host_unknown before the worker starts
// (unknown is not absent, H4 rule 4).
func TestHostProbeUnreadableLedger(t *testing.T) {
	r := newRig(t)
	writeFile(t, r.ledgerPath(), "{", 0o600)
	if a := r.ask(t, hostProbeLine(hostActionClaim)); a.Code != codeHostUnknown {
		t.Fatalf("%+v", a)
	}
	if len(r.runList()) != 0 {
		t.Error("the worker started")
	}
}

// The ledger row changed between the worker's view and the change:
// host_changed, and the ledger stays as it is.
func TestHostProbeChangedLedger(t *testing.T) {
	r := newRig(t)
	row := `{"schema":1,"entries":[{"kind":"diagnostic","ref":"probe","state":"managed","cid":"` + testCID + `","plugin":"-","time":"2026-01-02T03:04:05Z"}]}` + "\n"
	r.onRun = func(r *rig) {
		writeFile(t, r.ledgerPath(), row, 0o600) // written behind the broker's back
		r.putResult(t, testCID, hostResult("none", "managed"))
	}
	if a := r.ask(t, hostProbeLine(hostActionClaim)); a.Code != codeHostChanged {
		t.Fatalf("%+v", a)
	}
	if data, _ := os.ReadFile(r.ledgerPath()); string(data) != row {
		t.Errorf("ledger %s", data)
	}
}

// The members of host.probe are strict.
func TestHostProbeMembers(t *testing.T) {
	good := hostProbeLine(hostActionClaim)
	for name, line := range map[string]string{
		"other action":    strings.Replace(good, `"claim"`, `"adopt"`, 1),
		"short preflight": strings.Replace(good, testPreflight, testPreflight[:63], 1),
		"upper preflight": strings.Replace(good, testPreflight, strings.ToUpper(testPreflight), 1),
		"no preflight":    strings.Replace(good, `,"preflight":"`+testPreflight+`"`, "", 1),
		"with a grant":    strings.Replace(good, `}`, `,"grant":"`+testGrant+`"}`, 1),
		"with a plugin":   strings.Replace(good, `}`, `,"plugin":"probe"}`, 1),
		"ledger with x":   strings.Replace(hostLedgerLine, `}`, `,"action":"claim"}`, 1),
	} {
		r := newRig(t)
		if a := r.ask(t, line); a.Code != codeBadRequest {
			t.Errorf("%s: %+v", name, a)
		}
		if len(r.runList()) != 0 {
			t.Errorf("%s: the worker started", name)
		}
	}
}

// Every host_* code has one sentence in each language that the service shows,
// under the same key, naming the object.
func TestHostCodesHaveTexts(t *testing.T) {
	for _, lang := range []string{"de", "en"} {
		doc := readRepo(t, "frontend/src/lib/locales/"+lang+".ts")
		for _, c := range hostCodes {
			_, rest, ok := strings.Cut(doc, "'hostErr."+string(c)+"':")
			if !ok {
				t.Errorf("%s.ts has no text for %s", lang, c)
				continue
			}
			text, _, _ := strings.Cut(rest, "',")
			if !strings.Contains(text, "{object}") {
				t.Errorf("%s.ts: the text of %s does not name the object", lang, c)
			}
		}
	}
}

func FuzzDecodeLedger(f *testing.F) {
	f.Add([]byte(`{"schema":1,"entries":[]}`))
	f.Add([]byte(`{"schema":1,"entries":[{"kind":"diagnostic","ref":"probe","state":"managed","cid":"` + testCID + `","plugin":"-","time":"2026-01-02T03:04:05Z"}]}`))
	f.Add([]byte(`{"schema":2}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		rows, err := decodeLedger(data)
		if err != nil {
			return
		}
		if len(data) > maxLedgerSize || len(rows) > maxLedgerRows {
			t.Fatalf("accepted %q", data)
		}
		for _, r := range rows {
			if r.Kind != diagnosticKind || r.Ref != diagnosticRef || (r.State != "managed" && r.State != "in_use") || !validCorrelationID(r.CID) {
				t.Fatalf("accepted row %+v", r)
			}
		}
	})
}

func FuzzDecodeRegistry(f *testing.F) {
	f.Add([]byte(`{"schema":1,"id":"probe","active":true,"granted":["system.read"],"changed":"2026-01-02T03:04:05Z","cid":"` + testCID + `"}`))
	f.Add([]byte(`{"schema":1}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		e, err := decodeRegistry(data, "probe")
		if err != nil {
			return
		}
		if len(data) > maxRegistrySize || e.ID != "probe" || e.Schema != registrySchema || len(e.Granted) > maxCapabilities {
			t.Fatalf("accepted %q as %+v", data, e)
		}
		for _, c := range e.Granted {
			if !validCapabilityForm(c) {
				t.Fatalf("capability %q", c)
			}
		}
	})
}
