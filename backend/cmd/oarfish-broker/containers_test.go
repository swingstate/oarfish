package main

import (
	"strings"
	"testing"
	"time"
)

func TestContainersOperations(t *testing.T) {
	id := strings.Repeat("a", 64)
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "containers", "host.read:containers", "container.read", "container.control")
	list := `{"v":1,"op":"containers.list","correlation_id":"` + testCID + `","plugin":"containers","engine":"podman"}`
	start := `{"v":1,"op":"containers.start","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"containers","engine":"podman","container":"` + id + `"}`
	if a := r.ask(t, list); a.Code != codeHostNotManaged {
		t.Fatalf("no engine: %+v", a)
	}
	writeFile(t, r.ledgerPath(), "", 0o600)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: "containers", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
		t.Fatal(err)
	}
	result := func(op, extra string) {
		r.onRun = func(r *rig) {
			r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+op+`","class":"containers","code":"success","catalogue_version":12,"worker_version":"worker-12"`+extra+"}\n")
		}
	}
	result(opContainersList, `,"refusal":"none","containers":{"rows":[{"id":"`+id+`","name":"web","image":"x","state":"exited"}],"more":false}`)
	if a := r.ask(t, list); a.Code != codeSuccess || a.Containers == nil || len(a.Containers.Rows) != 1 {
		t.Fatalf("list: %+v", a)
	}
	result(opContainersList, `,"refusal":"none","containers":{"rows":[{"id":"x","name":"","image":"","state":"exited"}],"more":false}`)
	if a := r.ask(t, list); a.Code != codeResultInvalid {
		t.Errorf("bad row: %+v", a)
	}
	result(opContainersStart, `,"refusal":"container_gone"`)
	if a := r.ask(t, start); a.Code != codeContainerGone {
		t.Errorf("gone: %+v", a)
	}
	for range stepsPerContainer - 1 {
		r.ask(t, start)
	}
	if a := r.ask(t, start); a.Code != codeRateLimited {
		t.Errorf("same container too often: %+v", a)
	}
	for _, bad := range []string{strings.Replace(start, id, "web", 1), strings.Replace(list, `"podman"`, `"docker"`, 1)} {
		if a := r.ask(t, bad); a.Code != codeBadRequest {
			t.Errorf("accepted %s: %+v", bad, a)
		}
	}
}
