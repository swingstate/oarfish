package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The settings and the log of a container are content: they need the grant of
// the administration mode.
func TestContainerContent(t *testing.T) {
	id := strings.Repeat("a", 64)
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "containers", "host.read:containers", "container.read")
	writeFile(t, r.ledgerPath(), "", 0o600)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: "containers", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
		t.Fatal(err)
	}
	line := func(op, extra string) string {
		return `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `","plugin":"containers","engine":"podman","container":"` + id + `"` + extra + `}`
	}
	grant := `,"grant":"` + testGrant + `"`
	for _, ungranted := range []string{line(opContainersInspect, ""), line(opContainersLogs, `,"lines":100`)} {
		if a := r.ask(t, ungranted); a.Code == codeSuccess || a.Details != nil || a.Log != nil {
			t.Errorf("without a grant: %+v", a)
		}
	}
	if n := len(r.runList()); n != 0 {
		t.Fatalf("%d workers without a grant", n)
	}
	if a := r.ask(t, line(opContainersLogs, grant+`,"lines":101`)); a.Code != codeBadRequest {
		t.Errorf("lines: %+v", a)
	}
}

// Without a record of an unfinished update nothing runs; with one the worker
// is started, without a grant.
func TestContainersRecover(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "containers", "host.read:containers", "container.read", "container.deploy")
	writeFile(t, r.ledgerPath(), "", 0o600)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: "containers", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
		t.Fatal(err)
	}
	line := `{"v":1,"op":"containers.recover","correlation_id":"` + testCID + `","plugin":"containers","engine":"podman"}`
	record := r.o.stateDir + "/apps/installed/uptime-kuma.json"
	for _, path := range []string{r.o.stateDir + "/apps", r.o.stateDir + "/apps/installed"} {
		if err := os.Mkdir(path, 0o700); err != nil && !os.IsExist(err) {
			t.Fatal(err)
		}
	}
	writeFile(t, record, `{"step":"done"}`, 0o600)
	if a := r.ask(t, line); a.Code != codeSuccess || len(r.runList()) != 0 {
		t.Fatalf("done: %+v", a)
	}
	writeFile(t, record, `{"step":"running"}`, 0o600)
	if a := r.ask(t, line); a.Code != codeAccepted || len(r.runList()) != 1 {
		t.Fatalf("open: %+v, %d starts", a, len(r.runList()))
	}
}
