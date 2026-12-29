package main

import (
	"os"
	"path/filepath"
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
			r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+op+`","class":"containers","code":"success","catalogue_version":35,"worker_version":"worker-34"`+extra+"}\n")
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
	// The sizes come from their own class, for Podman only.
	sizes := strings.Replace(list, "containers.list", "containers.sizes", 1)
	sized := func(row string) {
		r.onRun = func(r *rig) {
			r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"containers.sizes","class":"containers-sizes","code":"success","catalogue_version":35,"worker_version":"worker-34","refusal":"none","sizes":[`+row+"]}\n")
		}
	}
	sized(`{"id":"` + id + `","app_kib":10,"data_kib":0,"folder":"/mnt/daten/oarfish-apps/syncthing"}`)
	if a := r.ask(t, sizes); a.Code != codeSuccess || a.Sizes == nil || len(*a.Sizes) != 1 || (*a.Sizes)[0].DataKiB == nil {
		t.Errorf("sizes: %+v", a)
	}
	for _, bad := range []string{`"app_kib":-1`, `"app_kib":1,"image_kib":-1`, `"app_kib":1,"version":"` + strings.Repeat("x", 200) + `"`, `"app_kib":1,"folder":"/etc/oarfish-apps/x"`, `"app_kib":1,"folder":"/srv/oarfish-apps/../x"`} {
		sized(`{"id":"` + id + `",` + bad + `}`)
		if a := r.ask(t, sizes); a.Code != codeResultInvalid {
			t.Errorf("bad size %s: %+v", bad, a)
		}
	}
	if a := r.ask(t, strings.Replace(sizes, `"podman"`, `"docker"`, 1)); a.Code != codeBadRequest {
		t.Errorf("sizes of docker: %+v", a)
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
	for _, bad := range []string{strings.Replace(start, id, "web", 1), strings.Replace(list, `"podman"`, `"containerd"`, 1)} {
		if a := r.ask(t, bad); a.Code != codeBadRequest {
			t.Errorf("accepted %s: %+v", bad, a)
		}
	}

	// Docker: nothing before the confirmed use; then the other class.
	docker := strings.Replace(list, `"podman"`, `"docker"`, 1)
	if a := r.ask(t, docker); a.Code != codeHostUseNotConfirmed {
		t.Fatalf("docker unconfirmed: %+v", a)
	}
	use := `{"v":1,"op":"containers.engine_use","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"containers","engine":"docker","preflight":"` + foreignID + `"}`
	root := func(op, extra string) {
		r.onRun = func(r *rig) {
			r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+op+`","class":"containers-root","code":"success","catalogue_version":35,"worker_version":"worker-34"`+extra+"}\n")
		}
	}
	root(opContainersUse, `,"refusal":"none"`)
	if a := r.ask(t, use); a.Code != codeSuccess {
		t.Fatalf("use: %+v", a)
	}
	if i := packageEntry(r.ledger(t), dockerRef); i < 0 || r.ledger(t)[i].State != string(hostInUse) {
		t.Fatalf("ledger %+v", r.ledger(t))
	}
	if a := r.ask(t, use); a.Code != codeAlreadyInState {
		t.Errorf("use twice: %+v", a)
	}
	root(opContainersList, `,"refusal":"none","containers":{"rows":[],"more":false}`)
	r.o.dockerPrograms = []string{r.state}
	if a := r.ask(t, docker); a.Code != codeSuccess {
		t.Errorf("docker list: %+v", a)
	}
}

// A deploy is accepted, followed with op.status and leaves the ledger alone;
// a choice outside the closed lists is not read.
func TestContainersDeploy(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "containers", "host.read:containers", "container.read", "container.control", "container.deploy")
	writeFile(t, r.ledgerPath(), "", 0o600)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: "containers", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
		t.Fatal(err)
	}
	r.o.enginePrograms = []string{r.state}
	deploy := `{"v":1,"op":"containers.deploy","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"containers","engine":"podman","deploy":{"template":"excalidraw","port":8080,"log_mb":5,"min_free_gb":2}}`
	for _, bad := range []string{
		strings.Replace(deploy, `"excalidraw"`, `"nginx"`, 1),
		strings.Replace(deploy, `8080`, `80`, 1),
		strings.Replace(deploy, `"log_mb":5`, `"log_mb":7`, 1),
		strings.Replace(deploy, `"min_free_gb":2`, `"min_free_gb":2,"image":"x"`, 1),
		strings.Replace(deploy, `"min_free_gb":2`, `"min_free_gb":2,"place":"../srv"`, 1),
		strings.Replace(deploy, `"min_free_gb":2`, `"min_free_gb":2,"place":""`, 1),
		strings.Replace(deploy, `"podman"`, `"docker"`, 1),
	} {
		if a := r.ask(t, bad); a.Code != codeBadRequest {
			t.Errorf("accepted %s: %+v", bad, a)
		}
	}
	r.onRun = func(r *rig) {
		r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"containers.deploy","class":"containers-deploy","code":"success","catalogue_version":35,"worker_version":"worker-34","refusal":"image_download_failed"}`+"\n")
	}
	if a := r.ask(t, deploy); a.Code != codeAccepted {
		t.Fatalf("deploy: %+v", a)
	}
	a := r.ask(t, `{"v":1,"op":"op.status","correlation_id":"`+otherOpCID+`","operation":"`+testCID+`"}`)
	if a.Operation == nil || !a.Operation.Done || a.Operation.Result != codeImageDownload || a.Operation.Name != opContainersDeploy {
		t.Fatalf("op.status: %+v %+v", a, a.Operation)
	}
	// The request may hold a password: only its name stays, so that the id is
	// not used again.
	if data, err := os.ReadFile(filepath.Join(r.requestsDir(), testCID+".json")); err != nil || len(data) != 0 {
		t.Errorf("request after the end: %d bytes, %v", len(data), err)
	}
	if l := r.ledger(t); len(l) != 1 || l[0].Ref != podmanRef {
		t.Errorf("ledger %+v", l)
	}
}

// Safebucket takes the address and the first account, and only it does.
func TestDecodeDeployAccount(t *testing.T) {
	const base = `{"template":"safebucket","port":8080,"log_mb":5,"min_free_gb":2`
	const account = `,"host":"192.0.2.7","email":"me@example.org","password":"a-long-password"`
	if c, ok := decodeDeploy([]byte(base + account + `}`)); !ok || c.Password != "a-long-password" {
		t.Fatal("refused", c)
	}
	for _, bad := range []string{
		base + `}`,
		base + strings.Replace(account, "a-long-password", "short", 1) + `}`,
		base + strings.Replace(account, "192.0.2.7", "a b", 1) + `}`,
		strings.Replace(base, "safebucket", "excalidraw", 1) + account + `}`,
	} {
		if _, ok := decodeDeploy([]byte(bad)); ok {
			t.Error("accepted", bad)
		}
	}
}

func TestContainersUpdateRunsAsAnOperation(t *testing.T) {
	for _, op := range []string{opContainersUpdate, opContainersUpdateBack, opContainersUpdateForget} {
		t.Run(op, func(t *testing.T) { updateRuns(t, op) })
	}
}

func updateRuns(t *testing.T, op string) {
	t.Helper()
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, "containers", "host.read:containers", "container.read", "container.control", "container.deploy")
	writeFile(t, r.ledgerPath(), "", 0o600)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: "containers", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
		t.Fatal(err)
	}
	r.o.enginePrograms = []string{r.state}
	update := `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"containers","engine":"podman","container":"` + strings.Repeat("a", 64) + `"}`
	if a := r.ask(t, strings.Replace(update, `"podman"`, `"docker"`, 1)); a.Code != codeBadRequest {
		t.Errorf("docker: %+v", a)
	}
	r.onRun = func(r *rig) {
		r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+op+`","class":"containers-deploy","code":"success","catalogue_version":35,"worker_version":"worker-34","refusal":"update_rolled_back"}`+"\n")
	}
	if a := r.ask(t, update); a.Code != codeAccepted {
		t.Fatalf("update: %+v", a)
	}
	a := r.ask(t, `{"v":1,"op":"op.status","correlation_id":"`+otherOpCID+`","operation":"`+testCID+`"}`)
	if a.Operation == nil || !a.Operation.Done || a.Operation.Result != codeUpdateRolledBack || a.Operation.Name != op {
		t.Fatalf("op.status: %+v %+v", a, a.Operation)
	}
}

func TestDecodeDeployPhotoPrism(t *testing.T) {
	const base = `{"template":"photoprism","port":8080,"log_mb":5,"min_free_gb":2`
	if c, ok := decodeDeploy([]byte(base + `,"user":"me","password":"a-long-password"}`)); !ok || c.User != "me" || c.Password != "a-long-password" {
		t.Fatal("the password is refused")
	}
	for _, bad := range []string{base + `}`, base + `,"password":"a-long-password"}`, base + `,"user":"me","password":"short"}`, base + `,"user":"Me Too","password":"a-long-password"}`, base + `,"user":"me","password":"a-long-password","email":"me@example.org"}`} {
		if _, ok := decodeDeploy([]byte(bad)); ok {
			t.Errorf("accepted: %s", bad)
		}
	}
}

func TestDecodeDeployLibreChat(t *testing.T) {
	const base = `{"template":"librechat","port":8080,"log_mb":5,"min_free_gb":2`
	const account = `,"user":"me","email":"me@example.org","password":"a-long-password"`
	if c, ok := decodeDeploy([]byte(base + account + `}`)); !ok || c.User != "me" || c.Email != "me@example.org" || c.Password != "a-long-password" {
		t.Fatal("the LibreChat account is refused")
	}
	for _, bad := range []string{
		base + `}`,
		base + `,"user":"me","password":"a-long-password"}`,
		base + `,"email":"me@example.org","password":"a-long-password"}`,
		base + `,"user":"me","email":"not-an-email","password":"a-long-password"}`,
		base + `,"user":"me","email":"me@example.org","password":"short"}`,
		base + account + `,"host":"192.0.2.7"}`,
		strings.Replace(base, "librechat", "excalidraw", 1) + account + `}`,
	} {
		if _, ok := decodeDeploy([]byte(bad)); ok {
			t.Errorf("accepted: %s", bad)
		}
	}
}
