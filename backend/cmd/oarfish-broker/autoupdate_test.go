package main

import (
	"strings"
	"testing"
	"time"
)

// containers.auto_update needs no grant, so the plugins are its switch: both
// have to be on, looked at before anything starts (ADR 0031 M7).
func TestAutoUpdateNeedsThePlugins(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "containers", "host.read:containers", "container.read", "container.control", "container.deploy")
	writeFile(t, r.ledgerPath(), "", 0o600)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: "containers", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
		t.Fatal(err)
	}
	r.o.enginePrograms = []string{r.state}
	id := strings.Repeat("a", 64)
	line := `{"v":1,"op":"containers.auto_update","correlation_id":"` + testCID + `","plugin":"containers","engine":"podman","container":"` + id + `"}`
	set := `{"v":1,"op":"containers.auto_set","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"containers","engine":"podman","container":"` + id + `","auto":true}`
	for _, l := range []string{line, set} {
		if a := r.ask(t, l); a.Code != codePluginInactive {
			t.Fatalf("monitor off: %+v", a)
		}
	}
	// Nobody can pass a grant or an image to the update.
	for _, bad := range []string{
		strings.Replace(line, `"plugin"`, `"grant":"`+testGrant+`","plugin"`, 1),
		strings.Replace(line, `"plugin"`, `"image":"x","plugin"`, 1),
		strings.Replace(line, `"podman"`, `"docker"`, 1),
		strings.Replace(set, `"auto":true`, `"auto":"yes"`, 1),
	} {
		if a := r.ask(t, bad); a.Code != codeBadRequest {
			t.Errorf("accepted %s: %+v", bad, a)
		}
	}
	if n := len(r.runList()); n != 0 {
		t.Fatalf("%d workers started", n)
	}
	r.installActive(t, "monitor", "system.read")
	r.onRun = func(r *rig) {
		r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"containers.auto_update","class":"containers-deploy","code":"success","catalogue_version":42,"worker_version":"worker-34","refusal":"auto_not_allowed"}`+"\n")
	}
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Fatalf("update: %+v", a)
	}
	a := r.ask(t, `{"v":1,"op":"op.status","correlation_id":"`+otherOpCID+`","operation":"`+testCID+`"}`)
	if a.Operation == nil || !a.Operation.Done || a.Operation.Result != codeAutoNotAllowed {
		t.Fatalf("op.status: %+v %+v", a, a.Operation)
	}
}
