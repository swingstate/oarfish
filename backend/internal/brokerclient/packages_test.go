package brokerclient

import (
	"context"
	"strings"
	"testing"
)

const (
	planA   = "0000000000000000000000000000000000000000000000000000000000000001"
	planDoc = `{"id":"` + planA + `","distribution":"debian trixie","packages":[{"name":"tailscale","version":"1.106.6","upgrade":false}],"download_bytes":1,"installed_kib":2,"free_bytes":3}`
)

func TestPackageRequests(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"accepted"}`+"\n"))
	c := client(f.path)
	ctx := context.Background()
	for _, got := range []Code{
		c.TailscalePackage(ctx, PackagePlanAction, "", "", testGrant, hostCID),
		c.TailscalePackage(ctx, PackageInstallAction, planA, preflightA, testGrant, hostCID),
		c.TailscalePackage(ctx, PackageRemoveAction, "", preflightA, testGrant, hostCID),
	} {
		if got != CodeAccepted {
			t.Fatal(got)
		}
	}
	head := func(op string) string {
		return `{"v":1,"op":"` + op + `","correlation_id":"` + hostCID + `","grant":"` + testGrant + `","plugin":"tailscale"`
	}
	want := []string{
		head("tailscale.plan") + "}\n",
		head("tailscale.install") + `,"plan":"` + planA + `","preflight":"` + preflightA + `"}` + "\n",
		head("tailscale.remove") + `,"preflight":"` + preflightA + `"}` + "\n",
	}
	for i, w := range want {
		if f.lines[i] != w {
			t.Errorf("request %q, want %q", f.lines[i], w)
		}
	}
	// Nothing but ids leaves the core.
	for name, got := range map[string]Code{
		"no grant":             c.TailscalePackage(ctx, PackagePlanAction, "", "", "x", hostCID),
		"plan with a plan id":  c.TailscalePackage(ctx, PackagePlanAction, planA, "", testGrant, hostCID),
		"install without plan": c.TailscalePackage(ctx, PackageInstallAction, "", preflightA, testGrant, hostCID),
		"a package name":       c.TailscalePackage(ctx, PackageInstallAction, "tailscale", preflightA, testGrant, hostCID),
		"remove without facts": c.TailscalePackage(ctx, PackageRemoveAction, "", "", testGrant, hostCID),
		"another action":       c.TailscalePackage(ctx, "upgrade", "", preflightA, testGrant, hostCID),
	} {
		if got != CodeInternal {
			t.Errorf("%s: %s", name, got)
		}
	}
	if len(f.lines) != 3 {
		t.Errorf("%d requests", len(f.lines))
	}
}

func TestPackageAnswers(t *testing.T) {
	for raw, want := range map[string]Code{
		`{"v":1,"code":"os_busy"}`:                         CodeOSBusy,
		`{"v":1,"code":"rate_limited","retry_after_s":60}`: CodeRateLimited,
		`{"v":1,"code":"success"}`:                         CodeInternal,
		`{"v":1,"code":"wrong_password"}`:                  CodeInternal,
		`{"v":1,"code":"accepted","url":"x"}`:              CodeInternal,
		`{"v":2,"code":"accepted"}`:                        CodeInternal,
	} {
		f := newFakeBroker(t, answering(raw+"\n"))
		if got := client(f.path).TailscalePackage(context.Background(), PackagePlanAction, "", "", testGrant, hostCID); got != want {
			t.Errorf("%s: %s", raw, got)
		}
	}
}

func TestOperationStatus(t *testing.T) {
	running := `{"name":"tailscale.install","done":false,"phase":"installing","step":4,"steps":5}`
	done := `{"name":"tailscale.plan","done":true,"phase":"","step":3,"steps":3,"result":"success","plan":` + planDoc + `}`
	ask := func(member, code string) (Operation, Code) {
		raw := `{"v":1,"code":"` + code + `"`
		if member != "" {
			raw += `,"operation":` + member
		}
		f := newFakeBroker(t, answering(raw+"}\n"))
		return client(f.path).OperationStatus(context.Background(), hostCID, "fedcba9876543210")
	}
	if o, code := ask(running, "success"); code != CodeSuccess || o.Phase != "installing" || o.Done || o.Step != 4 {
		t.Errorf("running: %+v %s", o, code)
	}
	if o, code := ask(done, "success"); code != CodeSuccess || !o.Done || o.Plan == nil || o.Plan.ID != planA {
		t.Errorf("done: %+v %s", o, code)
	}
	if _, code := ask("", "operation_not_found"); code != CodeOperationNotFound {
		t.Error(code)
	}
	for name, member := range map[string]string{
		"another name":         strings.Replace(running, "tailscale.install", "os.upgrade", 1),
		"another word":         strings.Replace(running, "installing", "<b>", 1),
		"step past the end":    strings.Replace(running, `"step":4`, `"step":9`, 1),
		"done without result":  strings.Replace(running, "false", "true", 1),
		"unknown result":       strings.Replace(done, `"result":"success"`, `"result":"nope"`, 1),
		"plan without success": strings.Replace(done, `"result":"success"`, `"result":"os_busy"`, 1),
		"a name in the plan":   strings.Replace(done, `"name":"tailscale","version"`, `"name":"a b","version"`, 1),
		"a member more":        strings.Replace(running, `"steps":5`, `"steps":5,"output":"x"`, 1),
		"no answer member":     "",
	} {
		if o, code := ask(member, "success"); code != CodeInternal {
			t.Errorf("%s: %+v %s", name, o, code)
		}
	}
	if _, code := client("/nonexistent").OperationStatus(context.Background(), "x", hostCID); code != CodeInternal {
		t.Error("an id of another form was sent")
	}
}

// FuzzDecodeOperation: what the broker answers is input. Nothing panics, and
// what is accepted holds its bounds.
func FuzzDecodeOperation(f *testing.F) {
	f.Add([]byte(`{"name":"tailscale.install","done":false,"phase":"installing","step":4,"steps":5}`))
	f.Add([]byte(`{"name":"tailscale.plan","done":true,"phase":"","step":3,"steps":3,"result":"success","plan":` + planDoc + `}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		o, ok := decodeOperation(raw)
		if !ok {
			return
		}
		if o.Step > o.Steps || o.Plan != nil && (len(o.Plan.Packages) > 16 || len(o.Plan.ID) != 64) {
			t.Fatalf("accepted %+v", o)
		}
	})
}
