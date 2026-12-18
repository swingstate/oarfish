package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	tsStatusLine = `{"v":1,"op":"tailscale.status","correlation_id":"` + testCID + `","plugin":"tailscale"}`
	foreignID    = "15f871ebd4002f5cea173224e88282acac813d9c4523c982e5548f1a1fbfb2b9"
)

func useLine(grant string) string {
	return `{"v":1,"op":"tailscale.use","correlation_id":"` + testCID + `","grant":"` + grant + `","plugin":"tailscale","preflight":"` + foreignID + `"}`
}

const goodStatusMember = `{"state":"Running","tailnet":"Example Net","node":"device-a","addresses":["192.0.2.10","2001:db8::10"],"version":"1.104.6","health":[],"login_url":""}`

// tailscaleResult is a result file of the worker. member "" leaves the member
// tailscale out.
func tailscaleResult(op, refusal, member string) string {
	s := `{"v":1,"correlation_id":"` + testCID + `","op":"` + op + `","class":"tailscale","code":"success","catalogue_version":4,"worker_version":"worker-4","refusal":"` + refusal + `"`
	if member != "" {
		s += `,"tailscale":` + member
	}
	return s + "}\n"
}

// tsRig has the plugin installed, active and granted, and a worker that
// answers with the given file.
func tsRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "tailscale", "host.read:network", "tailscale.read")
	return r
}

func (r *rig) answers(t *testing.T, op, refusal, member string) {
	r.onRun = func(r *rig) { r.putResult(t, testCID, tailscaleResult(op, refusal, member)) }
}

func (r *rig) again() {
	r.lastStatus = time.Time{}
	os.Remove(r.requestsDir() + "/" + testCID + ".json")
	os.Remove(r.resultsDir() + "/" + testCID + ".json")
}

func (r *rig) confirmUse(t *testing.T) {
	t.Helper()
	r.answers(t, opTailscaleUse, "none", "")
	if a := r.ask(t, useLine(testGrant)); a.Code != codeSuccess {
		t.Fatalf("use: %+v", a)
	}
	r.again()
}

func opLines(r *rig, t *testing.T, op string) []string {
	var out []string
	for _, l := range r.records(t) {
		if l.Op == op {
			out = append(out, l.Result)
		}
	}
	return out
}

func TestTailscaleStatusNeedsTheConfirmedUse(t *testing.T) {
	r := tsRig(t)
	runs := len(r.runList())
	if a := r.ask(t, tsStatusLine); a.Code != codeHostUseNotConfirmed || len(r.runList()) != runs {
		t.Fatalf("before the confirmation: %+v, %d runs", a, len(r.runList()))
	}
	r.confirmUse(t)
	e := r.ledger(t)
	if len(e) != 1 || e[0].Kind != "package" || e[0].Ref != "tailscale" || e[0].State != "in_use" || e[0].Plugin != "tailscale" || e[0].CID != testCID {
		t.Fatalf("ledger %+v", e)
	}
	if got := opLines(r, t, opTailscaleUse); !slices.Equal(got, []string{"started", "success"}) {
		t.Errorf("record of the use: %v", got)
	}
	r.answers(t, opTailscaleStatus, "none", goodStatusMember)
	a := r.ask(t, tsStatusLine)
	if a.Code != codeSuccess || a.Tailscale == nil || a.Tailscale.State != "Running" || a.Tailscale.Tailnet != "Example Net" || len(a.Tailscale.Addresses) != 2 {
		t.Fatalf("status: %+v", a)
	}
	args := r.runList()[len(r.runList())-1]
	if c, _ := lookupClass(classTailscale); !slices.Equal(args, workerArgv(c)) {
		t.Errorf("argv %q", args)
	}
	// A read leaves no line of the record and changes no ledger.
	if got := opLines(r, t, opTailscaleStatus); len(got) != 0 {
		t.Errorf("record of a read: %v", got)
	}
	// A second read within 2 s is refused before anything starts.
	runs = len(r.runList())
	if a := r.ask(t, tsStatusLine); a.Code != codeRateLimited || a.RetryAfterS != 2 || len(r.runList()) != runs {
		t.Errorf("second read: %+v", a)
	}
}

func TestTailscaleStatusRefusalsOfTheCheck(t *testing.T) {
	r := newRig(t)
	if a := r.ask(t, tsStatusLine); a.Code != codePluginInactive {
		t.Errorf("not installed: %+v", a)
	}
	r.installActive(t, "tailscale", "host.read:network")
	if a := r.ask(t, tsStatusLine); a.Code != codeCapabilityNotGranted {
		t.Errorf("not granted: %+v", a)
	}
	if a := r.ask(t, `{"v":1,"op":"tailscale.status","correlation_id":"`+testCID+`"}`); a.Code != codeBadRequest {
		t.Errorf("without plugin: %+v", a)
	}
	r = tsRig(t)
	r.confirmUse(t)
	writeFile(t, r.o.noPluginsPath, "", 0o644)
	if a := r.ask(t, tsStatusLine); a.Code != codePluginsDisabled {
		t.Errorf("switch: %+v", a)
	}
	if a := r.ask(t, `{"v":1,"op":"tailscale.status","correlation_id":"`+testCID+`","plugin":"probe"}`); a.Code != codePluginsDisabled {
		t.Errorf("another plugin with the switch: %+v", a)
	}
	os.Remove(r.o.noPluginsPath)
	if a := r.ask(t, `{"v":1,"op":"tailscale.status","correlation_id":"`+testCID+`","plugin":"probe"}`); a.Code != codePluginInactive && a.Code != codeCapabilityNotGranted {
		t.Errorf("another plugin: %+v", a)
	}
	if a := r.ask(t, `{"v":1,"op":"tailscale.status","correlation_id":"`+testCID+`","plugin":"tailscale","unit":"x.service"}`); a.Code != codeBadRequest {
		t.Errorf("an argument: %+v", a)
	}
}

func TestTailscaleUseRefusals(t *testing.T) {
	r := tsRig(t)
	runs := len(r.runList())
	if a := r.ask(t, useLine(strings.Repeat("b", 64))); a.Code != codeAdminRequired || len(r.runList()) != runs {
		t.Fatalf("without the administration mode: %+v", a)
	}
	for _, refusal := range []code{codeHostChanged, codeTailscaleNotInstalled, codeHostUnknown} {
		r.again()
		r.answers(t, opTailscaleUse, string(refusal), "")
		if a := r.ask(t, useLine(testGrant)); a.Code != refusal {
			t.Errorf("%s: %+v", refusal, a)
		}
		if len(r.ledger(t)) != 0 {
			t.Fatalf("%s: the ledger changed", refusal)
		}
	}
	// A refusal the use never gives makes the result invalid.
	r.again()
	r.answers(t, opTailscaleUse, "tailscale_cli_failed", "")
	if a := r.ask(t, useLine(testGrant)); a.Code != codeResultInvalid {
		t.Errorf("another refusal: %+v", a)
	}
	r.again()
	r.confirmUse(t)
	if a := r.ask(t, useLine(testGrant)); a.Code != codeAlreadyInState {
		t.Errorf("twice: %+v", a)
	}
	// A ledger that cannot be read is unknown, never absent.
	writeFile(t, r.ledgerPath(), "{", 0o600)
	if a := r.ask(t, useLine(testGrant)); a.Code != codeHostUnknown {
		t.Errorf("broken ledger: %+v", a)
	}
}

func TestTailscaleStatusResults(t *testing.T) {
	r := tsRig(t)
	r.confirmUse(t)
	for _, refusal := range []code{codeTailscaleDaemonUnreachable, codeTailscaleOutputInvalid, codeTailscaleCLIFailed} {
		r.again()
		r.answers(t, opTailscaleStatus, string(refusal), "")
		if a := r.ask(t, tsStatusLine); a.Code != refusal || a.Tailscale != nil {
			t.Errorf("%s: %+v", refusal, a)
		}
	}
	bad := func(old, new string) string { return strings.Replace(goodStatusMember, old, new, 1) }
	for name, body := range map[string]string{
		"no member":           tailscaleResult(opTailscaleStatus, "none", ""),
		"member and refusal":  tailscaleResult(opTailscaleStatus, "tailscale_cli_failed", goodStatusMember),
		"a refusal of use":    tailscaleResult(opTailscaleStatus, "host_changed", ""),
		"unknown state word":  tailscaleResult(opTailscaleStatus, "none", bad("Running", "Sleeping")),
		"an extra member":     tailscaleResult(opTailscaleStatus, "none", bad(`"health":[]`, `"health":[],"peers":[]`)),
		"a member missing":    tailscaleResult(opTailscaleStatus, "none", bad(`,"health":[]`, "")),
		"null addresses":      tailscaleResult(opTailscaleStatus, "none", bad(`["192.0.2.10","2001:db8::10"]`, "null")),
		"not an address":      tailscaleResult(opTailscaleStatus, "none", bad("192.0.2.10", "device-b")),
		"five addresses":      tailscaleResult(opTailscaleStatus, "none", bad(`"192.0.2.10"`, `"192.0.2.1","192.0.2.2","192.0.2.3","192.0.2.4"`)),
		"a control character": tailscaleResult(opTailscaleStatus, "none", bad("device-a", "a\\u001bb")),
		"a long node name":    tailscaleResult(opTailscaleStatus, "none", bad("device-a", strings.Repeat("n", 64))),
		"too large":           tailscaleResult(opTailscaleStatus, "none", goodStatusMember) + strings.Repeat(" ", maxStatusResultBytes),
		"another operation":   tailscaleResult(opTailscaleUse, "none", ""),
	} {
		r.again()
		r.onRun = func(r *rig) { r.putResult(t, testCID, body) }
		if a := r.ask(t, tsStatusLine); a.Code != codeResultInvalid {
			t.Errorf("%s: %+v", name, a)
		}
	}
	if len(r.ledger(t)) != 1 {
		t.Fatal("the use ended without a reason")
	}
	// The program is gone: the use ends, by observation.
	r.again()
	r.answers(t, opTailscaleStatus, "tailscale_not_installed", "")
	if a := r.ask(t, tsStatusLine); a.Code != codeTailscaleNotInstalled {
		t.Fatalf("gone: %+v", a)
	}
	if len(r.ledger(t)) != 0 {
		t.Error("the use of a gone object stays in the ledger")
	}
}

// An object that Oarfish set up stays in the ledger whatever the read says.
func TestTailscaleManagedEntryStays(t *testing.T) {
	r := tsRig(t)
	writeFile(t, r.ledgerPath(), `{"schema":1,"entries":[{"kind":"package","ref":"tailscale","state":"managed","cid":"`+testCID+`","plugin":"tailscale","time":"2026-01-02T03:04:05Z"}]}`, 0o600)
	r.answers(t, opTailscaleStatus, "tailscale_not_installed", "")
	r.ask(t, tsStatusLine)
	if a := r.ask(t, pluginLine(opPluginRemove, "tailscale")); a.Code != codeSuccess {
		t.Fatalf("remove: %+v", a)
	}
	if e := r.ledger(t); len(e) != 1 || e[0].State != "managed" {
		t.Errorf("ledger %+v", e)
	}
}

// Removing the plugin ends the use the person confirmed for it.
func TestRemovingThePluginEndsTheUse(t *testing.T) {
	r := tsRig(t)
	r.confirmUse(t)
	if a := r.ask(t, pluginLine(opPluginRemove, "tailscale")); a.Code != codeSuccess {
		t.Fatalf("remove: %+v", a)
	}
	if e := r.ledger(t); len(e) != 0 {
		t.Errorf("ledger %+v", e)
	}
}
