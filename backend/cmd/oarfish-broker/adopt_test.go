package main

import (
	"os"
	"strings"
	"testing"
)

func adoptLine(grant string) string {
	return `{"v":1,"op":"tailscale.adopt","correlation_id":"` + testCID + `","grant":"` + grant + `","plugin":"tailscale","preflight":"` + foreignID + `"}`
}

// The takeover needs the grant and the capability to control; it turns a
// foreign object, used or not, into a managed one (D-C130).
func TestTailscaleAdopt(t *testing.T) {
	for _, used := range []bool{false, true} {
		r := newRig(t)
		r.stopOK = true
		r.installActive(t, "tailscale", "host.read:network", "tailscale.read", "tailscale.control")
		if used {
			r.confirmUse(t)
		}
		runs := len(r.runList())
		if a := r.ask(t, adoptLine(strings.Repeat("b", 64))); a.Code != codeAdminRequired || len(r.runList()) != runs {
			t.Fatalf("used %v, without the administration mode: %+v", used, a)
		}
		r.again()
		r.answers(t, opTailscaleAdopt, "host_foreign_present", "")
		if a := r.ask(t, adoptLine(testGrant)); a.Code != codeHostForeignPresent {
			t.Fatalf("used %v, a refusal: %+v", used, a)
		}
		r.again()
		r.answers(t, opTailscaleAdopt, "none", "")
		if a := r.ask(t, adoptLine(testGrant)); a.Code != codeSuccess || a.HostState != string(hostManaged) {
			t.Fatalf("used %v: %+v", used, a)
		}
		if e := r.ledger(t); len(e) != 1 || e[0].State != string(hostManaged) {
			t.Fatalf("used %v: ledger %+v", used, e)
		}
		r.again()
		if a := r.ask(t, adoptLine(testGrant)); a.Code != codeAlreadyInState {
			t.Errorf("used %v, twice: %+v", used, a)
		}
	}
	r := tsRig(t)
	if a := r.ask(t, adoptLine(testGrant)); a.Code != codeCapabilityNotGranted {
		t.Errorf("without tailscale.control: %+v", a)
	}
}

// A complete removal is allowed for a foreign object and drops the entry of a
// used or managed one when the program is gone.
func TestTailscalePurge(t *testing.T) {
	for _, state := range []string{"foreign", "managed"} {
		r := pkgRig(t)
		if state == "managed" {
			r.managed(t)
		}
		r.onRun = func(r *rig) {
			os.Remove(r.o.vendorPrograms[0])
			r.putResult(t, testCID, packageResult(opTailscalePurge, "success", "none", ""))
		}
		if a := r.ask(t, packageLine(opTailscalePurge)); a.Code != codeAccepted {
			t.Fatalf("%s: %+v", state, a)
		}
		if st := r.operation(t); !st.Done || st.Result != codeSuccess {
			t.Fatalf("%s: %+v", state, st)
		}
		if e := r.ledger(t); len(e) != 0 {
			t.Errorf("%s: ledger %+v", state, e)
		}
	}
}
