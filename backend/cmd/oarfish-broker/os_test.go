package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func osLine(op, more string) string {
	return `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `"` + more + `}`
}

func TestOSNeedsAGrantAndAKnownGroup(t *testing.T) {
	r := newRig(t)
	grant := `,"grant":"` + strings.Repeat("c", 64) + `"`
	plan := `,"plan":"` + strings.Repeat("b", 64) + `"`
	for _, line := range []string{osLine(opOSRefresh, grant), osLine(opOSRepair, grant), osLine(opOSApply, grant+plan+`,"group":"all"`)} {
		if a := r.ask(t, line); a.Code != codeAdminRequired {
			t.Errorf("%s: %s", line, a.Code)
		}
	}
	if a := r.ask(t, osLine(opOSApply, grant+plan+`,"group":"system"`)); a.Code == codeAdminRequired || a.Code == codeAccepted {
		t.Errorf("the group system: %s", a.Code)
	}
	if n := len(r.runList()); n != 0 {
		t.Errorf("%d workers started", n)
	}
	// With the grant the worker of the class os starts, once at a time.
	r.onRun = nil
	if a := r.ask(t, osLine(opOSRefresh, `,"grant":"`+testGrant+`"`)); a.Code != codeAccepted {
		t.Fatalf("refresh: %s", a.Code)
	}
	runs := r.runList()
	if len(runs) != 1 || runs[0][len(runs[0])-1] != classOS {
		t.Errorf("runs %q", runs)
	}
}

func TestOSState(t *testing.T) {
	r := newRig(t)
	a := r.ask(t, osLine(opOSState, ""))
	if a.Code != codeSuccess || a.OS == nil || a.OS.Plan != nil || a.OS.Running != nil {
		t.Fatalf("answer %+v", a)
	}
	file := filepath.Join(r.o.stateDir, osPlanFile)
	plan := `{"v":1,"id":"` + strings.Repeat("c", 64) + `","checked_at":"2026-12-26T10:00:00Z","refreshed_at":"","packages":[{"name":"openssl","from":"1","to":"2","kind":"security","bytes":5}]}`
	if err := os.WriteFile(file, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	a = r.ask(t, osLine(opOSState, ""))
	if a.Code != codeSuccess || a.OS.Plan == nil || len(a.OS.Plan.Packages) != 1 {
		t.Fatalf("answer %+v", a)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(plan, `"openssl"`, `"-x"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if a = r.ask(t, osLine(opOSState, "")); a.Code != codeResultInvalid {
		t.Errorf("a bad name: %s", a.Code)
	}
}
