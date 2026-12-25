package main

import (
	"slices"
	"testing"
)

const appsLine = `{"v":1,"op":"apps.list_accept","correlation_id":"` + testCID + `"}` + "\n"

func appsResult(refusal string) string {
	return `{"v":1,"correlation_id":"` + testCID + `","op":"apps.list_accept","class":"apps-list","code":"success","catalogue_version":25,"worker_version":"worker-25","refusal":"` + refusal + `"}` + "\n"
}

// appsRig answers apps.list_accept with a worker that reports refusal.
func appsRig(t *testing.T, refusal string) *rig {
	r := newRig(t)
	r.onRun = func(r *rig) { r.putResult(t, testCID, appsResult(refusal)) }
	return r
}

func TestAppListAccept(t *testing.T) {
	r := appsRig(t, "none")
	if a := r.ask(t, appsLine); a.Code != codeSuccess {
		t.Fatalf("answer %+v", a)
	}
	if runs := r.runList(); len(runs) != 1 || !slices.Contains(runs[0], "oarfish-worker") && runs[0][len(runs[0])-1] != classAppsList {
		t.Errorf("runs %v", runs)
	}
	for _, c := range appListRefusals {
		if a := appsRig(t, string(c)).ask(t, appsLine); a.Code != c {
			t.Errorf("%s: answer %+v", c, a)
		}
	}
	// A refusal of another operation is no result of this one.
	if a := appsRig(t, "share_failed").ask(t, appsLine); a.Code != codeResultInvalid {
		t.Errorf("foreign refusal: %+v", a)
	}
	// The request has no argument.
	if a := r.ask(t, `{"v":1,"op":"apps.list_accept","correlation_id":"`+testCID+`","path":"/tmp"}`+"\n"); a.Code != codeBadRequest {
		t.Errorf("argument: %+v", a)
	}
}
