package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ownRig(t *testing.T, caps ...string) *rig {
	t.Helper()
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "containers", append([]string{"host.read:containers", "container.read"}, caps...)...)
	writeFile(t, r.ledgerPath(), "", 0o600)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: "containers", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
		t.Fatal(err)
	}
	r.o.enginePrograms = []string{r.state}
	return r
}

func ownLine(op, extra string) string {
	return `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"containers","engine":"podman"` + extra + `}`
}

// The operations with the socket are accepted and carry nothing a person wrote;
// what they carry by mistake is not read.
func TestOwnOverTheSocket(t *testing.T) {
	r := ownRig(t, capContainerCreate, capRegistries)
	if a := r.ask(t, ownLine(opOwnPlan, "")); a.Code != codeAccepted {
		t.Fatalf("plan: %+v", a)
	}
	for _, bad := range []string{
		ownLine(opOwnPlan, `,"image":"nginx"`), ownLine(opOwnPlan, `,"env":["A=b"]`), ownLine(opRegistrySet, `,"password":"x"`), ownLine(opOwnFolders, `,"path":"/etc"`),
		ownLine(opOwnCreate, ""), ownLine(opOwnCreate, `,"plan":"../../x"`),
		strings.Replace(ownLine(opOwnPlan, ""), `"podman"`, `"docker"`, 1),
	} {
		if a := r.ask(t, bad); a.Code != codeBadRequest {
			t.Errorf("%s: %+v", bad, a)
		}
	}
}

// Each operation needs its own right; the one for apps of the list is not enough.
func TestOwnCapabilities(t *testing.T) {
	r := ownRig(t, "container.control", "container.deploy")
	plan := `,"plan":"` + strings.Repeat("a", 64) + `"`
	for _, line := range []string{ownLine(opOwnPlan, ""), ownLine(opOwnFolders, ""), ownLine(opOwnCreate, plan), ownLine(opRegistrySet, ""),
		ownLine(opRegistryRemove, `,"id":"`+strings.Repeat("a", 32)+`"`)} {
		if a := r.ask(t, line); a.Code != codeCapabilityNotGranted {
			t.Errorf("%s: %+v", line, a)
		}
	}
}

func TestOwnCreate(t *testing.T) {
	r := ownRig(t, capContainerCreate)
	r.onRun = func(r *rig) {
		r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"containers.own_create","class":"containers-deploy","code":"success","catalogue_version":28,"worker_version":"worker-28","refusal":"image_arch_mismatch"}`+"\n")
	}
	if a := r.ask(t, ownLine(opOwnCreate, `,"plan":"`+strings.Repeat("a", 64)+`"`)); a.Code != codeAccepted {
		t.Fatalf("create: %+v", a)
	}
	a := r.ask(t, `{"v":1,"op":"op.status","correlation_id":"`+otherOpCID+`","operation":"`+testCID+`"}`)
	if a.Operation == nil || !a.Operation.Done || a.Operation.Result != codeImageArch || a.Operation.Name != opOwnCreate {
		t.Fatalf("op.status: %+v %+v", a, a.Operation)
	}
}

// The list names registry and user and never the token.
func TestRegistries(t *testing.T) {
	r := ownRig(t, capRegistries)
	id := strings.Repeat("a", 32)
	list := `{"v":1,"op":"containers.registry_list","correlation_id":"` + testCID + `","plugin":"containers","engine":"podman"}`
	if a := r.ask(t, list); a.Code != codeSuccess || a.Registries == nil || len(*a.Registries) != 0 {
		t.Fatalf("empty: %+v", a)
	}
	dir := filepath.Join(r.state, registriesDir)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, id+".json"), `{"registry":"ghcr.io","user":"someone","token":"tok-Unique-9137"}`, 0o600)
	a := r.ask(t, list)
	if a.Code != codeSuccess || len(*a.Registries) != 1 || (*a.Registries)[0] != (registryRow{ID: id, Registry: "ghcr.io", User: "someone"}) {
		t.Fatalf("list: %+v", a)
	}
	if b, _ := json.Marshal(a); strings.Contains(string(b), "Unique") {
		t.Errorf("the token is in the answer: %s", b)
	}
	remove := ownLine(opRegistryRemove, `,"id":"`+id+`"`)
	if a := r.ask(t, remove); a.Code != codeSuccess {
		t.Errorf("remove: %+v", a)
	}
	if a := r.ask(t, remove); a.Code != codeRegistryUnknown {
		t.Errorf("remove twice: %+v", a)
	}
}

func TestOwnRowForm(t *testing.T) {
	row := containerRow{ID: strings.Repeat("a", 64), Name: "oarfish-own-web", State: "running", Own: "web", Port: 53000}
	for name, c := range map[string]struct {
		change func(*containerRow)
		ok     bool
	}{
		"own":            {func(*containerRow) {}, true},
		"port below":     {func(r *containerRow) { r.Port = 80 }, false},
		"and a template": {func(r *containerRow) { r.Template = "pihole" }, false},
		"name":           {func(r *containerRow) { r.Own = "../x" }, false},
		"foreign":        {func(r *containerRow) { r.Own = "" }, false},
	} {
		x := row
		c.change(&x)
		if l := (&containerList{Rows: []containerRow{x}}); l.valid() != c.ok {
			t.Errorf("%s: %v", name, !c.ok)
		}
	}
}
