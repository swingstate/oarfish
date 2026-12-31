package brokerclient

import (
	"context"
	"strings"
	"testing"
)

// The requests and answers of publishing apps (ADR 0030 V7; PUB2): every
// operation names the plugin, the members of its set go also empty, and
// nothing but ids and the credentials of the extra login leaves the core.

const publishStateDoc = `{"setup":true,"base":"home.example.org","user":"name","second":true,"off":false,"pending":false,` +
	`"proxy":{"running":true,"pinned":true},"login":{"running":true,"pinned":false},` +
	`"apps":[{"app":"jellyfin","sub":"fotos","login":"extra","class":"own","up":true}],"classes":{"jellyfin":"own"}}`

const publishStateFresh = `{"setup":false,"second":false,"off":false,"pending":false,` +
	`"proxy":{"running":false,"pinned":false},"login":{"running":false,"pinned":false},"apps":[],"classes":{}}`

func TestPublishRequests(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"accepted"}`+"\n"))
	c := client(f.path)
	ctx := context.Background()
	args := PublishArgs{Base: "home.example.org", User: "name", Password: "fake-password-123", Second: true,
		App: "jellyfin", Sub: "fotos", Login: "extra", Code: "123456"}
	for _, op := range []string{OpPublishSetup, OpPublishAdd, OpPublishChange, OpPublishRemove, OpPublishOff,
		OpPublishOn, OpPublishUnlock, OpPublishUpdate, OpPublishSecond, OpPublishSecondConfirm} {
		if got := c.Publish(ctx, op, args, testGrant, hostCID); got != CodeAccepted {
			t.Fatalf("%s: %s", op, got)
		}
	}
	if _, got := c.PublishStatus(ctx, hostCID); got != CodeInternal {
		// The one answer is accepted, which publish.status never answers.
		t.Fatalf("status: %s", got)
	}
	head := func(op string) string {
		return `{"v":1,"op":"` + op + `","correlation_id":"` + hostCID + `","grant":"` + testGrant + `","plugin":"publish"`
	}
	want := []string{
		head(OpPublishSetup) + `,"base":"home.example.org","user":"name","password":"fake-password-123","second":true}` + "\n",
		head(OpPublishAdd) + `,"app":"jellyfin","sub":"fotos","login":"extra"}` + "\n",
		head(OpPublishChange) + `,"app":"jellyfin","login":"extra"}` + "\n",
		head(OpPublishRemove) + `,"app":"jellyfin"}` + "\n",
		head(OpPublishOff) + "}\n",
		head(OpPublishOn) + "}\n",
		head(OpPublishUnlock) + "}\n",
		head(OpPublishUpdate) + "}\n",
		head(OpPublishSecond) + `,"password":"fake-password-123","second":true}` + "\n",
		head(OpPublishSecondConfirm) + `,"password":"fake-password-123","code":"123456"}` + "\n",
		`{"v":1,"op":"publish.status","correlation_id":"` + hostCID + `","plugin":"publish"}` + "\n",
	}
	if len(f.lines) != len(want) {
		t.Fatalf("%d requests, want %d", len(f.lines), len(want))
	}
	for i, w := range want {
		if f.lines[i] != w {
			t.Errorf("request %d %q, want %q", i, f.lines[i], w)
		}
	}
	// Nothing but ids and the credentials leaves the core; what is not an
	// operation of the set is not sent.
	for name, got := range map[string]Code{
		"no grant":        c.Publish(ctx, OpPublishOff, PublishArgs{}, "x", hostCID),
		"no correlation":  c.Publish(ctx, OpPublishOff, PublishArgs{}, testGrant, "x"),
		"another op":      c.Publish(ctx, "publish.fly", PublishArgs{}, testGrant, hostCID),
		"status changes":  c.Publish(ctx, OpPublishStatus, PublishArgs{}, testGrant, hostCID),
		"a long password": c.Publish(ctx, OpPublishSetup, PublishArgs{Password: strings.Repeat("x", 513)}, testGrant, hostCID),
		"a long code":     c.Publish(ctx, OpPublishSecondConfirm, PublishArgs{Code: strings.Repeat("x", 1025)}, testGrant, hostCID),
	} {
		if got != CodeInternal {
			t.Errorf("%s: %s", name, got)
		}
	}
	if len(f.lines) != len(want) {
		t.Errorf("%d requests after the refusals", len(f.lines))
	}
}

func TestPublishAnswers(t *testing.T) {
	for raw, want := range map[string]Code{
		`{"v":1,"code":"accepted"}`:                        CodeAccepted,
		`{"v":1,"code":"success"}`:                         CodeSuccess,
		`{"v":1,"code":"publish_password_wrong"}`:          CodePublishPasswordWrong,
		`{"v":1,"code":"publish_second_pending"}`:          CodePublishSecondPending,
		`{"v":1,"code":"rate_limited","retry_after_s":60}`: CodeRateLimited,
		`{"v":1,"code":"nope"}`:                            CodeInternal,
		`{"v":1,"code":"accepted","url":"x"}`:              CodeInternal,
		`{"v":2,"code":"accepted"}`:                        CodeInternal,
		`{"v":1,"code":"accepted","publish":{}}`:           CodeInternal,
	} {
		f := newFakeBroker(t, answering(raw+"\n"))
		if got := client(f.path).Publish(context.Background(), OpPublishOff, PublishArgs{}, testGrant, hostCID); got != want {
			t.Errorf("%s: %s, want %s", raw, got, want)
		}
	}
}

func TestPublishStatusAnswers(t *testing.T) {
	ask := func(raw string) (PublishState, Code) {
		f := newFakeBroker(t, answering(raw+"\n"))
		return client(f.path).PublishStatus(context.Background(), hostCID)
	}
	if st, code := ask(`{"v":1,"code":"success","publish":` + publishStateDoc + `}`); code != CodeSuccess ||
		!st.Setup || st.Base != "home.example.org" || !st.Second || st.Pending || !st.Proxy.Running || st.Login.Pinned ||
		len(st.Apps) != 1 || st.Apps[0].Sub != "fotos" || st.Classes["jellyfin"] != "own" {
		t.Errorf("state: %+v %s", st, code)
	}
	if st, code := ask(`{"v":1,"code":"success","publish":` + publishStateFresh + `}`); code != CodeSuccess || st.Setup {
		t.Errorf("fresh: %+v %s", st, code)
	}
	// The one-time URI travels in the state, once.
	withURI := strings.Replace(publishStateDoc, `"classes":`, `"provisioning":"otpauth://totp/name?secret=FAKE&issuer=Oarfish","classes":`, 1)
	if st, code := ask(`{"v":1,"code":"success","publish":` + withURI + `}`); code != CodeSuccess ||
		!strings.HasPrefix(st.Provisioning, "otpauth://totp/") {
		t.Errorf("uri: %+v %s", st, code)
	}
	if _, code := ask(`{"v":1,"code":"publish_engine_missing"}`); code != CodePublishEngineMissing {
		t.Errorf("refusal: %s", code)
	}
	for name, raw := range map[string]string{
		"success without state":   `{"v":1,"code":"success"}`,
		"refusal with state":      `{"v":1,"code":"publish_engine_missing","publish":` + publishStateFresh + `}`,
		"a member more":           `{"v":1,"code":"success","publish":` + publishStateDoc + `,"x":1}`,
		"no setup member":         `{"v":1,"code":"success","publish":` + strings.Replace(publishStateDoc, `"setup":true,`, "", 1) + `}`,
		"a base of another form":  `{"v":1,"code":"success","publish":` + strings.Replace(publishStateDoc, "home.example.org", "Home Example", 1) + `}`,
		"a sub named auth":        `{"v":1,"code":"success","publish":` + strings.Replace(publishStateDoc, `"sub":"fotos"`, `"sub":"auth"`, 1) + `}`,
		"a login of another word": `{"v":1,"code":"success","publish":` + strings.Replace(publishStateDoc, `"login":"extra"`, `"login":"none"`, 1) + `}`,
		"a class of another word": `{"v":1,"code":"success","publish":` + strings.Replace(publishStateDoc, `"class":"own"`, `"class":"half"`, 1) + `}`,
		"an app member more":      `{"v":1,"code":"success","publish":` + strings.Replace(publishStateDoc, `"up":true}`, `"up":true,"port":80}`, 1) + `}`,
		"a proxy member missing":  `{"v":1,"code":"success","publish":` + strings.Replace(publishStateDoc, `"proxy":{"running":true,"pinned":true}`, `"proxy":{"running":true}`, 1) + `}`,
		"a uri of another kind":   `{"v":1,"code":"success","publish":` + strings.Replace(withURI, "otpauth://totp/", "https://x/", 1) + `}`,
		"setup without a base":    `{"v":1,"code":"success","publish":` + strings.Replace(publishStateDoc, `"base":"home.example.org",`, "", 1) + `}`,
		"not setup with a base":   `{"v":1,"code":"success","publish":` + strings.Replace(publishStateFresh, `"second":false`, `"base":"home.example.org","second":false`, 1) + `}`,
	} {
		if st, code := ask(raw); code != CodeInternal {
			t.Errorf("%s: %+v %s", name, st, code)
		}
	}
	if _, code := client("/nonexistent").PublishStatus(context.Background(), "x"); code != CodeInternal {
		t.Error("an id of another form was sent")
	}
}

// TestOperationStatusPublish: the followed publish operations have no phases
// and no steps; a setup, a second or a secondconfirm that ended with success
// answers the state, the others not.
func TestOperationStatusPublish(t *testing.T) {
	ask := func(member, code string) (Operation, Code) {
		raw := `{"v":1,"code":"` + code + `"`
		if member != "" {
			raw += `,"operation":` + member
		}
		f := newFakeBroker(t, answering(raw+"}\n"))
		return client(f.path).OperationStatus(context.Background(), hostCID, "fedcba9876543210")
	}
	running := `{"name":"publish.setup","done":false,"phase":"","step":0,"steps":0}`
	if o, code := ask(running, "success"); code != CodeSuccess || o.Done || o.Name != OpPublishSetup {
		t.Errorf("running: %+v %s", o, code)
	}
	done := `{"name":"publish.setup","done":true,"phase":"","step":0,"steps":0,"result":"success","publish":` + publishStateDoc + `}`
	if o, code := ask(done, "success"); code != CodeSuccess || !o.Done || o.Publish == nil || o.Publish.Base != "home.example.org" {
		t.Errorf("done: %+v %s", o, code)
	}
	// A switch on that ended with success answers no state.
	on := `{"name":"publish.on","done":true,"phase":"","step":0,"steps":0,"result":"success"}`
	if o, code := ask(on, "success"); code != CodeSuccess || o.Publish != nil {
		t.Errorf("on: %+v %s", o, code)
	}
	// A followed operation that ended with a refusal answers no state.
	refused := `{"name":"publish.secondconfirm","done":true,"phase":"","step":0,"steps":0,"result":"publish_code_invalid"}`
	if o, code := ask(refused, "success"); code != CodeSuccess || o.Publish != nil || o.Result != CodePublishCodeInvalid {
		t.Errorf("refused: %+v %s", o, code)
	}
	for name, member := range map[string]string{
		"setup without the state":     strings.Replace(done, `,"publish":`+publishStateDoc, "", 1),
		"on with a state":             strings.Replace(on, `"result":"success"}`, `"result":"success","publish":`+publishStateFresh+"}", 1),
		"a state on a refusal":        strings.Replace(refused, `"result":"publish_code_invalid"}`, `"result":"publish_code_invalid","publish":`+publishStateFresh+"}", 1),
		"steps of a package":          strings.Replace(running, `"steps":0`, `"steps":5`, 1),
		"a phase":                     strings.Replace(running, `"phase":""`, `"phase":"installing"`, 1),
		"a step":                      strings.Replace(running, `"step":0`, `"step":1`, 1),
		"an unknown result":           strings.Replace(refused, `"publish_code_invalid"`, `"nope"`, 1),
		"a name of another operation": strings.Replace(running, "publish.setup", "os.upgrade", 1),
	} {
		if o, code := ask(member, "success"); code != CodeInternal {
			t.Errorf("%s: %+v %s", name, o, code)
		}
	}
}

// FuzzDecodePublishState: what the broker answers is input. Nothing panics,
// and what is accepted holds its bounds.
func FuzzDecodePublishState(f *testing.F) {
	f.Add([]byte(publishStateDoc))
	f.Add([]byte(publishStateFresh))
	f.Fuzz(func(t *testing.T, raw []byte) {
		s, ok := decodePublishState(raw)
		if ok && !s.valid() {
			t.Errorf("accepted an invalid state: %+v", s)
		}
	})
}
