package main

// Class C (ADR 0011 B9): the root side of publishing (ADR 0030 V5, V6, V7,
// V11; PUB1) against temporary directories and fake workers. Throwaway
// values only; no real secret, name or address appears here.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/applist"
)

// Every app of the current list has a class as V5 names it; anything not
// named is "never".
func TestPublishClassTableCoversTheList(t *testing.T) {
	l, err := applist.Parse(mustReadFloor(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range l.Apps {
		if _, ok := publishClasses[a.ID]; !ok {
			t.Errorf("%s has no class in the table of V5", a.ID)
		}
	}
	for id, want := range map[string]string{
		"jellyfin": publishClassOwn, "navidrome": publishClassOwn, "audiobookshelf": publishClassOwn,
		"photoprism": publishClassOwn, "paperless-ngx": publishClassOwn, "immich": publishClassOwn,
		"vaultwarden": publishClassOwnOpen,
		"excalidraw":  publishClassForced, "uptime-kuma": publishClassForced, "syncthing": publishClassForced,
		"safebucket": publishClassForced, "librechat": publishClassForced,
		"adguard": publishClassNever, "pihole": publishClassNever, "home-assistant": publishClassNever,
		"oarfish": publishClassNever, "nextcloud": publishClassNever, "": publishClassNever,
		"oarfish-own-my-box": publishClassForced, // an own container (ADR 0023 D, V5)
		"oarfish-own-":       publishClassNever,  // no name after the prefix
	} {
		if got := publishClassOf(id); got != want {
			t.Errorf("publishClassOf(%q) = %q, want %q", id, got, want)
		}
	}
}

func mustReadFloor(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "internal", "applist", "floor.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The forms of V6 and V7.
func TestPublishForms(t *testing.T) {
	for _, ok := range []string{"home.example.org", "a.b-c.example.org", "fotos.example.org"} {
		if !publishBaseForm.MatchString(ok) {
			t.Errorf("base %q refused", ok)
		}
	}
	for _, bad := range []string{"", "example.org.", "example", "a_b.example.org", "Home.example.org", "-x.example.org", "x-.example.org", "a..b.org", "home.example.org:80", "home example.org"} {
		if publishBaseForm.MatchString(bad) {
			t.Errorf("base %q accepted", bad)
		}
	}
	for _, ok := range []string{"fotos", "a", "a-b", "0"} {
		if !publishSubForm.MatchString(ok) {
			t.Errorf("sub %q refused", ok)
		}
	}
	for _, bad := range []string{"", "Fotos", "a_b", "-a", "a-", "a.b", "auth.example"} {
		if publishSubForm.MatchString(bad) {
			t.Errorf("sub %q accepted", bad)
		}
	}
	for _, ok := range []string{"alice", "a.b-c_d@e"} {
		if !publishUserForm.MatchString(ok) {
			t.Errorf("user %q refused", ok)
		}
	}
	for _, bad := range []string{"", "a:b", "a b", "a\nb", "-alice", strings.Repeat("a", 65)} {
		if publishUserForm.MatchString(bad) {
			t.Errorf("user %q accepted", bad)
		}
	}
}

// Every refusal of V5, V6 and V7 has a named case here.
func TestCheckPublishRequestRefusals(t *testing.T) {
	tb := enrolledBroker(t, &fakeSys{}) // a verifier for testPassword exists
	base := request{Op: opPublishSetup, Base: "home.example.org", User: "alice", Password: "a-throwaway-password-1"}
	add := request{Op: opPublishAdd, App: "jellyfin", Sub: "fotos", Login: publishLoginExtra}
	for name, tc := range map[string]struct {
		req  request
		want code
	}{
		"setup ok":                           {base, ""},
		"setup base without dot":             {request{Op: opPublishSetup, Base: "home", User: "alice", Password: "a-throwaway-password-1"}, codePublishNameInvalid},
		"setup base as address":              {request{Op: opPublishSetup, Base: "192.0.2.1", User: "alice", Password: "a-throwaway-password-1"}, codePublishNameInvalid},
		"setup base upper case":              {request{Op: opPublishSetup, Base: "Home.example.org", User: "alice", Password: "a-throwaway-password-1"}, codePublishNameInvalid},
		"setup user with colon":              {request{Op: opPublishSetup, Base: "home.example.org", User: "a:b", Password: "a-throwaway-password-1"}, codePublishNameInvalid},
		"setup user empty":                   {request{Op: opPublishSetup, Base: "home.example.org", User: "", Password: "a-throwaway-password-1"}, codePublishNameInvalid},
		"setup password too short":           {request{Op: opPublishSetup, Base: "home.example.org", User: "alice", Password: "short"}, codePublishPasswordWeak},
		"setup password too long":            {request{Op: opPublishSetup, Base: "home.example.org", User: "alice", Password: strings.Repeat("a", 73)}, codePublishPasswordWeak},
		"setup password line end":            {request{Op: opPublishSetup, Base: "home.example.org", User: "alice", Password: "a-throwaway\npassword"}, codePublishPasswordWeak},
		"setup password with colon":          {request{Op: opPublishSetup, Base: "home.example.org", User: "alice", Password: "a:throwaway-password"}, codePublishPasswordWeak},
		"setup password is the Oarfish one":  {request{Op: opPublishSetup, Base: "home.example.org", User: "alice", Password: testPassword}, codePublishPasswordSame},
		"add ok own class app login":         {add, ""},
		"add ok own class extra":             {request{Op: opPublishAdd, App: "jellyfin", Sub: "fotos", Login: publishLoginApp}, ""},
		"add ok forced extra":                {request{Op: opPublishAdd, App: "excalidraw", Sub: "draw", Login: publishLoginExtra}, ""},
		"add ok own container":               {request{Op: opPublishAdd, App: "oarfish-own-my-box", Sub: "box", Login: publishLoginExtra}, ""},
		"add sub is auth":                    {request{Op: opPublishAdd, App: "jellyfin", Sub: "auth", Login: publishLoginExtra}, codePublishNameInvalid},
		"add sub upper case":                 {request{Op: opPublishAdd, App: "jellyfin", Sub: "Fotos", Login: publishLoginExtra}, codePublishNameInvalid},
		"add sub with dot":                   {request{Op: opPublishAdd, App: "jellyfin", Sub: "a.b", Login: publishLoginExtra}, codePublishNameInvalid},
		"add login unknown word":             {request{Op: opPublishAdd, App: "jellyfin", Sub: "fotos", Login: "both"}, codePublishNameInvalid},
		"add never adguard":                  {request{Op: opPublishAdd, App: "adguard", Sub: "dns", Login: publishLoginExtra}, codePublishAppNever},
		"add never pihole":                   {request{Op: opPublishAdd, App: "pihole", Sub: "dns", Login: publishLoginExtra}, codePublishAppNever},
		"add never home assistant":           {request{Op: opPublishAdd, App: "home-assistant", Sub: "home", Login: publishLoginExtra}, codePublishAppNever},
		"add never oarfish":                  {request{Op: opPublishAdd, App: "oarfish", Sub: "admin", Login: publishLoginExtra}, codePublishAppNever},
		"add never unknown":                  {request{Op: opPublishAdd, App: "nextcloud", Sub: "cloud", Login: publishLoginExtra}, codePublishAppNever},
		"add forced with app login":          {request{Op: opPublishAdd, App: "excalidraw", Sub: "draw", Login: publishLoginApp}, codePublishLoginForced},
		"add forced own container app login": {request{Op: opPublishAdd, App: "oarfish-own-my-box", Sub: "box", Login: publishLoginApp}, codePublishLoginForced},
		"change ok":                          {request{Op: opPublishChange, App: "jellyfin", Login: publishLoginApp}, ""},
		"change forced with app login":       {request{Op: opPublishChange, App: "syncthing", Login: publishLoginApp}, codePublishLoginForced},
		"change never":                       {request{Op: opPublishChange, App: "adguard", Login: publishLoginExtra}, codePublishAppNever},
		"change login unknown word":          {request{Op: opPublishChange, App: "jellyfin", Login: "none"}, codePublishNameInvalid},
		"remove ok":                          {request{Op: opPublishRemove, App: "jellyfin"}, ""},
		"remove never":                       {request{Op: opPublishRemove, App: "pihole"}, codePublishAppNever},
		"status no arguments":                {request{Op: opPublishStatus}, ""},
		"off no arguments":                   {request{Op: opPublishOff}, ""},
		"on no arguments":                    {request{Op: opPublishOn}, ""},
		"unlock no arguments":                {request{Op: opPublishUnlock}, ""},
		"update no arguments":                {request{Op: opPublishUpdate}, ""},
	} {
		if got := tb.checkPublishRequest(tc.req); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

// The password file of a setup is removed in every case (owner, 2026-12-29):
// success, error, crash and reboot. It lives on memory-backed storage, so a
// reboot leaves nothing on disk.
func TestPublishPasswordFileLifecycle(t *testing.T) {
	// The file lives in the grants directory, the RuntimeDirectory of the
	// unit: a tmpfs. A reboot empties it; nothing is left on disk. The
	// production constant names that directory; the rig uses a temporary one.
	if grantsDir != "/run/oarfish-broker/grants" || !strings.HasPrefix(grantsDir, "/run/") {
		t.Fatalf("the password file is not on memory-backed storage: %q", grantsDir)
	}
	tb := newTestBroker(t, &fakeSys{})
	a := tb.admin
	dir := tb.grants
	cid := testCID
	// The file is written by the fixed rule, root only.
	path := publishPWPath(dir, cid)
	if filepath.Dir(path) != dir {
		t.Fatalf("path %q not in the grants directory", path)
	}
	// Success: written, read by the rule, removed.
	if err := a.writePublishPW(cid, "a-throwaway-password-1"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("password file: %v %v", fi, err)
	}
	a.removePublishPW(cid)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("success: the file is still there: %v", err)
	}
	// Error and crash: a file left by a broker that died is swept before the
	// next setup, and removing twice is harmless.
	if err := a.writePublishPW(cid, "a-throwaway-password-1"); err != nil {
		t.Fatal(err)
	}
	if err := a.writePublishPW(testCID+"0", "another-throwaway-password"); err != nil {
		t.Fatal(err)
	}
	a.sweepPublishPW()
	for _, c := range []string{cid, testCID + "0"} {
		if _, err := os.Stat(publishPWPath(dir, c)); !os.IsNotExist(err) {
			t.Errorf("crash: the file of %q is still there: %v", c, err)
		}
	}
	a.removePublishPW(cid) // idempotent
	a.removePublishPW(cid)
	// A grant file is not touched by the sweep.
	if err := a.writePublishPW("grant-lookalike", "x"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "limiter"), []byte("0"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.sweepPublishPW()
	if _, err := os.Stat(filepath.Join(dir, "limiter")); err != nil {
		t.Errorf("the sweep removed a file that is not a password file: %v", err)
	}
}

// The request to the worker never carries the password (ADR 0020 N-6): the
// worker reads the file of the fixed rule.
func TestPublishRequestCarriesNoPassword(t *testing.T) {
	tb := newTestBroker(t, &fakeSys{})
	req := request{Op: opPublishSetup, CorrelationID: testCID, Base: "home.example.org", User: "alice", Password: "a-throwaway-password-1", Second: true}
	wr := workerRequest{Op: req.Op, Class: classContainersDeploy, CorrelationID: req.CorrelationID,
		Publish: &publishWork{Base: req.Base, User: req.User, Second: req.Second}}
	data, err := json.Marshal(wr)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "a-throwaway-password-1") || strings.Contains(string(data), "password") {
		t.Errorf("the request to the worker carries the password: %s", data)
	}
	// The path of the password file is not a member either: the worker
	// derives it from the correlation id by the fixed rule.
	if strings.Contains(string(data), "publish-") || strings.Contains(string(data), "/run/") {
		t.Errorf("the request to the worker carries a path: %s", data)
	}
	_ = tb
}

// Until the plugin of PUB2 exists, every publish operation refuses with
// plugin_unknown: nothing reaches the worker through them (the boundary of
// PUB1, recorded in ADR 0030 "Result of PUB1").
func TestPublishOpRefusedWithoutPlugin(t *testing.T) {
	tb := enrolledBroker(t, &fakeSys{})
	grant := tb.open(t)
	line := `{"v":1,"op":"publish.status","correlation_id":"` + testCID + `","plugin":"publish"}`
	if a := tb.ask(t, line); a.Code != codePluginUnknown {
		t.Errorf("status without the plugin of PUB2: %+v", a)
	}
	line = `{"v":1,"op":"publish.off","correlation_id":"` + testCID + `","grant":"` + grant + `","plugin":"publish"}`
	if a := tb.ask(t, line); a.Code != codePluginUnknown {
		t.Errorf("off without the plugin of PUB2: %+v", a)
	}
	// A request without the member plugin is malformed (the member is
	// required like for the containers operations).
	line = `{"v":1,"op":"publish.status","correlation_id":"` + testCID + `"}`
	if a := tb.ask(t, line); a.Code != codeBadRequest {
		t.Errorf("status without plugin member: %+v", a)
	}
}

// The decoder of the worker's answer: the publish member, its forms and the
// closed set of refusal words.
func TestDecodePublishResult(t *testing.T) {
	good := `{"v":1,"correlation_id":"` + testCID + `","op":"publish.status","class":"containers-deploy","code":"success","catalogue_version":38,"worker_version":"worker-34","refusal":"none","publish":{"setup":true,"base":"home.example.org","user":"alice","second":false,"proxy":{"running":true,"pinned":true},"login":{"running":true,"pinned":true},"apps":[{"app":"jellyfin","sub":"fotos","login":"extra","up":true}]}}` + "\n"
	res, err := decodeResult([]byte(good), testCID, opPublishStatus, classContainersDeploy)
	if err != nil {
		t.Fatalf("good result: %v", err)
	}
	if res.Publish == nil || !res.Publish.Setup || len(res.Publish.Apps) != 1 || !res.Publish.Apps[0].Up {
		t.Errorf("decoded: %+v", res.Publish)
	}
	for name, bad := range map[string]string{
		"unknown refusal word":                strings.Replace(good, `"refusal":"none"`, `"refusal":"publish_xyz"`, 1),
		"bad base name":                       strings.Replace(good, `"home.example.org"`, `"not a name"`, 1),
		"duplicate sub":                       strings.Replace(good, `"apps":[{"app":"jellyfin","sub":"fotos","login":"extra","up":true}]`, `"apps":[{"app":"jellyfin","sub":"fotos","login":"extra","up":true},{"app":"immich","sub":"fotos","login":"app","up":false}]`, 1),
		"sub is auth":                         strings.Replace(good, `"sub":"fotos"`, `"sub":"auth"`, 1),
		"bad login word":                      strings.Replace(good, `"login":"extra"`, `"login":"both"`, 1),
		"publish without setup but with base": strings.Replace(good, `"setup":true`, `"setup":false`, 1),
	} {
		if _, err := decodeResult([]byte(bad), testCID, opPublishStatus, classContainersDeploy); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A refusal answer carries no publish member.
	refused := `{"v":1,"correlation_id":"` + testCID + `","op":"publish.add","class":"containers-deploy","code":"success","catalogue_version":38,"worker_version":"worker-34","refusal":"publish_name_taken"}` + "\n"
	res, err = decodeResult([]byte(refused), testCID, opPublishAdd, classContainersDeploy)
	if err != nil {
		t.Fatalf("refused result: %v", err)
	}
	if res.Refusal != string(codePublishNameTaken) || res.Publish != nil {
		t.Errorf("refused: %+v", res)
	}
	// A refusal with a publish member is refused.
	both := strings.Replace(refused, `"refusal":"publish_name_taken"`, `"refusal":"publish_name_taken","publish":{"setup":false,"second":false,"proxy":{"running":false,"pinned":false},"login":{"running":false,"pinned":false},"apps":[]}`, 1)
	if _, err := decodeResult([]byte(both), testCID, opPublishAdd, classContainersDeploy); err == nil {
		t.Errorf("refusal with publish member: accepted")
	}
}

// review PUB1, blockers 1 and 8: publish.on is a typed operation of V7 with
// no arguments, and the off refusal of the worker is in the closed set.
func TestPublishOnAndOffWords(t *testing.T) {
	if !isPublishOp(opPublishOn) {
		t.Errorf("publish.on is not a publish operation")
	}
	if got := (&broker{}).checkPublishRequest(request{Op: opPublishOn}); got != "" {
		t.Errorf("publish.on without arguments: %q", got)
	}
	if !slices.Contains(publishRefusals, codePublishOff) {
		t.Errorf("publish_off is not in the closed set of refusals")
	}
	// The off flag of the state: only with a setup.
	good := publishState{Setup: true, Base: "home.example.org", User: "alice", Off: true}
	if !good.valid() {
		t.Errorf("a set-up state with off was refused: %+v", good)
	}
	bad := publishState{Off: true}
	if bad.valid() {
		t.Errorf("an off state without a setup was accepted: %+v", bad)
	}
	// The worker's refusal answer for publish.on decodes.
	refused := `{"v":1,"correlation_id":"` + testCID + `","op":"publish.on","class":"containers-deploy","code":"success","catalogue_version":38,"worker_version":"worker-34","refusal":"publish_off"}` + "\n"
	res, err := decodeResult([]byte(refused), testCID, opPublishOn, classContainersDeploy)
	if err != nil {
		t.Fatalf("the off refusal of publish.on: %v", err)
	}
	if res.Refusal != string(codePublishOff) {
		t.Errorf("decoded refusal: %q", res.Refusal)
	}
	// The off flag travels in the status answer.
	good2 := `{"v":1,"correlation_id":"` + testCID + `","op":"publish.status","class":"containers-deploy","code":"success","catalogue_version":38,"worker_version":"worker-34","refusal":"none","publish":{"setup":true,"base":"home.example.org","user":"alice","second":false,"off":true,"proxy":{"running":false,"pinned":true},"login":{"running":false,"pinned":true},"apps":[]}}` + "\n"
	res2, err := decodeResult([]byte(good2), testCID, opPublishStatus, classContainersDeploy)
	if err != nil {
		t.Fatalf("the off status: %v", err)
	}
	if res2.Publish == nil || !res2.Publish.Off {
		t.Errorf("the off flag did not decode: %+v", res2.Publish)
	}
}

// ---- the hooks of V11 (review PUB1, second round item 2) -------------------

// answerWorkerRequests plays the worker for every pending request file: the
// publish off of the hooks answers with the given refusal word, an engine
// removal with a success. Anything else fails the test. Requests without a
// file (a plugin vector) are ignored.
func (r *rig) answerWorkerRequests(t *testing.T, offRefusal string) {
	t.Helper()
	ents, err := os.ReadDir(r.requestsDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(r.requestsDir(), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var q struct {
			Op            string `json:"op"`
			CorrelationID string `json:"correlation_id"`
		}
		if err := json.Unmarshal(data, &q); err != nil {
			t.Fatal(err)
		}
		switch q.Op {
		case opPublishOff:
			body := `{"v":1,"correlation_id":"` + q.CorrelationID + `","op":"` + opPublishOff +
				`","class":"` + classContainersDeploy + `","code":"success","catalogue_version":` +
				strconv.Itoa(catalogueVersion) + `,"worker_version":"worker-34","refusal":"` + offRefusal + `"}` + "\n"
			r.putResult(t, q.CorrelationID, body)
		case opEngineRemove:
			r.putResult(t, q.CorrelationID, packageResult(opEngineRemove, resultSuccess, refusalNone, ""))
		default:
			t.Fatalf("unexpected worker request %q", q.Op)
		}
	}
}

// writePublishRecordFile writes the record of a set-up publishing, so that
// the hooks of V11 see it. The broker only stats the file; the worker is
// faked by answerWorkerRequests.
func (r *rig) writePublishRecordFile(t *testing.T) {
	t.Helper()
	dir := filepath.Join(r.state, appsFolderName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "publish.json"),
		`{"base":"home.example.org","user":"board","second":true,"off":false,"apps":[]}`+"\n", 0o600)
}

// TestPublishHookPluginDeactivate: deactivating the containers plugin
// switches publishing off first and is blocked when that fails (ADR 0030
// V11, review PUB1 blocker 6, second round item 2).
func TestPublishHookPluginDeactivate(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, pluginIDContainers)
	r.writePublishRecordFile(t)
	// Off refused: the deactivation is blocked, the plugin stays active.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, string(codePublishFailed)) }
	runs := len(r.runList())
	if a := r.ask(t, pluginLine(opPluginDeactivate, pluginIDContainers)); a.Code != codePublishFailed {
		t.Fatalf("deactivate with a refused off: %+v", a)
	}
	if len(r.runList()) != runs+1 {
		t.Fatalf("the off did not run the worker: %q", r.runList())
	}
	if e, found := r.registry(t, pluginIDContainers); !found || !e.Active {
		t.Fatalf("the plugin was deactivated although off was refused: %+v", e)
	}
	// Off succeeds: the deactivation goes through.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, refusalNone) }
	if a := r.ask(t, pluginLine(opPluginDeactivate, pluginIDContainers)); a.Code != codeSuccess {
		t.Fatalf("deactivate with off succeeding: %+v", a)
	}
	if e, found := r.registry(t, pluginIDContainers); !found || e.Active {
		t.Fatalf("the plugin is still active: %+v", e)
	}
}

// TestPublishHookPluginRemovePurge: removing and purging the containers
// plugin have the same hook (ADR 0030 V11, second round item 2).
func TestPublishHookPluginRemovePurge(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, pluginIDContainers)
	r.writePublishRecordFile(t)
	// Remove, off refused: blocked, the registry entry stays.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, string(codePublishFailed)) }
	if a := r.ask(t, pluginLine(opPluginRemove, pluginIDContainers)); a.Code != codePublishFailed {
		t.Fatalf("remove with a refused off: %+v", a)
	}
	if _, found := r.registry(t, pluginIDContainers); !found {
		t.Fatal("remove deleted the registry entry although off was refused")
	}
	// Remove, off succeeds.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, refusalNone) }
	if a := r.ask(t, pluginLine(opPluginRemove, pluginIDContainers)); a.Code != codeSuccess {
		t.Fatalf("remove with off succeeding: %+v", a)
	}
	if _, found := r.registry(t, pluginIDContainers); found {
		t.Fatal("remove kept the registry entry")
	}
	// Purge, off refused: blocked.
	r.installActive(t, pluginIDContainers)
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, string(codePublishFailed)) }
	if a := r.ask(t, pluginLine(opPluginPurge, pluginIDContainers)); a.Code != codePublishFailed {
		t.Fatalf("purge with a refused off: %+v", a)
	}
	if _, found := r.registry(t, pluginIDContainers); !found {
		t.Fatal("purge deleted the registry entry although off was refused")
	}
	// Purge, off succeeds.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, refusalNone) }
	if a := r.ask(t, pluginLine(opPluginPurge, pluginIDContainers)); a.Code != codeSuccess {
		t.Fatalf("purge with off succeeding: %+v", a)
	}
	if _, found := r.registry(t, pluginIDContainers); found {
		t.Fatal("purge kept the registry entry")
	}
}

// TestPublishHookEmergencySwitch: the emergency switch (plugin.stop_all)
// stops publishing with it and is blocked when the off fails (ADR 0030 V7,
// V11, second round item 2).
func TestPublishHookEmergencySwitch(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	r.writePublishRecordFile(t)
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, string(codePublishFailed)) }
	if a := r.ask(t, pluginLine(opPluginStopAll, "")); a.Code != codePublishFailed {
		t.Fatalf("stop_all with a refused off: %+v", a)
	}
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, refusalNone) }
	if a := r.ask(t, pluginLine(opPluginStopAll, "")); a.Code != codeSuccess {
		t.Fatalf("stop_all with off succeeding: %+v", a)
	}
}

// TestPublishHookEngineRemove: removing the engine switches publishing off
// first and is blocked when that fails (ADR 0030 V11, second round item 2).
// With the engine gone the worker answers off successfully (second round
// item 3), and the removal starts.
func TestPublishHookEngineRemove(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	r.o.enginePrograms = []string{r.state} // the engine stays present, dropGone keeps the ledger entry
	r.installActive(t, pluginIDContainers, capPackageRemovePodman)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: pluginIDContainers, Time: "2026-12-30T10:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	r.writePublishRecordFile(t)
	line := `{"v":1,"op":"` + opEngineRemove + `","correlation_id":"` + testCID + `","grant":"` + testGrant +
		`","plugin":"` + pluginIDContainers + `","engine":"` + podmanRef + `","preflight":"` + strings.Repeat("d", 64) + `"}`
	// Off refused: the removal is blocked before it starts.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, string(codePublishFailed)) }
	if a := r.ask(t, line); a.Code != codePublishFailed {
		t.Fatalf("engine remove with a refused off: %+v", a)
	}
	if n := len(r.runList()); n != 1 {
		t.Fatalf("the engine removal started although off was refused: %q", r.runList())
	}
	// Off succeeds: the removal starts, its own worker round-trip follows.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, refusalNone) }
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Fatalf("engine remove with off succeeding: %+v", a)
	}
	if n := len(r.runList()); n != 3 {
		t.Fatalf("runs = %d, want the off and the engine removal: %q", n, r.runList())
	}
}

// TestPublishRefusalWordsComplete (second review of PUB1, D-C188 item 4): the
// worker answers a publish operation with the raw words of the container list
// and of the image pull, and the closed set of the broker must hold every one
// of them — otherwise decodeResult refuses the answer and the person sees
// result_invalid instead of the refusal. One subtest per word; an unknown
// word stays refused.
func TestPublishRefusalWordsComplete(t *testing.T) {
	words := []code{
		codeEngineOutput,
		codeImageRateLimited, codeNotEnoughSpace, codeImageArch, codeImageLogin,
		codeImageMissing, codeRegistryTLS, codeRegistryAway, codeImageAuth,
	}
	for _, w := range words {
		t.Run(string(w), func(t *testing.T) {
			if !slices.Contains(publishRefusals, w) {
				t.Fatalf("%q is not in the closed set of publish refusals", w)
			}
			line := `{"v":1,"correlation_id":"` + testCID + `","op":"` + opPublishRemove +
				`","class":"` + classContainersDeploy + `","code":"success","catalogue_version":38,` +
				`"worker_version":"worker-34","refusal":"` + string(w) + `"}` + "\n"
			res, err := decodeResult([]byte(line), testCID, opPublishRemove, classContainersDeploy)
			if err != nil {
				t.Fatalf("the refusal %q of the worker does not decode: %v", w, err)
			}
			if res.Refusal != string(w) {
				t.Errorf("decoded refusal: %q, want %q", res.Refusal, w)
			}
		})
	}
	// An unknown word is still refused: the set stays closed.
	bogus := `{"v":1,"correlation_id":"` + testCID + `","op":"` + opPublishRemove +
		`","class":"` + classContainersDeploy + `","code":"success","catalogue_version":38,` +
		`"worker_version":"worker-34","refusal":"publish_bogus"}` + "\n"
	if _, err := decodeResult([]byte(bogus), testCID, opPublishRemove, classContainersDeploy); err == nil {
		t.Errorf("an unknown refusal word was accepted")
	}
}
