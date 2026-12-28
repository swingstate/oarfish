package main

import (
	"slices"
	"strings"
	"testing"
)

// Every operation of the catalogue passes the policy for the core: one that is
// missing there answers internal and its worker never starts.
func TestPolicyAllowsTheCatalogue(t *testing.T) {
	p := newCorePolicy(1000)
	for _, o := range catalogue {
		if o.Name == opStatus { // status needs no decision
			continue
		}
		if ok, refusal := p.Allow(Caller{UID: 1000}, Operation(o.Name), ""); !ok {
			t.Errorf("%s: refused with %s", o.Name, refusal)
		}
	}
}

// backup.create with the administration mode starts the worker of the class
// backup with the service's socket (ADR 0022); without it nothing starts.
func TestBackupCreate(t *testing.T) {
	r := newRig(t)
	line := func(grant string) string {
		return `{"v":1,"op":"backup.create","correlation_id":"` + testCID + `","grant":"` + grant + `"}`
	}
	wantCode(t, r.ask(t, line(strings.Repeat("0", 64))), codeAdminRequired, "")
	if n := len(r.runList()); n != 0 {
		t.Fatalf("%d workers started without a grant", n)
	}
	wantCode(t, r.ask(t, line(testGrant)), codeAccepted, "")
	runs := r.runList()
	if len(runs) != 1 {
		t.Fatalf("%d starts", len(runs))
	}
	if !slices.Contains(runs[0], "--unit=oarfish-op-backup.service") ||
		!slices.ContainsFunc(runs[0], func(a string) bool { return strings.Contains(a, "OpenFile="+backupSocket) }) {
		t.Errorf("argv %q", runs[0])
	}
}
