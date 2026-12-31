package main

// Class C (ADR 0011 B9): the root side of publishing (ADR 0030 V5, V6, V7,
// V11; PUB1) against temporary directories and fake workers. Throwaway
// values only; no real secret, name or address appears here.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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
		"second ok":                          {request{Op: opPublishSecond, Password: "a-throwaway-password-1"}, ""},
		"second password empty":              {request{Op: opPublishSecond}, codePublishPasswordWeak},
		"second password too long":           {request{Op: opPublishSecond, Password: strings.Repeat("a", maxPassword+1)}, codePublishPasswordWeak},
		"second password line end":           {request{Op: opPublishSecond, Password: "a-throwaway\npassword"}, codePublishPasswordWeak},
		"second password with colon":         {request{Op: opPublishSecond, Password: "a:throwaway-password"}, codePublishPasswordWeak},
		"secondconfirm ok":                   {request{Op: opPublishSecondConfirm, Password: "a-throwaway-password-1", Code: "123456"}, ""},
		"secondconfirm password empty":       {request{Op: opPublishSecondConfirm, Code: "123456"}, codePublishPasswordWeak},
		"secondconfirm password line end":    {request{Op: opPublishSecondConfirm, Password: "a-throwaway\npassword", Code: "123456"}, codePublishPasswordWeak},
		"secondconfirm code empty":           {request{Op: opPublishSecondConfirm, Password: "a-throwaway-password-1"}, codePublishCodeInvalid},
		"secondconfirm code too short":       {request{Op: opPublishSecondConfirm, Password: "a-throwaway-password-1", Code: "12345"}, codePublishCodeInvalid},
		"secondconfirm code too long":        {request{Op: opPublishSecondConfirm, Password: "a-throwaway-password-1", Code: "1234567"}, codePublishCodeInvalid},
		"secondconfirm code with letters":    {request{Op: opPublishSecondConfirm, Password: "a-throwaway-password-1", Code: "12345a"}, codePublishCodeInvalid},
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
	if err := a.writePublishPW(cid, "a-throwaway-password-1", ""); err != nil {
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
	if err := a.writePublishPW(cid, "a-throwaway-password-1", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.writePublishPW(testCID+"0", "another-throwaway-password", ""); err != nil {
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
	if err := a.writePublishPW("grant-lookalike", "x", ""); err != nil {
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

// PUB2: the credentials file of the fixed rule carries the password on line
// 1 and, when present, the one-time code of a confirmation on line 2 — the
// form the worker's readPublishGrant reads.
func TestWritePublishPW(t *testing.T) {
	tb := newTestBroker(t, &fakeSys{})
	a := tb.admin
	dir := tb.grants
	cid := testCID
	path := publishPWPath(dir, cid)
	// Without a code: one line, the password, and nothing else.
	if err := a.writePublishPW(cid, "a-throwaway-password-1", ""); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "a-throwaway-password-1" {
		t.Errorf("without a code: %q", b)
	}
	// With a code: line 1 the password, line 2 the code.
	if err := a.writePublishPW(cid, "a-throwaway-password-1", "123456"); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "a-throwaway-password-1\n123456" {
		t.Errorf("with a code: %q", b)
	}
	// Root only, like every file of the grants directory.
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode: %v %v", fi, err)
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

// The plugin gate of V7 (PUB2): the compiled-in table names the publish
// plugin since PUB2, but nothing reaches the worker through the publish
// operations while the plugin is not installed and active with publish.manage
// granted.
func TestPublishOpRefusedWithoutPlugin(t *testing.T) {
	r := newRig(t)
	// Not installed: the table names the plugin, the registry does not.
	line := `{"v":1,"op":"publish.status","correlation_id":"` + testCID + `","plugin":"publish"}`
	if a := r.ask(t, line); a.Code != codePluginInactive {
		t.Errorf("status without the plugin installed: %+v", a)
	}
	line = `{"v":1,"op":"publish.off","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"publish"}`
	if a := r.ask(t, line); a.Code != codePluginInactive {
		t.Errorf("off without the plugin installed: %+v", a)
	}
	// Installed and active, but publish.manage is not granted.
	r.installActive(t, pluginIDPublish)
	if a := r.ask(t, line); a.Code != codeCapabilityNotGranted {
		t.Errorf("off without the capability granted: %+v", a)
	}
	// A request without the member plugin is malformed (the member is
	// required like for the containers operations).
	line = `{"v":1,"op":"publish.status","correlation_id":"` + testCID + `"}`
	if a := r.ask(t, line); a.Code != codeBadRequest {
		t.Errorf("status without plugin member: %+v", a)
	}
}

// The decoder of the worker's answer: the publish member, its forms and the
// closed set of refusal words.
func TestDecodePublishResult(t *testing.T) {
	good := `{"v":1,"correlation_id":"` + testCID + `","op":"publish.status","class":"containers-deploy","code":"success","catalogue_version":` + strconv.Itoa(catalogueVersion) + `,"worker_version":"worker-34","refusal":"none","publish":{"setup":true,"base":"home.example.org","user":"alice","second":false,"proxy":{"running":true,"pinned":true},"login":{"running":true,"pinned":true},"apps":[{"app":"jellyfin","sub":"fotos","login":"extra","up":true}]}}` + "\n"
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
	refused := `{"v":1,"correlation_id":"` + testCID + `","op":"publish.add","class":"containers-deploy","code":"success","catalogue_version":` + strconv.Itoa(catalogueVersion) + `,"worker_version":"worker-34","refusal":"publish_name_taken"}` + "\n"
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
	refused := `{"v":1,"correlation_id":"` + testCID + `","op":"publish.on","class":"containers-deploy","code":"success","catalogue_version":` + strconv.Itoa(catalogueVersion) + `,"worker_version":"worker-34","refusal":"publish_off"}` + "\n"
	res, err := decodeResult([]byte(refused), testCID, opPublishOn, classContainersDeploy)
	if err != nil {
		t.Fatalf("the off refusal of publish.on: %v", err)
	}
	if res.Refusal != string(codePublishOff) {
		t.Errorf("decoded refusal: %q", res.Refusal)
	}
	// The off flag travels in the status answer.
	good2 := `{"v":1,"correlation_id":"` + testCID + `","op":"publish.status","class":"containers-deploy","code":"success","catalogue_version":` + strconv.Itoa(catalogueVersion) + `,"worker_version":"worker-34","refusal":"none","publish":{"setup":true,"base":"home.example.org","user":"alice","second":false,"off":true,"proxy":{"running":false,"pinned":true},"login":{"running":false,"pinned":true},"apps":[]}}` + "\n"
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
				`","class":"` + classContainersDeploy + `","code":"success","catalogue_version":` + strconv.Itoa(catalogueVersion) + `,` +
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
		`","class":"` + classContainersDeploy + `","code":"success","catalogue_version":` + strconv.Itoa(catalogueVersion) + `,` +
		`"worker_version":"worker-34","refusal":"publish_bogus"}` + "\n"
	if _, err := decodeResult([]byte(bogus), testCID, opPublishRemove, classContainersDeploy); err == nil {
		t.Errorf("an unknown refusal word was accepted")
	}
}

// PUB2: the refusals of the second factor are in the closed set and decode
// for the operations that answer them; an unknown word stays refused.
func TestPublishSecondRefusalWords(t *testing.T) {
	for _, w := range []code{codePublishPasswordWrong, codePublishCodeInvalid, codePublishSecondPending} {
		t.Run(string(w), func(t *testing.T) {
			if !slices.Contains(publishRefusals, w) {
				t.Fatalf("%q is not in the closed set of publish refusals", w)
			}
			for _, op := range []string{opPublishSecond, opPublishSecondConfirm} {
				line := `{"v":1,"correlation_id":"` + testCID + `","op":"` + op +
					`","class":"` + classContainersDeploy + `","code":"success","catalogue_version":` +
					strconv.Itoa(catalogueVersion) + `,"worker_version":"worker-34","refusal":"` + string(w) + `"}` + "\n"
				res, err := decodeResult([]byte(line), testCID, op, classContainersDeploy)
				if err != nil {
					t.Fatalf("the refusal %q of %s does not decode: %v", w, op, err)
				}
				if res.Refusal != string(w) {
					t.Errorf("decoded refusal: %q, want %q", res.Refusal, w)
				}
			}
		})
	}
	// An unknown word is still refused: the set stays closed.
	bogus := `{"v":1,"correlation_id":"` + testCID + `","op":"` + opPublishSecond +
		`","class":"` + classContainersDeploy + `","code":"success","catalogue_version":` +
		strconv.Itoa(catalogueVersion) + `,"worker_version":"worker-34","refusal":"publish_bogus"}` + "\n"
	if _, err := decodeResult([]byte(bogus), testCID, opPublishSecond, classContainersDeploy); err == nil {
		t.Errorf("an unknown refusal word was accepted")
	}
}

// PUB2: the compiled-in table carries the publish plugin with the one
// capability of V7, no sandbox, and the two new operations map to it.
func TestPublishPluginTableEntry(t *testing.T) {
	p, ok := pluginByID(pluginIDPublish)
	if !ok {
		t.Fatal("the publish plugin is not in the table")
	}
	if !slices.Equal(p.Ceiling, []string{capPublishManage}) || p.Sandbox != sandboxNone ||
		!slices.Equal(p.Arch, []string{"arm64"}) || !slices.Equal(p.Boards, []string{"*"}) ||
		!slices.Equal(p.OSAdapters, []string{"raspberry_pi_os", "ubuntu", "debian_family"}) {
		t.Errorf("publish entry: %+v", p)
	}
	for _, op := range []string{opPublishSecond, opPublishSecondConfirm} {
		if got := capabilityOf(request{Op: op}); got != capPublishManage {
			t.Errorf("capability of %s: %q, want %q", op, got, capPublishManage)
		}
	}
}

// publishRig makes a rig in which every gate of V7 passes: the publish plugin
// is installed, active and granted publish.manage, and the engine of the
// ledger is managed.
func publishRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, pluginIDPublish, capPublishManage)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: pluginIDContainers, Time: "2026-12-30T10:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	return r
}

// PUB2: the followed publish operations answer accepted and run detached —
// operation.json is written for op.status and the credentials file of the
// fixed rule lies on the memory-backed folder — while the others still answer
// in one request.
func TestPublishFollowedOps(t *testing.T) {
	r := publishRig(t)
	unit := workerUnit(classContainersDeploy)
	// The worker runs detached: it is still running when the answer goes out.
	r.onRun = func(r *rig) { r.setActive(unit, true) }
	line := `{"v":1,"op":"` + opPublishSecond + `","correlation_id":"` + testCID + `","grant":"` + testGrant +
		`","plugin":"` + pluginIDPublish + `","second":true,"password":"a-throwaway-password-1"}`
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Fatalf("publish.second: %+v", a)
	}
	// operation.json names the operation, the correlation id and the plugin,
	// without a code yet.
	data, err := os.ReadFile(filepath.Join(r.state, operationFile))
	if err != nil {
		t.Fatal(err)
	}
	var o packageOperation
	if err := json.Unmarshal(data, &o); err != nil {
		t.Fatal(err)
	}
	if o.Op != opPublishSecond || o.CID != testCID || o.Plugin != pluginIDPublish || o.Code != "" {
		t.Errorf("operation.json: %+v", o)
	}
	// The request to the worker carries neither the password nor the code.
	req := r.workerRequest(t)
	if req["op"] != opPublishSecond {
		t.Errorf("request: %v", req)
	}
	raw, _ := json.Marshal(req)
	if strings.Contains(string(raw), "a-throwaway-password-1") || strings.Contains(string(raw), "password") || strings.Contains(string(raw), "code") {
		t.Errorf("the request to the worker carries a credential: %s", raw)
	}
	// The credentials file of the fixed rule is on the memory-backed folder.
	if b, err := os.ReadFile(publishPWPath(r.grants, testCID)); err != nil || string(b) != "a-throwaway-password-1" {
		t.Errorf("credentials file: %q %v", b, err)
	}
	// The worker of the class containers-deploy was started once.
	if runs := r.runList(); len(runs) != 1 {
		t.Errorf("systemd-run calls: %q", runs)
	}
	// op.status sees the running operation, not done yet.
	if st := r.operation(t); st.Done || st.Name != opPublishSecond {
		t.Errorf("op.status while running: %+v", st)
	}
	// A non-followed operation still answers in one request: publish.status
	// runs the worker and waits for its answer, with the class table of V5.
	r2 := publishRig(t)
	r2.onRun = func(r *rig) {
		r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+opPublishStatus+`","class":"`+classContainersDeploy+
			`","code":"success","catalogue_version":`+strconv.Itoa(catalogueVersion)+`,"worker_version":"worker-34","refusal":"none",`+
			`"publish":{"setup":false,"second":false,"pending":false,"off":false,"proxy":{"running":false,"pinned":false},`+
			`"login":{"running":false,"pinned":false},"apps":[]}}`+"\n")
	}
	line = `{"v":1,"op":"` + opPublishStatus + `","correlation_id":"` + testCID + `","plugin":"` + pluginIDPublish + `"}`
	a := r2.ask(t, line)
	if a.Code != codeSuccess || a.Publish == nil {
		t.Fatalf("publish.status: %+v", a)
	}
	if a.Publish.Classes == nil {
		t.Errorf("the answer carries no class table: %+v", a.Publish)
	}
}

// PUB2: op.status follows a followed publish operation — not found, running,
// done with the publish state (the class of every app from the table of V5,
// and the whole table), and result_invalid when the result does not decode or
// is gone.
func TestPublishOperationStatus(t *testing.T) {
	// Not found: no operation file.
	r := publishRig(t)
	if a := r.ask(t, statusOfOperation(testCID)); a.Code != codeOperationNotFound {
		t.Errorf("op.status without an operation: %+v", a)
	}
	// Running: the operation file without a code, the worker still active.
	r = publishRig(t)
	unit := workerUnit(classContainersDeploy)
	r.onRun = func(r *rig) { r.setActive(unit, true) }
	line := `{"v":1,"op":"` + opPublishOn + `","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"` + pluginIDPublish + `"}`
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Fatalf("publish.on: %+v", a)
	}
	if st := r.operation(t); st.Done || st.Name != opPublishOn {
		t.Errorf("op.status while running: %+v", st)
	}
	// Done: the worker answered success with a publish state; op.status
	// carries it, with the class of every app from the table of V5.
	r = publishRig(t)
	r.onRun = func(r *rig) {}
	line = `{"v":1,"op":"` + opPublishSecond + `","correlation_id":"` + testCID + `","grant":"` + testGrant +
		`","plugin":"` + pluginIDPublish + `","second":true,"password":"a-throwaway-password-1"}`
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Fatalf("publish.second: %+v", a)
	}
	r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+opPublishSecond+`","class":"`+classContainersDeploy+
		`","code":"success","catalogue_version":`+strconv.Itoa(catalogueVersion)+`,"worker_version":"worker-34","refusal":"none",`+
		`"publish":{"setup":true,"base":"home.example.org","user":"alice","second":false,"pending":true,"off":false,`+
		`"proxy":{"running":true,"pinned":true},"login":{"running":true,"pinned":true},`+
		`"apps":[{"app":"jellyfin","sub":"fotos","login":"extra","up":true}]}}`+"\n")
	st := r.operation(t)
	if !st.Done || st.Result != codeSuccess || st.Publish == nil {
		t.Fatalf("op.status when done: %+v", st)
	}
	if !st.Publish.Setup || !st.Publish.Pending || len(st.Publish.Apps) != 1 {
		t.Errorf("the publish state did not arrive: %+v", st.Publish)
	}
	if got := st.Publish.Apps[0].Class; got != publishClassOf("jellyfin") {
		t.Errorf("the class of the app: %q, want %q", got, publishClassOf("jellyfin"))
	}
	if st.Publish.Classes == nil {
		t.Errorf("the publish state carries no class table: %+v", st.Publish)
	}
	// A result that does not decode settles the operation as result_invalid.
	r = publishRig(t)
	r.onRun = func(r *rig) {}
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Fatalf("publish.second: %+v", a)
	}
	r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+opPublishSecond+`","class":"`+classContainersDeploy+
		`","code":"success","catalogue_version":`+strconv.Itoa(catalogueVersion)+`,"worker_version":"worker-34","refusal":"publish_bogus"}`+"\n")
	if st := r.operation(t); !st.Done || st.Result != codeResultInvalid {
		t.Errorf("op.status with an undecodable result: %+v", st)
	}
	// An operation that says success while its result is gone answers
	// result_invalid.
	r = publishRig(t)
	body := `{"op":"` + opPublishSecond + `","cid":"` + testCID + `","plugin":"` + pluginIDPublish + `","code":"success"}` + "\n"
	if err := os.WriteFile(filepath.Join(r.state, operationFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if a := r.ask(t, statusOfOperation(testCID)); a.Code != codeResultInvalid {
		t.Errorf("op.status without the result: %+v", a)
	}
}

// PUB2: close() settles a publish operation from the worker's result, empties
// the request (it may hold a password) and removes the credentials file of
// the fixed rule as the backstop for a worker that never read it.
func TestPublishClosePublishOp(t *testing.T) {
	r := publishRig(t)
	unit := workerUnit(classContainersDeploy)
	r.onRun = func(r *rig) { r.setActive(unit, true) }
	line := `{"v":1,"op":"` + opPublishSecondConfirm + `","correlation_id":"` + testCID + `","grant":"` + testGrant +
		`","plugin":"` + pluginIDPublish + `","password":"a-throwaway-password-1","code":"123456"}`
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Fatalf("publish.secondconfirm: %+v", a)
	}
	// The credentials file carries both lines, and the request is there.
	if b, err := os.ReadFile(publishPWPath(r.grants, testCID)); err != nil || string(b) != "a-throwaway-password-1\n123456" {
		t.Fatalf("credentials file: %q %v", b, err)
	}
	if req := r.workerRequest(t); req["op"] != opPublishSecondConfirm {
		t.Fatalf("request: %v", req)
	}
	// The worker ends with a refusal: close() settles the code from the
	// result, empties the request and removes the credentials file.
	r.setActive(unit, false)
	r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+opPublishSecondConfirm+`","class":"`+classContainersDeploy+
		`","code":"success","catalogue_version":`+strconv.Itoa(catalogueVersion)+`,"worker_version":"worker-34","refusal":"publish_code_invalid"}`+"\n")
	o, err := r.readOperation()
	if err != nil || o == nil {
		t.Fatalf("operation: %+v %v", o, err)
	}
	if !r.close(o) {
		t.Fatal("the operation did not close")
	}
	o, err = r.readOperation()
	if err != nil || o == nil || o.Code != string(codePublishCodeInvalid) {
		t.Errorf("operation after close: %+v %v", o, err)
	}
	if fi, err := os.Stat(filepath.Join(r.requestsDir(), testCID+".json")); err != nil || fi.Size() != 0 {
		t.Errorf("the request was not emptied: %v %v", fi, err)
	}
	if _, err := os.Stat(publishPWPath(r.grants, testCID)); !os.IsNotExist(err) {
		t.Errorf("the credentials file is still there: %v", err)
	}
}

// TestPublishHookPluginPublishDeactivate: deactivating the publish plugin
// switches publishing off first and is blocked when that fails (PUB2, V11) —
// publishing is open to the internet and must not outlive its plugin.
func TestPublishHookPluginPublishDeactivate(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, pluginIDPublish)
	r.writePublishRecordFile(t)
	// Off refused: the deactivation is blocked, the plugin stays active.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, string(codePublishFailed)) }
	runs := len(r.runList())
	if a := r.ask(t, pluginLine(opPluginDeactivate, pluginIDPublish)); a.Code != codePublishFailed {
		t.Fatalf("deactivate with a refused off: %+v", a)
	}
	if len(r.runList()) != runs+1 {
		t.Fatalf("the off did not run the worker: %q", r.runList())
	}
	if e, found := r.registry(t, pluginIDPublish); !found || !e.Active {
		t.Fatalf("the plugin was deactivated although off was refused: %+v", e)
	}
	// Off succeeds: the deactivation goes through.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, refusalNone) }
	if a := r.ask(t, pluginLine(opPluginDeactivate, pluginIDPublish)); a.Code != codeSuccess {
		t.Fatalf("deactivate with off succeeding: %+v", a)
	}
	if e, found := r.registry(t, pluginIDPublish); !found || e.Active {
		t.Fatalf("the plugin is still active: %+v", e)
	}
}

// TestPublishHookPluginPublishRemovePurge: removing and purging the publish
// plugin have the same hook (PUB2, V11).
func TestPublishHookPluginPublishRemovePurge(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	r.installActive(t, pluginIDPublish)
	r.writePublishRecordFile(t)
	// Remove, off refused: blocked, the registry entry stays.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, string(codePublishFailed)) }
	if a := r.ask(t, pluginLine(opPluginRemove, pluginIDPublish)); a.Code != codePublishFailed {
		t.Fatalf("remove with a refused off: %+v", a)
	}
	if _, found := r.registry(t, pluginIDPublish); !found {
		t.Fatal("remove deleted the registry entry although off was refused")
	}
	// Remove, off succeeds.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, refusalNone) }
	if a := r.ask(t, pluginLine(opPluginRemove, pluginIDPublish)); a.Code != codeSuccess {
		t.Fatalf("remove with off succeeding: %+v", a)
	}
	if _, found := r.registry(t, pluginIDPublish); found {
		t.Fatal("remove kept the registry entry")
	}
	// Purge, off refused: blocked.
	r.installActive(t, pluginIDPublish)
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, string(codePublishFailed)) }
	if a := r.ask(t, pluginLine(opPluginPurge, pluginIDPublish)); a.Code != codePublishFailed {
		t.Fatalf("purge with a refused off: %+v", a)
	}
	if _, found := r.registry(t, pluginIDPublish); !found {
		t.Fatal("purge deleted the registry entry although off was refused")
	}
	// Purge, off succeeds.
	r.onRun = func(r *rig) { r.answerWorkerRequests(t, refusalNone) }
	if a := r.ask(t, pluginLine(opPluginPurge, pluginIDPublish)); a.Code != codeSuccess {
		t.Fatalf("purge with off succeeding: %+v", a)
	}
	if _, found := r.registry(t, pluginIDPublish); found {
		t.Fatal("purge kept the registry entry")
	}
}

// D-C192: the password of publish.second travels in the grants file and is
// verified by the worker against the bcrypt hash of the users file before
// anything changes — TestPublishSecond proves that a wrong password changes
// nothing. The form of the broker accepts 1 to 512 bytes (here: a short one),
// and the refusal travels back: the followed operation settles on
// publish_password_wrong, and close() removes the credentials file.
func TestPublishSecondWrongPassword(t *testing.T) {
	r := publishRig(t)
	r.onRun = func(r *rig) {
		r.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"`+opPublishSecond+`","class":"`+classContainersDeploy+
			`","code":"success","catalogue_version":`+strconv.Itoa(catalogueVersion)+`,"worker_version":"worker-34","refusal":"publish_password_wrong"}`+"\n")
	}
	// A short password passes the form of the broker (1 to 512 bytes); only
	// the hash check of the worker refuses it.
	line := `{"v":1,"op":"` + opPublishSecond + `","correlation_id":"` + testCID + `","grant":"` + testGrant +
		`","plugin":"` + pluginIDPublish + `","second":true,"password":"short"}`
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Fatalf("publish.second: %+v", a)
	}
	// The operation settles on the refusal of the worker.
	st := r.operation(t)
	if !st.Done || st.Result != codePublishPasswordWrong {
		t.Errorf("op.status: %+v, want done with %q", st, codePublishPasswordWrong)
	}
	// close() removed the credentials file as the backstop.
	if _, err := os.Stat(publishPWPath(r.grants, testCID)); !os.IsNotExist(err) {
		t.Errorf("the credentials file is still there: %v", err)
	}
}

// The attempts of publish.second are limited (B4, publishRate): six in the
// window of rateWindow, the seventh is rate_limited with the seconds to
// wait. Wrong password attempts are bounded by the same window, and each of
// them is checked against the hash before anything changes (D-C192).
func TestPublishSecondRateLimit(t *testing.T) {
	r := publishRig(t)
	r.onRun = func(r *rig) {} // the worker never answers; the next ask closes the operation before
	line := func(cid string) string {
		return `{"v":1,"op":"` + opPublishSecond + `","correlation_id":"` + cid + `","grant":"` + testGrant +
			`","plugin":"` + pluginIDPublish + `","second":true,"password":"a-throwaway-password-1"}`
	}
	for i := 1; i <= publishRate[opPublishSecond]; i++ {
		if a := r.ask(t, line(fmt.Sprintf("%016x", i))); a.Code != codeAccepted {
			t.Fatalf("attempt %d: %+v", i, a)
		}
	}
	// The next attempt inside the window is limited, with the seconds to wait.
	a := r.ask(t, line("ffffffffffffffff"))
	if a.Code != codeRateLimited || a.RetryAfterS != int(rateWindow/time.Second) {
		t.Errorf("attempt %d: %+v, want rate_limited with %d s",
			publishRate[opPublishSecond]+1, a, int(rateWindow/time.Second))
	}
}
