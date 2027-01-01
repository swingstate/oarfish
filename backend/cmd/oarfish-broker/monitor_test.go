package main

import (
	"encoding/json"
	"testing"
	"time"
)

// TestExistingOperationsWithMonitorOff pins the corrected rule of ADR 0031
// M6 and D-C191 (amended in place on 2027-01-01): only the operations that
// exist for the plugin monitor (os.check, containers.auto_set,
// containers.auto_update) are refused while the plugin is off. The existing
// operations keep their own rules, so the pages Apps and Speicher keep
// working while monitor is off: storage.health and apps.list_accept answer
// by their own policy, containers.list by the gate of the containers
// plugin. None of the three may consult the state of monitor, in any of its
// states: not installed, installed but inactive, or active without a
// granted capability.
func TestExistingOperationsWithMonitorOff(t *testing.T) {
	// setMonitor puts the registry of monitor into one of its off states
	// ("absent", "inactive") or into the state "active" without a capability.
	setMonitor := func(t *testing.T, r *rig, state string) {
		t.Helper()
		if state == "absent" {
			return
		}
		body, _ := json.Marshal(registryEntry{Schema: registrySchema, ID: "monitor", Active: state == "active",
			Granted: []string{}, Changed: "2026-01-02T03:04:05Z", CID: testCID})
		r.putRegistry(t, "monitor", string(body)+"\n")
	}
	for _, state := range []string{"absent", "inactive", "active"} {
		t.Run("storage.health monitor "+state, func(t *testing.T) {
			s := storageRig(t)
			setMonitor(t, s.rig, state)
			if a := s.ask(t, s.line(opStorageHealth, "")); a.Code != codeSuccess {
				t.Fatalf("monitor %s: %+v", state, a)
			}
		})
		t.Run("apps.list_accept monitor "+state, func(t *testing.T) {
			r := appsRig(t, "none")
			setMonitor(t, r, state)
			if a := r.ask(t, appsLine); a.Code != codeSuccess {
				t.Fatalf("monitor %s: %+v", state, a)
			}
		})
		t.Run("containers.list monitor "+state, func(t *testing.T) {
			list := `{"v":1,"op":"containers.list","correlation_id":"` + testCID + `","plugin":"containers","engine":"podman"}`
			// Its own rule, unchanged by monitor: without the containers
			// plugin the broker refuses, with it the list runs.
			off := newRig(t)
			setMonitor(t, off, state)
			if a := off.ask(t, list); a.Code != codePluginInactive {
				t.Fatalf("containers off, monitor %s: %+v", state, a)
			}
			on := newRig(t)
			setMonitor(t, on, state)
			on.installActive(t, "containers", "host.read:containers", "container.read", "container.control")
			writeFile(t, on.ledgerPath(), "", 0o600)
			if err := on.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
				CID: testCID, Plugin: "containers", Time: on.now().UTC().Format(time.RFC3339)}}); err != nil {
				t.Fatal(err)
			}
			on.onRun = func(r *rig) {
				r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"containers.list","class":"containers","code":"success","catalogue_version":35,"worker_version":"worker-34","refusal":"none","containers":{"rows":[],"more":false}}`+"\n")
			}
			if a := on.ask(t, list); a.Code != codeSuccess {
				t.Fatalf("containers on, monitor %s: %+v", state, a)
			}
		})
	}
}
