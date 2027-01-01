package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	checkLine    = `{"v":1,"op":"os.check","correlation_id":"` + testCID + `"}`
	ownCheckLine = `{"v":1,"op":"containers.own_check","correlation_id":"` + testCID + `","plugin":"containers","engine":"podman"}`
)

// os.check exists for the plugin monitor: off means off at the root side,
// before anything is started (ADR 0031 M6). It needs no grant.
func TestOSCheckNeedsThePlugin(t *testing.T) {
	r := newRig(t)
	if a := r.ask(t, checkLine); a.Code != codePluginInactive {
		t.Fatalf("not installed: %s", a.Code)
	}
	r.installActive(t, "monitor")
	if a := r.ask(t, checkLine); a.Code != codeCapabilityNotGranted {
		t.Fatalf("no capability: %s", a.Code)
	}
	r = newRig(t)
	r.installActive(t, "monitor", "system.read")
	writeFile(t, r.o.noPluginsPath, "", 0o644)
	if a := r.ask(t, checkLine); a.Code != codePluginsDisabled {
		t.Fatalf("emergency switch: %s", a.Code)
	}
	if err := os.Remove(r.o.noPluginsPath); err != nil {
		t.Fatal(err)
	}
	if n := len(r.runList()); n != 0 {
		t.Fatalf("%d workers started", n)
	}
	if a := r.ask(t, checkLine); a.Code != codeAccepted {
		t.Fatalf("check: %s", a.Code)
	}
	if runs := r.runList(); len(runs) != 1 || runs[0][len(runs[0])-1] != classOS {
		t.Errorf("runs %q", runs)
	}
}

func TestOSCheckAtMostOnceInTwelveHours(t *testing.T) {
	r := newRig(t)
	r.installActive(t, "monitor", "system.read")
	plan := func(at time.Time) {
		writeFile(t, filepath.Join(r.o.stateDir, osPlanFile),
			`{"v":1,"id":"`+strings.Repeat("c", 64)+`","checked_at":"`+at.UTC().Format(time.RFC3339)+`","refreshed_at":"","packages":[]}`, 0o644)
	}
	plan(r.now().Add(-11 * time.Hour))
	if a := r.ask(t, checkLine); a.Code != codeRateLimited || a.RetryAfterS < 3599 || a.RetryAfterS > 3601 {
		t.Fatalf("after 11 h: %s %d", a.Code, a.RetryAfterS)
	}
	if n := len(r.runList()); n != 0 {
		t.Fatalf("%d workers started", n)
	}
	// A plan dated in the future holds nothing back.
	plan(r.now().Add(time.Hour))
	if a := r.ask(t, checkLine); a.Code != codeAccepted {
		t.Fatalf("future: %s", a.Code)
	}
}

func TestOwnCheckNeedsBothPlugins(t *testing.T) {
	r := newRig(t)
	r.installActive(t, "containers", "host.read:containers", "container.read")
	if a := r.ask(t, ownCheckLine); a.Code != codePluginInactive {
		t.Fatalf("monitor off: %s", a.Code)
	}
	r.installActive(t, "monitor", "system.read")
	writeFile(t, r.ledgerPath(), "", 0o600)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: "containers", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
		t.Fatal(err)
	}
	if n := len(r.runList()); n != 0 {
		t.Fatalf("%d workers started", n)
	}
	answer := func(images string) {
		r.onRun = func(r *rig) {
			r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"containers.own_check","class":"containers-sizes","code":"success","catalogue_version":38,"worker_version":"worker-34","refusal":"none","own_images":`+images+"}\n")
		}
	}
	answer(`[{"name":"web","state":"newer"}]`)
	if a := r.ask(t, ownCheckLine); a.Code != codeSuccess || a.OwnImages == nil || len(*a.OwnImages) != 1 {
		t.Fatalf("check: %+v", a)
	}
	answer(`[{"name":"web","state":"rm -rf"}]`)
	if a := r.ask(t, ownCheckLine); a.Code != codeResultInvalid {
		t.Errorf("bad state: %s", a.Code)
	}
	if a := r.ask(t, ownCheckLine); a.Code != codeRateLimited {
		t.Errorf("third in a minute: %s", a.Code)
	}
}
