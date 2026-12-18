package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

var controlOps = []string{opTailscaleLogin, opTailscaleUp, opTailscaleDown, opTailscaleLogout}

func controlLine(op, grant string) string {
	return `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `","grant":"` + grant + `","plugin":"tailscale"}`
}

// controlRig has the plugin granted to control and the ledger holding
// Tailscale in the state given, or nothing for "".
func controlRig(t *testing.T, state hostState) *rig {
	t.Helper()
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "tailscale", "host.read:network", "tailscale.read", "tailscale.control")
	if state != "" {
		writeFile(t, r.ledgerPath(), "", 0o600)
		if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: tailscaleRef, State: string(state),
			CID: testCID, Plugin: "tailscale", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// Which operation the ledger allows: sign-in and sign-out only for what Oarfish
// set up, connect and disconnect for what it uses too, nothing without an
// entry. What is refused starts nothing.
func TestControlNeedsTheLedger(t *testing.T) {
	want := map[hostState]map[string]code{
		"": {opTailscaleLogin: codeHostNotManaged, opTailscaleUp: codeHostUseNotConfirmed,
			opTailscaleDown: codeHostUseNotConfirmed, opTailscaleLogout: codeHostNotManaged},
		hostInUse: {opTailscaleLogin: codeHostNotManaged, opTailscaleUp: codeSuccess,
			opTailscaleDown: codeSuccess, opTailscaleLogout: codeHostNotManaged},
		hostManaged: {opTailscaleLogin: codeSuccess, opTailscaleUp: codeSuccess,
			opTailscaleDown: codeSuccess, opTailscaleLogout: codeSuccess},
	}
	for state, ops := range want {
		for _, op := range controlOps {
			r := controlRig(t, state)
			var sent map[string]any
			r.onRun = func(r *rig) {
				sent = r.workerRequest(t)
				r.putResult(t, testCID, tailscaleResult(op, "none", ""))
			}
			runs := len(r.runList())
			a := r.ask(t, controlLine(op, testGrant))
			if a.Code != ops[op] {
				t.Errorf("%q %s: %s, want %s", state, op, a.Code, ops[op])
				continue
			}
			if ran := len(r.runList()) > runs; ran != (ops[op] == codeSuccess) {
				t.Errorf("%q %s: ran %v", state, op, ran)
			}
			if ops[op] != codeSuccess {
				continue
			}
			if sent["managed"] != (state == hostManaged) || len(sent) != 5 {
				t.Errorf("%q %s: the worker got %v", state, op, sent)
			}
			if got := opLines(r, t, op); !slices.Equal(got, []string{"started", "success"}) {
				t.Errorf("%q %s: record %v", state, op, got)
			}
		}
	}
}

// Each needs a grant of the administration mode, the capability, the plugin and
// no switch against plugins.
func TestControlRefusals(t *testing.T) {
	for _, op := range controlOps {
		r := controlRig(t, hostManaged)
		runs := len(r.runList())
		ask := func(line string, want code) {
			t.Helper()
			if a := r.ask(t, line); a.Code != want {
				t.Errorf("%s: %s, want %s", op, a.Code, want)
			}
		}
		ask(controlLine(op, strings.Repeat("0", 64)), codeAdminRequired)
		ask(`{"v":1,"op":"`+op+`","correlation_id":"`+testCID+`","grant":"`+testGrant+`"}`, codeBadRequest)
		ask(strings.TrimSuffix(controlLine(op, testGrant), "}")+`,"preflight":"`+foreignID+`"}`, codeBadRequest)
		writeFile(t, r.o.noPluginsPath, "", 0o644)
		ask(controlLine(op, testGrant), codePluginsDisabled)
		if len(r.runList()) != runs {
			t.Errorf("%s: a refusal ran something", op)
		}
		narrow := tsRig(t)
		if a := narrow.ask(t, controlLine(op, testGrant)); a.Code != codeCapabilityNotGranted {
			t.Errorf("%s without tailscale.control: %s", op, a.Code)
		}
	}
}

// One start of an operation per spacing; the other operations are not held up.
func TestControlSpacing(t *testing.T) {
	r := controlRig(t, hostManaged)
	do := func(op string) answer {
		r.answers(t, op, "none", "")
		a := r.ask(t, controlLine(op, testGrant))
		r.again()
		return a
	}
	if a := do(opTailscaleLogin); a.Code != codeSuccess {
		t.Fatalf("login: %+v", a)
	}
	if a := do(opTailscaleLogin); a.Code != codeRateLimited || a.RetryAfterS != 30 {
		t.Errorf("a second login at once: %+v", a)
	}
	if a := do(opTailscaleDown); a.Code != codeSuccess {
		t.Errorf("down: %+v", a)
	}
	r.clock.add(10 * time.Second)
	if a := do(opTailscaleDown); a.Code != codeSuccess {
		t.Errorf("down after its spacing: %+v", a)
	}
	if a := do(opTailscaleLogin); a.Code != codeRateLimited || a.RetryAfterS != 20 {
		t.Errorf("login after 10 s: %+v", a)
	}
	r.clock.add(20 * time.Second)
	if a := do(opTailscaleLogin); a.Code != codeSuccess {
		t.Errorf("login after its spacing: %+v", a)
	}
}

// The login address is passed on in the one form and is not left on the card;
// any other form, or an address outside the sign-in state, refuses the result.
func TestStatusWithALoginAddress(t *testing.T) {
	const good = "https://login.tailscale.com/a/0123456789abc"
	member := func(state, url string) string {
		return strings.Replace(strings.Replace(goodStatusMember, `"Running"`, `"`+state+`"`, 1), `"login_url":""`, `"login_url":"`+url+`"`, 1)
	}
	r := controlRig(t, hostManaged)
	r.answers(t, opTailscaleStatus, "none", member("NeedsLogin", good))
	a := r.ask(t, tsStatusLine)
	if a.Code != codeSuccess || a.Tailscale == nil || a.Tailscale.LoginURL != good {
		t.Fatalf("%+v", a)
	}
	if _, err := os.Stat(r.resultsDir() + "/" + testCID + ".json"); !os.IsNotExist(err) {
		t.Errorf("the result with the address stayed: %v", err)
	}
	bad := []string{
		"http://login.tailscale.com/a/0123456789abc", "https://login.tailscale.com.example/a/0123456789abc",
		"https://user@login.tailscale.com/a/0123456789abc", "https://login.tailscale.com:443/a/0123456789abc",
		"https://login.tailscale.com/a/0123456789abc?next=x", "https://login.tailscale.com/a/0123456789abc#x",
		"https://login.tailscale.com/b/0123456789abc", "https://login.tailscale.com/a/x",
		"https://login.tailscale.com/a/" + strings.Repeat("a", 33), "javascript:alert(1)",
	}
	for _, url := range bad {
		r := controlRig(t, hostManaged)
		r.answers(t, opTailscaleStatus, "none", member("NeedsLogin", url))
		if a := r.ask(t, tsStatusLine); a.Code != codeResultInvalid || a.Tailscale != nil {
			t.Errorf("%s: %+v", url, a)
		}
	}
	r = controlRig(t, hostManaged)
	r.answers(t, opTailscaleStatus, "none", member("Running", good))
	if a := r.ask(t, tsStatusLine); a.Code != codeResultInvalid {
		t.Errorf("an address while connected: %+v", a)
	}
}
