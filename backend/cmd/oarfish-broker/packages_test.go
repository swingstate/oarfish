package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	planID     = strings.Repeat("a", 64)
	absentID   = strings.Repeat("b", 64)
	goodPlan   = `{"id":"` + planID + `","distribution":"debian trixie","packages":[{"name":"iptables","version":"1.8.11-2","upgrade":false},{"name":"tailscale","version":"1.106.6","upgrade":false}],"download_bytes":37879594,"installed_kib":73926,"free_bytes":1073741824}`
	otherOpCID = "fedcba9876543210"
)

// packageLine is the request of the operation as the core writes it.
func packageLine(op string) string {
	s := `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"tailscale"`
	switch op {
	case opTailscaleInstall:
		s += `,"plan":"` + planID + `","preflight":"` + absentID + `"`
	case opTailscaleRemove, opTailscalePurge:
		s += `,"preflight":"` + foreignID + `"`
	}
	return s + "}"
}

func statusOfOperation(cid string) string {
	return `{"v":1,"op":"op.status","correlation_id":"` + otherOpCID + `","operation":"` + cid + `"}`
}

func packageResult(op, result, refusal, plan string) string {
	s := `{"v":1,"correlation_id":"` + testCID + `","op":"` + op + `","class":"packages","code":"` + result + `","catalogue_version":4,"worker_version":"worker-4","refusal":"` + refusal + `"`
	if plan != "" {
		s += `,"plan":` + plan
	}
	return s + "}\n"
}

// pkgRig has the plugin installed, active and granted both package
// capabilities.
func pkgRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "tailscale", "host.read:network", "tailscale.read", capPackageInstall, capPackageRemove)
	return r
}

// managed puts Oarfish's entry of an installed package into the ledger.
func (r *rig) managed(t *testing.T) { r.entry(t, hostManaged) }

func (r *rig) entry(t *testing.T, state hostState) {
	t.Helper()
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: tailscaleRef, State: string(state), CID: testCID, Plugin: "tailscale", Time: "2026-12-18T10:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
}

// finishes lets the worker answer at once. A plan with refusal "none" gets
// goodPlan unless another is given.
func (r *rig) finishes(t *testing.T, op, refusal, plan string) {
	if op == opTailscalePlan && refusal == refusalNone && plan == "" {
		plan = goodPlan
	}
	r.onRun = func(r *rig) { r.putResult(t, testCID, packageResult(op, resultSuccess, refusal, plan)) }
}

func (r *rig) operation(t *testing.T) operationState {
	t.Helper()
	a := r.ask(t, statusOfOperation(testCID))
	if a.Code != codeSuccess || a.Operation == nil {
		t.Fatalf("op.status: %+v", a)
	}
	return *a.Operation
}

func TestPackagePlan(t *testing.T) {
	r := pkgRig(t)
	runs := len(r.runList())
	r.finishes(t, opTailscalePlan, refusalNone, "")
	if a := r.ask(t, packageLine(opTailscalePlan)); a.Code != codeAccepted {
		t.Fatalf("%+v", a)
	}
	if req := r.workerRequest(t); req["op"] != "tailscale.plan" || len(req) != 4 {
		t.Errorf("request %v", req)
	}
	class, _ := lookupClass(classPackages)
	if args := r.runList()[runs]; !slices.Equal(args, workerArgv(class)) {
		t.Errorf("argv %q", args)
	}
	st := r.operation(t)
	if !st.Done || st.Result != codeSuccess || st.Name != opTailscalePlan || st.Plan == nil || st.Plan.ID != planID || len(st.Plan.Packages) != 2 || st.Step != 3 || st.Steps != 3 {
		t.Fatalf("%+v", st)
	}
	// Asked again it answers the same, and only one end is recorded.
	r.operation(t)
	if got := opLines(r, t, opTailscalePlan); !slices.Equal(got, []string{"started", "success"}) {
		t.Errorf("record %v", got)
	}
	if got := opLines(r, t, opOperationStatus); len(got) != 0 {
		t.Errorf("record of op.status %v", got)
	}
	if len(r.ledger(t)) != 0 {
		t.Error("a plan wrote the ledger")
	}
}

// TestPackageRunning: while the worker runs the operation is not done, the
// step is one of the fixed words, and no other package operation, use or
// restart goes in between.
func TestPackageRunning(t *testing.T) {
	r := pkgRig(t)
	unit := workerUnit(classPackages)
	r.onRun = func(r *rig) {
		r.setActive(unit, true)
		writeFile(t, filepath.Join(r.resultsDir(), testCID+".phase"), "installing", 0o600)
	}
	if a := r.ask(t, packageLine(opTailscaleInstall)); a.Code != codeAccepted {
		t.Fatalf("%+v", a)
	}
	if req := r.workerRequest(t); req["plan"] != planID || req["preflight"] != absentID || len(req) != 6 {
		t.Errorf("request %v", req)
	}
	st := r.operation(t)
	if st.Done || st.Phase != "installing" || st.Step != 4 || st.Steps != 5 || st.Result != "" {
		t.Fatalf("%+v", st)
	}
	writeFile(t, filepath.Join(r.resultsDir(), testCID+".phase"), "<b>rm</b>", 0o600)
	if st := r.operation(t); st.Phase != "" || st.Step != 0 {
		t.Errorf("a word outside the list: %+v", st)
	}
	r.packageAt = nil
	for _, line := range []string{packageLine(opTailscalePlan), useLine(testGrant), power(opSystemReboot)} {
		a := r.ask(t, strings.Replace(line, testCID, otherOpCID, 1))
		if a.Code != codeOSBusy && a.Code != codeBusy {
			t.Errorf("%s: %+v", line, a)
		}
	}
	// The worker ends; the broker finds its result.
	r.setActive(unit, false)
	writeFile(t, r.o.ownSourcePath, "deb\n", 0o644)
	r.putResult(t, testCID, packageResult(opTailscaleInstall, resultSuccess, refusalNone, ""))
	if st := r.operation(t); !st.Done || st.Result != codeSuccess {
		t.Fatalf("%+v", st)
	}
	e := r.ledger(t)
	if len(e) != 1 || e[0].State != "managed" || e[0].Ref != "tailscale" || e[0].Kind != "package" || e[0].Plugin != "tailscale" || e[0].CID != testCID {
		t.Fatalf("ledger %+v", e)
	}
}

// TestPackageLedger: what the ledger holds after each end.
func TestPackageLedger(t *testing.T) {
	for _, c := range []struct {
		name    string
		op      string
		result  string // "" writes no result file
		refusal string
		source  bool // Oarfish's source file is there afterwards
		program bool // the vendor's program is there afterwards
		end     code
		entry   bool
	}{
		{"installed", opTailscaleInstall, "success", "none", true, true, codeSuccess, true},
		{"half installed", opTailscaleInstall, "success", "partial", true, true, codePartial, true},
		{"nothing installed", opTailscaleInstall, "success", "package_install_failed", false, false, codePackageInstallFailed, false},
		{"plan changed", opTailscaleInstall, "success", "plan_changed", false, false, codePlanChanged, false},
		{"foreign meanwhile", opTailscaleInstall, "success", "host_foreign_present", false, true, codeHostForeignPresent, false},
		{"crash after the package", opTailscaleInstall, "", "", true, true, codeEndedWithoutResult, true},
		{"crash after the source only", opTailscaleInstall, "", "", true, false, codeEndedWithoutResult, false},
		{"crash before it", opTailscaleInstall, "", "", false, false, codeEndedWithoutResult, false},
		{"worker failed", opTailscaleInstall, "failed", "none", true, true, codeJobFailed, true},
		{"removed", opTailscaleRemove, "success", "none", false, false, codeSuccess, false},
		{"removal failed", opTailscaleRemove, "failed", "none", true, true, codeJobFailed, true},
		{"crash during removal, program gone", opTailscaleRemove, "", "", true, false, codeEndedWithoutResult, false},
		{"crash during removal, program there", opTailscaleRemove, "", "", true, true, codeEndedWithoutResult, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := pkgRig(t)
			if c.op == opTailscaleRemove {
				r.managed(t)
			}
			r.onRun = func(r *rig) {
				if c.source {
					writeFile(t, r.o.ownSourcePath, "deb\n", 0o644)
				}
				if !c.program {
					os.Remove(r.o.vendorPrograms[0])
				}
				if c.result != "" {
					r.putResult(t, testCID, packageResult(c.op, c.result, c.refusal, ""))
				}
			}
			if a := r.ask(t, packageLine(c.op)); a.Code != codeAccepted {
				t.Fatalf("%+v", a)
			}
			if st := r.operation(t); !st.Done || st.Result != c.end {
				t.Fatalf("%+v", st)
			}
			if got := len(r.ledger(t)) == 1; got != c.entry {
				t.Errorf("entry %v, want %v", got, c.entry)
			}
			if got := opLines(r, t, c.op); !slices.Equal(got, []string{"started", string(c.end)}) {
				t.Errorf("record %v", got)
			}
		})
	}
}

// TestPackageRefusals: what the broker refuses itself, before a worker.
func TestPackageRefusals(t *testing.T) {
	refused := func(t *testing.T, r *rig, op string, want code) {
		t.Helper()
		runs := len(r.runList())
		if a := r.ask(t, packageLine(op)); a.Code != want {
			t.Errorf("%s: %+v, want %s", op, a, want)
		}
		if len(r.runList()) != runs {
			t.Errorf("%s: a worker ran", op)
		}
	}
	r := pkgRig(t)
	refused(t, r, opTailscaleRemove, codeHostNotManaged)
	r.managed(t)
	refused(t, r, opTailscalePlan, codeAlreadyInState)
	refused(t, r, opTailscaleInstall, codeAlreadyInState)
	r.entry(t, hostInUse)
	refused(t, r, opTailscaleRemove, codeHostNotManaged)
	writeFile(t, r.ledgerPath(), "{", 0o600)
	refused(t, r, opTailscalePlan, codeHostUnknown)

	r = newRig(t)
	refused(t, r, opTailscalePlan, codePluginInactive)
	r.installActive(t, "tailscale", "host.read:network", "tailscale.read")
	for _, op := range []string{opTailscalePlan, opTailscaleInstall} {
		refused(t, r, op, codeCapabilityNotGranted)
	}
	r.managed(t)
	refused(t, r, opTailscaleRemove, codeCapabilityNotGranted)
	for _, op := range []string{opTailscalePlan, opTailscaleInstall, opTailscaleRemove} {
		r := pkgRig(t)
		if op == opTailscaleRemove {
			r.managed(t)
		}
		if a := r.ask(t, strings.Replace(packageLine(op), testGrant, strings.Repeat("c", 64), 1)); a.Code != codeAdminRequired {
			t.Errorf("%s with another grant: %+v", op, a)
		}
	}

	r = pkgRig(t)
	writeFile(t, r.o.noPluginsPath, "", 0o644)
	refused(t, r, opTailscalePlan, codePluginsDisabled)
}

// TestPackageSpacing: the same operation at most once a minute; another one
// is not held back by it.
func TestPackageSpacing(t *testing.T) {
	r := pkgRig(t)
	r.finishes(t, opTailscalePlan, refusalNone, "")
	if a := r.ask(t, packageLine(opTailscalePlan)); a.Code != codeAccepted {
		t.Fatalf("%+v", a)
	}
	os.Remove(filepath.Join(r.requestsDir(), testCID+".json"))
	os.Remove(filepath.Join(r.resultsDir(), testCID+".json"))
	r.clock.add(59 * time.Second)
	if a := r.ask(t, packageLine(opTailscalePlan)); a.Code != codeRateLimited || a.RetryAfterS != 1 {
		t.Errorf("%+v", a)
	}
	r.clock.add(time.Second)
	if a := r.ask(t, packageLine(opTailscalePlan)); a.Code != codeAccepted {
		t.Errorf("after a minute: %+v", a)
	}
}

// TestPackageLost: an operation whose worker could not start, an unreadable
// operation file and an unknown id.
func TestPackageLost(t *testing.T) {
	r := pkgRig(t)
	r.runExit = 1
	if a := r.ask(t, packageLine(opTailscalePlan)); a.Code != codeInternal {
		t.Fatalf("%+v", a)
	}
	if st := r.operation(t); !st.Done || st.Result != codeInternal {
		t.Errorf("%+v", st)
	}
	if a := r.ask(t, statusOfOperation(otherOpCID)); a.Code != codeOperationNotFound {
		t.Errorf("%+v", a)
	}
	writeFile(t, filepath.Join(r.o.stateDir, operationFile), "{}", 0o600)
	if a := r.ask(t, statusOfOperation(testCID)); a.Code != codeInternal {
		t.Errorf("%+v", a)
	}
	r.runExit, r.packageAt = 0, nil
	if a := r.ask(t, packageLine(opTailscalePlan)); a.Code != codeOSBusy {
		t.Errorf("unreadable state counts as running: %+v", a)
	}
}

// TestRemovedByHand: an entry whose object is gone is dropped with a note.
func TestRemovedByHand(t *testing.T) {
	r := pkgRig(t)
	for _, state := range []hostState{hostManaged, hostInUse} {
		r.entry(t, state)
		ask := func() int {
			a := r.ask(t, `{"v":1,"op":"host.ledger","correlation_id":"`+testCID+`"}`)
			if a.Code != codeSuccess || a.Ledger == nil {
				t.Fatalf("%+v", a)
			}
			return len(*a.Ledger)
		}
		if ask() != 1 {
			t.Fatalf("%s: dropped although the program is there", state)
		}
		os.Remove(r.o.vendorPrograms[0])
		if ask() != 0 {
			t.Fatalf("%s: kept although the program is gone", state)
		}
		writeFile(t, r.o.vendorPrograms[0], "", 0o755)
	}
}

// TestPlanResult: the plan of the worker is input.
func TestPlanResult(t *testing.T) {
	if _, err := decodePlan([]byte(goodPlan), tailscaleRef); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"a name with a space":     strings.Replace(goodPlan, `"iptables"`, `"ip tables"`, 1),
		"a version with a tag":    strings.Replace(goodPlan, `"1.106.6"`, `"<b>"`, 1),
		"another distribution":    strings.Replace(goodPlan, "debian trixie", "debian sid", 1),
		"a short id":              strings.Replace(goodPlan, planID, "abc", 1),
		"no vendor package":       strings.Replace(goodPlan, `"name":"tailscale"`, `"name":"other"`, 1),
		"a member more":           strings.Replace(goodPlan, `"upgrade":false`, `"upgrade":false,"url":"x"`, 1),
		"a member less":           strings.Replace(goodPlan, `,"free_bytes":1073741824`, ``, 1),
		"a member of the package": strings.Replace(goodPlan, `,"upgrade":false`, ``, 1),
		"a negative size":         strings.Replace(goodPlan, `37879594`, `-1`, 1),
		"no packages":             `{"id":"` + planID + `","distribution":"debian trixie","packages":[],"download_bytes":1,"installed_kib":1,"free_bytes":1}`,
		"not an object":           `[1]`,
	} {
		if p, err := decodePlan([]byte(bad), tailscaleRef); err == nil {
			t.Errorf("%s: accepted %+v", name, p)
		}
	}
	// The plan is there exactly when the worker refused nothing, and a refusal
	// outside the operation's list is no result.
	for name, body := range map[string]string{
		"plan and refusal":   packageResult(opTailscalePlan, "success", "os_busy", goodPlan),
		"no plan":            packageResult(opTailscalePlan, "success", "none", ""),
		"foreign refusal":    packageResult(opTailscalePlan, "success", "plan_changed", ""),
		"unknown refusal":    packageResult(opTailscalePlan, "success", "nope", ""),
		"plan of an install": packageResult(opTailscaleInstall, "success", "none", goodPlan),
	} {
		op := opTailscalePlan
		if name == "plan of an install" {
			op = opTailscaleInstall
		}
		if _, err := decodeResult([]byte(body), testCID, op, classPackages); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	var st operationState
	if b, _ := json.Marshal(st); strings.Contains(string(b), "plan") {
		t.Errorf("empty state %s", b)
	}
}
