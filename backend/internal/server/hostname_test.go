package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
	"github.com/swingstate/oarfish/backend/internal/hostname"
	"github.com/swingstate/oarfish/backend/internal/lanset"
	"github.com/swingstate/oarfish/backend/internal/updater"
)

// ONB2 (ADR 0012 A7, ADR 0014 A9): the change of the device name in the
// service, against a fake root side. Fake names only.

const (
	nameBefore = "oarfish-test"
	nameNew    = "oarfish-test-a"
)

// nameBroker is the root side: it writes the static name file the way the
// system does, keeps the name from before, and answers with the codes of the
// catalogue.
type nameBroker struct {
	mu     sync.Mutex
	static string // the file
	kept   string
	ops    []string
	gone   bool
	calls  []string
	// what the next calls answer in place of their work, in order
	setCodes    []brokerclient.Code
	revertCode  brokerclient.Code
	confirmCode brokerclient.Code
	// setWrites: a failing set still wrote the name (the worker's end is
	// not known)
	setWrites bool
	// used are the IDs of the worker operations so far: like the real root
	// side, an ID that comes a second time is refused.
	used map[string]bool
}

// use takes the ID of a worker operation, once.
func (b *nameBroker) use(cid string) bool {
	if b.used[cid] {
		return false
	}
	if b.used == nil {
		b.used = map[string]bool{}
	}
	b.used[cid] = true
	return true
}

func newNameBroker(t *testing.T) *nameBroker {
	t.Helper()
	b := &nameBroker{static: filepath.Join(t.TempDir(), "hostname"),
		ops: []string{"status", brokerclient.OpHostnameSet, brokerclient.OpHostnameRevert, brokerclient.OpHostnameConfirm}}
	b.write(nameBefore)
	return b
}

func (b *nameBroker) write(name string) { _ = os.WriteFile(b.static, []byte(name+"\n"), 0o644) }
func (b *nameBroker) name() string {
	data, _ := os.ReadFile(b.static)
	return strings.TrimSpace(string(data))
}
func (b *nameBroker) Available() bool { return !b.gone }
func (b *nameBroker) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return brokerclient.Status{Operations: slices.Clone(b.ops)}, brokerclient.CodeSuccess
}
func (b *nameBroker) HostnameSet(_ context.Context, name, grant, cid string) (brokerclient.Code, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, "set "+grant)
	if len(b.setCodes) > 0 {
		code := b.setCodes[0]
		b.setCodes = b.setCodes[1:]
		if code != brokerclient.CodeSuccess {
			if b.setWrites {
				b.kept = b.name()
				b.write(name)
			}
			if code == brokerclient.CodeRateLimited {
				return code, 30
			}
			return code, 0
		}
	}
	if b.kept != "" {
		return brokerclient.CodeHostnamePending, 0
	}
	if name == b.name() {
		return brokerclient.CodeAlreadyInState, 0
	}
	if !b.use(cid) {
		return brokerclient.CodeBadRequest, 0
	}
	b.kept = b.name()
	b.write(name)
	return brokerclient.CodeSuccess, 0
}
func (b *nameBroker) HostnameRevert(_ context.Context, cid string) brokerclient.Code {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, "revert")
	if b.revertCode != "" {
		return b.revertCode
	}
	if b.kept == "" {
		return brokerclient.CodeAlreadyInState
	}
	if !b.use(cid) {
		return brokerclient.CodeBadRequest
	}
	b.write(b.kept)
	b.kept = ""
	return brokerclient.CodeSuccess
}
func (b *nameBroker) HostnameConfirm(context.Context, string) brokerclient.Code {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, "confirm")
	if b.confirmCode != "" {
		return b.confirmCode
	}
	if b.kept == "" {
		return brokerclient.CodeAlreadyInState
	}
	b.kept = ""
	return brokerclient.CodeSuccess
}
func (b *nameBroker) list() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.calls)
}

type nameLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *nameLog) add(msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, a := range args {
		if s, ok := a.(string); ok {
			msg += " " + s
		}
	}
	l.lines = append(l.lines, msg)
}
func (l *nameLog) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

type nameRig struct {
	b       *nameBroker
	d       *DeviceName
	cur     *hostname.Current
	log     *nameLog
	changed int
	ids     int
	exists  map[string]bool
}

func newNameRig(t *testing.T) *nameRig {
	t.Helper()
	r := &nameRig{b: newNameBroker(t), cur: &hostname.Current{}, log: &nameLog{}, exists: map[string]bool{HostnameProgram: true}}
	r.d = NewDeviceName(HostnameConfig{
		Broker: r.b, Current: r.cur, StaticPath: r.b.static,
		Kernel:  func() string { return nameBefore },
		Changed: func() { r.changed++ },
		Exists:  func(p string) bool { return r.exists[p] },
		NewID:   func() string { r.ids++; return fmt.Sprintf("%016x", r.ids) },
		Log:     r.log.add,
	})
	return r
}

// Each change comes with an ID of its own, as each request does.
const (
	nameCID     = "0123456789abcdef"
	nameNextCID = "0123456789abcdf0"
)

func nameCode(t *testing.T, err error) string {
	t.Helper()
	ne, ok := err.(*lanset.NameError)
	if !ok {
		t.Fatalf("error %v is no NameError", err)
	}
	return ne.Code
}

// H-1: the service shows the name of its start until an operation ran, then
// the static name the system wrote.
func TestDeviceNameFollowsTheStaticName(t *testing.T) {
	r := newNameRig(t)
	if r.d.Name() != nameBefore {
		t.Fatalf("name at start %q", r.d.Name())
	}
	if err := r.d.Set(testGrant, nameCID, nameNew); err != nil {
		t.Fatal(err)
	}
	if r.d.Name() != nameNew || r.changed != 1 {
		t.Fatalf("after set: %q, %d", r.d.Name(), r.changed)
	}
	if err := r.d.Revert(nameCID); err != nil {
		t.Fatal(err)
	}
	if r.d.Name() != nameBefore || r.changed != 2 || r.b.name() != nameBefore {
		t.Fatalf("after revert: %q, %d", r.d.Name(), r.changed)
	}
	if err := r.d.Set(testGrant, nameNextCID, nameNew); err != nil {
		t.Fatal(err)
	}
	if err := r.d.Confirm(nameNextCID); err != nil {
		t.Fatal(err)
	}
	if got := r.b.list(); !slices.Equal(got, []string{"set " + testGrant, "revert", "set " + testGrant, "confirm"}) {
		t.Fatalf("calls %v", got)
	}
	// A static name that is not usable changes nothing.
	r.b.write("Not A Name")
	_ = r.d.Revert(nameCID)
	if r.d.Name() != nameNew {
		t.Fatalf("an unusable static name was taken: %q", r.d.Name())
	}
	if strings.Contains(r.log.all(), "oarfish-test") || strings.Contains(r.log.all(), "Not A Name") {
		t.Errorf("a log line carries a name:\n%s", r.log.all())
	}
}

// What the root side refuses before anything changed, and what the service
// answers.
func TestDeviceNameSetRefusals(t *testing.T) {
	for code, want := range map[brokerclient.Code]string{
		brokerclient.CodeHostnameInvalid:     "hostname_invalid",
		brokerclient.CodeAlreadyInState:      "already_in_state",
		brokerclient.CodeAdminRequired:       "admin_required",
		brokerclient.CodeBusy:                "busy",
		brokerclient.CodeRateLimited:         "rate_limited",
		brokerclient.CodeOperationUnknown:    lanset.NameUnavailable,
		brokerclient.CodeHostnameUnsupported: lanset.NameUnavailable,
	} {
		r := newNameRig(t)
		r.b.setCodes = []brokerclient.Code{code}
		err := r.d.Set(testGrant, nameCID, nameNew)
		if got := nameCode(t, err); got != want {
			t.Errorf("%s: %s", code, got)
		}
		if code == brokerclient.CodeRateLimited && err.(*lanset.NameError).RetryAfter != 30 {
			t.Errorf("retry after %d", err.(*lanset.NameError).RetryAfter)
		}
		if got := r.b.list(); len(got) != 1 || r.changed != 0 || r.d.Name() != nameBefore {
			t.Errorf("%s: calls %v, changed %d", code, got, r.changed)
		}
		if strings.Contains(err.Error(), nameNew) {
			t.Errorf("%s: the error text carries the name", code)
		}
	}
	r := newNameRig(t)
	r.b.gone = true
	if got := nameCode(t, r.d.Set(testGrant, nameCID, nameNew)); got != lanset.NameUnavailable || len(r.b.list()) != 0 {
		t.Errorf("no broker: %s", got)
	}
	if nameCode(t, r.d.Revert(nameCID)) != lanset.NameUnavailable || nameCode(t, r.d.Confirm(nameCID)) != lanset.NameUnavailable {
		t.Error("no broker: revert and confirm must fail")
	}
}

// An answer that does not say whether the name was set: the name from before
// is asked back, and the service follows what the system holds.
func TestDeviceNameSetWithAnUnknownEnd(t *testing.T) {
	for _, code := range []brokerclient.Code{brokerclient.CodeTimeout, brokerclient.CodeInternal, brokerclient.CodeHostnameFailed,
		brokerclient.CodeEndedWithoutResult, brokerclient.CodeResultInvalid, brokerclient.CodeUnavailable} {
		r := newNameRig(t)
		r.b.setCodes, r.b.setWrites = []brokerclient.Code{code}, true
		if got := nameCode(t, r.d.Set(testGrant, nameCID, nameNew)); got != "hostname_failed" {
			t.Errorf("%s: %s", code, got)
		}
		if got := r.b.list(); !slices.Equal(got, []string{"set " + testGrant, "revert"}) {
			t.Errorf("%s: calls %v", code, got)
		}
		if r.b.name() != nameBefore || r.d.Name() != nameBefore || r.changed != 1 {
			t.Errorf("%s: the name is %q for the system and %q for the service", code, r.b.name(), r.d.Name())
		}
	}
	// The name from before cannot be asked back either: the service shows
	// what the system holds, which is the new name.
	r := newNameRig(t)
	r.b.setCodes, r.b.setWrites, r.b.revertCode = []brokerclient.Code{brokerclient.CodeTimeout}, true, brokerclient.CodeTimeout
	if got := nameCode(t, r.d.Set(testGrant, nameCID, nameNew)); got != "hostname_failed" {
		t.Errorf("%s", got)
	}
	if r.d.Name() != nameNew {
		t.Errorf("the service shows %q, the system holds %q", r.d.Name(), r.b.name())
	}
}

// A root side that still keeps a name from a change the service no longer
// waits for (its confirmation was not heard) is told to forget it, once.
func TestDeviceNameSetAfterALostConfirmation(t *testing.T) {
	r := newNameRig(t)
	_ = r.d.Set(testGrant, nameCID, nameNew)
	r.b.confirmCode = brokerclient.CodeTimeout
	if r.d.Confirm(nameCID) == nil {
		t.Fatal("the lost confirmation must be an error")
	}
	r.b.confirmCode = ""
	if err := r.d.Set(testGrant, nameNextCID, "oarfish-test-b"); err != nil {
		t.Fatal(err)
	}
	if got := r.b.list(); !slices.Equal(got, []string{"set " + testGrant, "confirm", "set " + testGrant, "confirm", "set " + testGrant}) {
		t.Fatalf("calls %v", got)
	}
	if r.d.Name() != "oarfish-test-b" || r.b.kept != nameNew {
		t.Fatalf("name %q, kept %q", r.d.Name(), r.b.kept)
	}
	// When the root side cannot forget it, the change is refused and nothing
	// is tried twice.
	r = newNameRig(t)
	_ = r.d.Set(testGrant, nameCID, nameNew)
	r.b.confirmCode = brokerclient.CodeTimeout
	if got := nameCode(t, r.d.Set(testGrant, nameNextCID, "oarfish-test-b")); got != "hostname_pending" {
		t.Fatalf("%s", got)
	}
	if got := r.b.list(); len(got) != 3 {
		t.Fatalf("calls %v", got)
	}
}

// ORB-GEN-004: the function is offered only when the broker answers, names
// the three operations, and the system has the program.
func TestDeviceNameReason(t *testing.T) {
	ctx := context.Background()
	r := newNameRig(t)
	if got := r.d.check(ctx); got != "" {
		t.Fatalf("reason %q", got)
	}
	r.exists[HostnameProgram] = false
	if got := r.d.check(ctx); got != HostnameNotSupported {
		t.Fatalf("no program: %q", got)
	}
	for _, missing := range []string{brokerclient.OpHostnameSet, brokerclient.OpHostnameRevert, brokerclient.OpHostnameConfirm} {
		r = newNameRig(t)
		r.b.ops = slices.DeleteFunc(r.b.ops, func(s string) bool { return s == missing })
		if got := r.d.check(ctx); got != HostnameNeedsComponentSet {
			t.Fatalf("without %s: %q", missing, got)
		}
	}
	r = newNameRig(t)
	r.b.gone = true
	if got := r.d.Reason(ctx); got != HostnameBrokerUnavailable {
		t.Fatalf("no broker: %q", got)
	}
	// Reason is kept for a moment: the broker is not asked with every load.
	r.b.gone = false
	if got := r.d.Reason(ctx); got != HostnameBrokerUnavailable {
		t.Fatalf("the kept reason: %q", got)
	}
	if r.d.Responder() || r.d.Tailscale() {
		t.Error("signs without their sockets")
	}
	r.exists[responderSocket], r.exists[tailscaleSocket] = true, true
	if !r.d.Responder() || !r.d.Tailscale() {
		t.Error("the sockets are not seen")
	}
}

// The whole flow over HTTP.

type nameUpdates struct{ running bool }

func (u *nameUpdates) Activity(context.Context) updater.Activity {
	return updater.Activity{Running: u.running}
}

type nameFixture struct {
	*laneFixture
	rig     *nameRig
	ctl     *lanset.Controller
	admin   *fakeAdmin
	updates *nameUpdates
}

func newNameFixture(t *testing.T) *nameFixture {
	t.Helper()
	c := clocktest.New()
	a := newTestAuth(t, c)
	l, err := audit.Open(a.stateDir, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	rig := newNameRig(t)
	ctl, err := lanset.Open(lanset.Config{StateDir: a.stateDir, Clock: c, Net: &netStub{}, Names: rig.d, Audit: l.Record, Log: rig.log.add})
	if err != nil {
		t.Fatal(err)
	}
	adm, up := &fakeAdmin{}, &nameUpdates{}
	f := &laneFixture{t: t, clock: c, auth: a, audit: l, lanes: LANStatus{Addresses: []string{"192.0.2.7"}}}
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Oarfish</title>")}}
	f.base = NewHandler(assets, WithAuth(a.m), WithAudit(l), WithDevice(fakeDevice{id: "generic"}), WithAdmin(adm), WithSettings(ctl),
		WithHostname(rig.d, up), WithLAN(func() LANStatus { return f.lanes }))
	// The Host check of the LAN listener uses the name the service uses.
	f.lan = OnLAN(f.base, LANListener{Addr: netip.MustParseAddr("192.0.2.7"), Port: "8484", Hostname: rig.d.Name})
	f.setup()
	return &nameFixture{laneFixture: f, rig: rig, ctl: ctl, admin: adm, updates: up}
}

// send calls a settings route over the LAN listener under a Host name.
func (f *nameFixture) send(s session, host, method, path, body string) *httptest.ResponseRecorder {
	return f.do(lr{method: method, path: path, body: body, host: host, header: map[string]string{csrfHeader: s.csrf},
		cookies: []*http.Cookie{{Name: cookieNameTLS, Value: s.token}}})
}

func (f *nameFixture) view(rec *httptest.ResponseRecorder) settingsView {
	f.t.Helper()
	if rec.Code != http.StatusOK {
		f.t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	return settingsView_(f.t, rec)
}

func setName(name string) string {
	b, _ := json.Marshal(map[string]string{"op": "set_hostname", "hostname": name})
	return string(b)
}

const (
	byAddress = "192.0.2.7:8484"
	byOldName = nameBefore + ".local:8484"
	byNewName = nameNew + ".local:8484"
)

func TestHostnameChangeConfirmedUnderTheNewName(t *testing.T) {
	f := newNameFixture(t)
	s := sessionOf(t, f.login(lr{}, testPassword))
	v := f.view(f.send(s, byOldName, http.MethodGet, settingsPath, ""))
	if v.Hostname == nil || v.Hostname.Name != nameBefore || v.Hostname.Reason != "" || v.Hostname.Local || v.Hostname.Tailscale {
		t.Fatalf("hostname before: %+v", v.Hostname)
	}
	v = f.view(f.send(s, byOldName, http.MethodPost, settingsPath, setName(nameNew)))
	if v.Hostname.Name != nameNew || v.Pending == nil || v.Pending.Kind != "hostname" || v.Pending.RemainingSeconds != 180 || v.Pending.WindowSeconds != 180 {
		t.Fatalf("after the change: %+v %+v", v.Hostname, v.Pending)
	}
	if f.rig.b.name() != nameNew || f.rig.changed != 1 {
		t.Fatal("the root side was not asked, or the listeners were not told")
	}
	// The Host check follows at once (H-4): the name from before is refused
	// with the existing answer, the address and the new name work.
	if rec := f.send(s, byOldName, http.MethodGet, settingsPath, ""); rec.Code != http.StatusMisdirectedRequest && rec.Code != http.StatusForbidden && rec.Code != http.StatusBadRequest {
		t.Fatalf("under the name from before: %d %s", rec.Code, rec.Body)
	} else if !strings.Contains(rec.Body.String(), "host_rejected") {
		t.Fatalf("under the name from before: %s", rec.Body)
	}
	f.view(f.send(s, byAddress, http.MethodGet, settingsPath, ""))
	// The session and its administration mode are the ones from before: the
	// confirmation under the new name needs no new sign-in.
	v = f.view(f.send(s, byNewName, http.MethodPost, settingsPath+"/confirm", `{}`))
	if v.Pending != nil || v.Notice != nil || v.Hostname.Name != nameNew {
		t.Fatalf("after the confirmation: %+v", v)
	}
	f.clock.Advance(lanset.Window)
	if f.rig.b.name() != nameNew || f.rig.b.kept != "" {
		t.Fatal("a confirmed name was taken back, or the root side still keeps the one from before")
	}
	if got := f.rig.b.list(); !slices.Equal(got, []string{"set " + testGrant, "confirm"}) {
		t.Fatalf("calls %v", got)
	}
}

func TestHostnameChangeConfirmedByAnAddress(t *testing.T) {
	f := newNameFixture(t)
	s := sessionOf(t, f.login(lr{}, testPassword))
	f.view(f.send(s, byAddress, http.MethodPost, settingsPath, setName(nameNew)))
	v := f.view(f.send(s, byAddress, http.MethodPost, settingsPath+"/confirm", `{}`))
	if v.Pending != nil || v.Hostname.Name != nameNew {
		t.Fatalf("%+v", v)
	}
}

func TestHostnameChangeNotConfirmedIsTakenBack(t *testing.T) {
	f := newNameFixture(t)
	s := sessionOf(t, f.login(lr{}, testPassword))
	f.view(f.send(s, byAddress, http.MethodPost, settingsPath, setName(nameNew)))
	f.clock.Advance(lanset.Window)
	v := f.view(f.send(s, byOldName, http.MethodGet, settingsPath, ""))
	if v.Pending != nil || v.Notice == nil || v.Notice.Kind != "hostname" || v.Hostname.Name != nameBefore {
		t.Fatalf("after 3 minutes: %+v %+v", v.Notice, v.Hostname)
	}
	if f.rig.b.name() != nameBefore || f.rig.changed != 2 {
		t.Fatalf("the name is %q, listeners told %d times", f.rig.b.name(), f.rig.changed)
	}
	if rec := f.send(s, byNewName, http.MethodGet, settingsPath, ""); !strings.Contains(rec.Body.String(), "host_rejected") {
		t.Fatalf("under the name that was taken back: %d %s", rec.Code, rec.Body)
	}
	// The root side cannot bring it back: the notice says that the name stays.
	f = newNameFixture(t)
	s = sessionOf(t, f.login(lr{}, testPassword))
	f.view(f.send(s, byAddress, http.MethodPost, settingsPath, setName(nameNew)))
	f.rig.b.revertCode = brokerclient.CodeOperationUnknown
	f.clock.Advance(lanset.Window)
	v = f.view(f.send(s, byAddress, http.MethodGet, settingsPath, ""))
	if v.Notice == nil || v.Notice.Kind != "hostname_kept" || v.Hostname.Name != nameNew {
		t.Fatalf("a name that stays: %+v %+v", v.Notice, v.Hostname)
	}
}

func TestHostnameRouteRefusals(t *testing.T) {
	f := newNameFixture(t)
	s := sessionOf(t, f.login(lr{}, testPassword))
	post := func(body string) *httptest.ResponseRecorder {
		return f.send(s, byAddress, http.MethodPost, settingsPath, body)
	}
	code := func(rec *httptest.ResponseRecorder) string {
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
			Code string `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		if e.Error.Code != "" {
			return e.Error.Code
		}
		return e.Code
	}
	// The body is strict.
	for _, body := range []string{
		`{"op":"set_hostname"}`, `{"op":"set_hostname","hostname":"a","lan":"on"}`, `{"op":"set_lan","hostname":"a"}`,
		`{"op":"set_hostname","hostname":7}`, `{"op":"set_hostname","hostname":"a","name":"b"}`, `{"op":"set_hostname","hostname":"a","tailnet":"on"}`,
		`{"op":"set_hostname","hostname":"a","update_notice":"on"}`,
	} {
		if rec := post(body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
	// The administration mode comes before the name.
	f.admin.closed = true
	if rec := post(setName("Not A Name")); rec.Code != http.StatusForbidden || code(rec) != "admin_required" {
		t.Errorf("without the mode: %d %s", rec.Code, rec.Body)
	}
	f.admin.closed = false
	// The rule: nothing reaches the root side.
	for _, name := range []string{"", "Oarfish", "a b", "a;reboot", "-a", "a-", "123", "localhost", "a.b", strings.Repeat("a", 64), "ä", "a\n"} {
		rec := post(setName(name))
		if rec.Code != http.StatusUnprocessableEntity || code(rec) != "hostname_invalid" {
			t.Errorf("%q: %d %s", name, rec.Code, rec.Body)
		}
		// The correlation ID is random hex and can hold "123" by chance.
		said := strings.ReplaceAll(rec.Body.String(), rec.Header().Get("X-Correlation-Id"), "")
		if name != "" && strings.Contains(said, name) {
			t.Errorf("%q: the answer repeats the name", name)
		}
	}
	// A running update.
	f.updates.running = true
	if rec := post(setName(nameNew)); rec.Code != http.StatusConflict || code(rec) != "update_running" {
		t.Errorf("while an update runs: %d %s", rec.Code, rec.Body)
	}
	f.updates.running = false
	if len(f.rig.b.list()) != 0 {
		t.Fatalf("the root side was asked: %v", f.rig.b.list())
	}
	// The name the device has.
	if rec := post(setName(nameBefore)); rec.Code != http.StatusConflict || code(rec) != "already_in_state" {
		t.Errorf("the same name: %d %s", rec.Code, rec.Body)
	}
	// The limit of the root side.
	f.rig.b.setCodes = []brokerclient.Code{brokerclient.CodeRateLimited}
	if rec := post(setName(nameNew)); rec.Code != http.StatusTooManyRequests || code(rec) != "rate_limited" || !strings.Contains(rec.Body.String(), `"retry_after_seconds":30`) {
		t.Errorf("the limit: %d %s", rec.Code, rec.Body)
	}
	// The worker fails.
	f.rig.b.setCodes = []brokerclient.Code{brokerclient.CodeHostnameFailed}
	if rec := post(setName(nameNew)); rec.Code != http.StatusInternalServerError || code(rec) != "hostname_failed" {
		t.Errorf("a failure: %d %s", rec.Code, rec.Body)
	}
	// A broker without the operations.
	f.rig.b.setCodes = []brokerclient.Code{brokerclient.CodeOperationUnknown}
	if rec := post(setName(nameNew)); rec.Code != http.StatusConflict || code(rec) != "hostname_unavailable" {
		t.Errorf("no operation: %d %s", rec.Code, rec.Body)
	}
	if f.ctl.State().Pending != nil {
		t.Fatal("a refused change waits")
	}
	// One change at a time.
	f.view(post(setName(nameNew)))
	if rec := post(setName("oarfish-test-b")); rec.Code != http.StatusConflict || code(rec) != "change_pending" {
		t.Errorf("a second change: %d %s", rec.Code, rec.Body)
	}
	if rec := post(`{"op":"set_lan","lan":"on"}`); rec.Code != http.StatusConflict || code(rec) != "change_pending" {
		t.Errorf("lan while a name waits: %d %s", rec.Code, rec.Body)
	}
}

// A build without the function: the member is null and the operation is not
// part of the route.
func TestHostnameAbsentWithoutTheFunction(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	rec := f.send(s, false, http.MethodGet, settingsPath, "")
	if !strings.Contains(rec.Body.String(), `"hostname":null`) {
		t.Fatalf("view: %s", rec.Body)
	}
	if rec := f.send(s, false, http.MethodPost, settingsPath, setName(nameNew)); rec.Code != http.StatusBadRequest {
		t.Fatalf("the operation: %d %s", rec.Code, rec.Body)
	}
}

// The name is in no audit entry, no log line and no stored file of the
// service, in any phase; the audit names the setting.
func TestHostnameLeavesNoNameBehind(t *testing.T) {
	f := newNameFixture(t)
	s := sessionOf(t, f.login(lr{}, testPassword))
	f.admin.closed = true
	f.send(s, byAddress, http.MethodPost, settingsPath, setName(nameNew))
	f.admin.closed = false
	f.send(s, byAddress, http.MethodPost, settingsPath, setName("Not A Name"))
	f.send(s, byAddress, http.MethodPost, settingsPath, setName(nameBefore))
	f.send(s, byAddress, http.MethodPost, settingsPath, setName(nameNew))
	f.send(s, byAddress, http.MethodPost, settingsPath, setName("oarfish-test-b"))
	settingsFile, _ := os.ReadFile(filepath.Join(f.auth.stateDir, "settings.json"))
	f.send(s, byNewName, http.MethodPost, settingsPath+"/confirm", `{}`)
	f.send(s, byAddress, http.MethodPost, settingsPath, setName("oarfish-test-b"))
	f.clock.Advance(lanset.Window)
	f.rig.b.revertCode = brokerclient.CodeTimeout
	f.send(s, byAddress, http.MethodPost, settingsPath, setName("oarfish-test-c"))
	f.clock.Advance(lanset.Window)
	f.audit.Flush()

	var got []string
	for _, m := range readLines(t, f.auth.stateDir, audit.FileName) {
		if target := m["target"].(string); strings.HasPrefix(target, "settings") {
			got = append(got, m["action"].(string)+" "+target+" "+m["result"].(string))
		}
	}
	want := []string{
		"setting_changed settings/hostname admin_required",
		"setting_changed settings/hostname error",
		"setting_changed settings/hostname already_in_state",
		"setting_changed settings/hostname success",
		"setting_changed settings/hostname change_pending",
		"setting_confirmed settings/hostname success",
		"setting_changed settings/hostname success",
		"setting_rolled_back settings/hostname rolled_back",
		"setting_changed settings/hostname success",
		"setting_rolled_back settings/hostname rollback_failed",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("audit:\n%q\nwant:\n%q", got, want)
	}
	if !strings.Contains(string(settingsFile), `"kind":"hostname"`) {
		t.Fatalf("the settings file while the change waits: %s", settingsFile)
	}
	stored := string(settingsFile)
	files := 0
	_ = filepath.WalkDir(f.auth.stateDir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			data, _ := os.ReadFile(path)
			stored += string(data)
			files++
		}
		return nil
	})
	if files < 3 || !strings.Contains(stored, "settings/hostname") {
		t.Fatalf("%d stored files read; the audit log must be one of them", files)
	}
	for _, text := range []string{stored, f.rig.log.all()} {
		if strings.Contains(text, "oarfish-test") || strings.Contains(text, "Not A Name") {
			t.Errorf("a stored file or a log line carries a name:\n%s", text)
		}
	}
}
