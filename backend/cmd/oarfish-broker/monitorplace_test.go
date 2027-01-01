package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const storeLine = `{"v":1,"op":"monitor.history_store","correlation_id":"` + testCID + `"}`

func placeLine(drive, folder string) string {
	d, _ := json.Marshal(drive)
	f, _ := json.Marshal(folder)
	return `{"v":1,"op":"monitor.place_set","correlation_id":"` + testCID + `","grant":"` + testGrant + `","drive":` + string(d) + `,"folder":` + string(f) + `}`
}

// monitorRig has the plugin active and a worker that answers with refusal and
// keeps the work it was given.
func monitorRig(t *testing.T, refusal *string, got *[]monitorWork) *rig {
	t.Helper()
	r := newRig(t)
	r.activate(t, pluginMonitor, "system.read")
	r.onRun = func(r *rig) {
		req := r.workerRequest(t)
		raw, _ := json.Marshal(req["monitor"])
		var w monitorWork
		if err := json.Unmarshal(raw, &w); err != nil {
			t.Fatal(err)
		}
		*got = append(*got, w)
		r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+req["op"].(string)+`","class":"monitor","code":"success","catalogue_version":40,"worker_version":"worker-34","refusal":"`+*refusal+`"}`+"\n")
	}
	return r
}

func TestMonitorPlaceIsKeptAndUsed(t *testing.T) {
	refusal, got := "none", []monitorWork{}
	r := monitorRig(t, &refusal, &got)
	// Nothing chosen: nothing to copy.
	if a := r.ask(t, storeLine); a.Code != codeSuccess || len(got) != 0 {
		t.Fatalf("system drive: %s %+v", a.Code, got)
	}
	if a := r.ask(t, placeLine("daten", "oarfish-monitoring")); a.Code != codeSuccess {
		t.Fatalf("set: %s", a.Code)
	}
	if a := r.ask(t, storeLine); a.Code != codeSuccess {
		t.Fatalf("store: %s", a.Code)
	}
	want := monitorWork{Drive: "daten", Folder: "oarfish-monitoring"}
	if len(got) != 2 || got[0] != want || got[1] != want {
		t.Fatalf("work %+v", got)
	}
	// Back to the system drive: the file of the old place goes, then no more.
	if a := r.ask(t, placeLine("", "")); a.Code != codeSuccess {
		t.Fatalf("back: %s", a.Code)
	}
	if want := (monitorWork{OldDrive: "daten", OldFolder: "oarfish-monitoring"}); len(got) != 3 || got[2] != want {
		t.Fatalf("work %+v", got)
	}
	if a := r.ask(t, storeLine); a.Code != codeSuccess || len(got) != 3 {
		t.Fatalf("after: %s %+v", a.Code, got)
	}
}

func TestMonitorPlaceRefusals(t *testing.T) {
	refusal, got := "none", []monitorWork{}
	r := monitorRig(t, &refusal, &got)
	for _, p := range [][2]string{{"daten", ""}, {"", "x"}, {"../x", "x"}, {"daten", ".."}, {"daten", "a/b"}, {"daten", ".hidden"}, {"daten", strings.Repeat("a", 65)}} {
		if a := r.ask(t, placeLine(p[0], p[1])); a.Code != codeBadRequest {
			t.Errorf("%q: %s", p, a.Code)
		}
	}
	if a := r.ask(t, strings.Replace(placeLine("daten", "x"), testGrant, strings.Repeat("b", 64), 1)); a.Code != codeAdminRequired {
		t.Errorf("without a grant: %s", a.Code)
	}
	if len(got) != 0 {
		t.Fatalf("workers started: %+v", got)
	}
	// A refused place is not kept.
	refusal = "place_taken"
	if a := r.ask(t, placeLine("daten", "x")); a.Code != codePlaceTaken {
		t.Fatalf("taken: %s", a.Code)
	}
	if p, err := r.broker.readMonitorPlace(); err != nil || p != (monitorPlace{}) {
		t.Fatalf("kept %+v %v", p, err)
	}
	off := newRig(t)
	for _, line := range []string{storeLine, placeLine("daten", "x")} {
		if a := off.ask(t, line); a.Code != codePluginInactive {
			t.Errorf("plugin off: %s", a.Code)
		}
	}
	if n := len(off.runList()); n != 0 {
		t.Errorf("%d workers started", n)
	}
}
