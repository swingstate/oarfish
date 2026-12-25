package pluginhost

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/probe"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
)

const fakePID = 4242

// fakeBroker is the broker of the tests: it records every request, keeps a
// registry, and on plugin.run connects to the core's socket and runs the
// plugin's behaviour, as systemd does with OpenFile=.
type fakeBroker struct {
	t         *testing.T
	dir       string
	mu        sync.Mutex
	available bool
	disabled  bool
	ops       []string
	reg       map[string]brokerclient.PluginState
	behaviour map[string]func(c net.Conn)
	conns     map[string]net.Conn
	requests  []string // op plugin
	runCode   brokerclient.Code
	grants    []string
	caps      [][]string
	forPlugin []string
}

func (b *fakeBroker) Available() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.available }

func (b *fakeBroker) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return brokerclient.Status{Operations: slices.Clone(b.ops), PluginsDisabled: b.disabled, PluginSystem: true}, brokerclient.CodeSuccess
}

func (b *fakeBroker) PluginList(context.Context, string) ([]brokerclient.PluginState, brokerclient.Code) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requests = append(b.requests, "plugin.list")
	if b.disabled {
		return nil, brokerclient.CodePluginsDisabled
	}
	var out []brokerclient.PluginState
	for _, p := range b.reg {
		out = append(out, p)
	}
	return out, brokerclient.CodeSuccess
}

func (b *fakeBroker) PluginDo(_ context.Context, op brokerclient.PluginOp, id string, caps []string, grant, cid string) brokerclient.Answer {
	b.mu.Lock()
	b.requests = append(b.requests, string(op)+" "+id)
	b.grants = append(b.grants, grant)
	b.caps = append(b.caps, caps)
	switch op {
	case brokerclient.PluginRun:
		if b.runCode != "" {
			c := b.runCode
			b.mu.Unlock()
			return brokerclient.Answer{Code: c}
		}
		run := b.behaviour[id]
		b.mu.Unlock()
		c, err := net.Dial("unix", filepath.Join(b.dir, id+".sock"))
		if err != nil {
			return brokerclient.Answer{Code: brokerclient.CodeJobFailed}
		}
		b.mu.Lock()
		b.conns[id] = c
		b.mu.Unlock()
		go run(c)
		return brokerclient.Answer{Code: brokerclient.CodeSuccess}
	case brokerclient.PluginStop:
		if c := b.conns[id]; c != nil {
			_ = c.Close()
			delete(b.conns, id)
		}
	case brokerclient.PluginInstall:
		b.reg[id] = brokerclient.PluginState{ID: id, Installed: true, Granted: caps}
	case brokerclient.PluginGrant:
		p := b.reg[id]
		p.Granted = append(p.Granted, caps...)
		b.reg[id] = p
	case brokerclient.PluginActivate:
		p := b.reg[id]
		p.Active = true
		b.reg[id] = p
	case brokerclient.PluginRemove, brokerclient.PluginPurge:
		delete(b.reg, id)
	}
	b.mu.Unlock()
	return brokerclient.Answer{Code: brokerclient.CodeSuccess}
}

func (b *fakeBroker) DoForPlugin(_ context.Context, op brokerclient.Op, unit, grant, cid, plugin string) brokerclient.Answer {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.forPlugin = append(b.forPlugin, string(op)+" "+unit+" "+plugin)
	return brokerclient.Answer{Code: brokerclient.CodeSuccess}
}

func (b *fakeBroker) count(prefix string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, r := range b.requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

type fakeAudit struct {
	mu sync.Mutex
	ev []audit.Event
}

func (a *fakeAudit) Record(e audit.Event) { a.mu.Lock(); a.ev = append(a.ev, e); a.mu.Unlock() }

func (a *fakeAudit) failures() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, e := range a.ev {
		if e.Action == audit.PluginFailed {
			if e.Plugin == "" || audit.PluginTarget(e.Plugin) != e.Target {
				panic("plugin_failed without its plugin: " + e.Plugin) // ADR 0009 A12
			}
			n++
		}
	}
	return n
}

// renamed is the probe's files under another id, without the diagnostic
// provider (only probe may provide it).
func renamed(t *testing.T, id string) manifest.Builtin {
	t.Helper()
	b, _ := manifest.BuiltinFiles("probe")
	re := func(s []byte) []byte { return []byte(strings.ReplaceAll(string(s), "plg.probe.", "plg."+id+".")) }
	var m map[string]any
	if err := json.Unmarshal(re(b.Manifest), &m); err != nil {
		t.Fatal(err)
	}
	m["id"] = id
	var keep []any
	for _, c := range m["contributions"].([]any) {
		if c.(map[string]any)["point"] != "provider" {
			keep = append(keep, c)
		}
	}
	m["contributions"] = keep
	data, _ := json.Marshal(m)
	texts := fstest.MapFS{}
	for _, name := range []string{"de.json", "en.json"} {
		raw, err := fs.ReadFile(b.Texts, name)
		if err != nil {
			t.Fatal(err)
		}
		texts[name] = &fstest.MapFile{Data: re(raw)}
	}
	return manifest.Builtin{ID: id, Manifest: data, Texts: texts}
}

type env struct {
	t     *testing.T
	h     *Host
	b     *fakeBroker
	clk   *clocktest.Fake
	audit *fakeAudit
	calls map[string]int
	mu    sync.Mutex
	pid   int
	uid   int
}

func serveWith(p sdk.Plugin, o sdk.Options) func(net.Conn) {
	return func(c net.Conn) { _ = sdk.Serve(c, p, o) }
}

func newEnv(t *testing.T, mutate ...func(*Config)) *env {
	t.Helper()
	// a short path: the socket path is limited to about 100 bytes
	base, err := os.MkdirTemp("", "ph")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	dir := filepath.Join(base, "p")
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, clk: clocktest.New(), audit: &fakeAudit{}, calls: map[string]int{}, pid: fakePID}
	ops := append(slices.Clone(neededOps), "status")
	e.b = &fakeBroker{t: t, dir: dir, available: true, ops: ops,
		reg: map[string]brokerclient.PluginState{
			"probe": {ID: "probe", Installed: true, Active: true, Granted: []string{"system.read"}},
			"beta":  {ID: "beta", Installed: true, Active: true, Granted: []string{"system.read"}},
			"gamma": {ID: "gamma", Installed: true, Active: true, Granted: []string{"system.read"}},
		},
		behaviour: map[string]func(net.Conn){
			"probe": serveWith(probe.Plugin(t.TempDir()), sdk.Options{}),
			"beta":  serveWith(probe.Plugin(""), sdk.Options{}),
			"gamma": serveWith(probe.Plugin(""), sdk.Options{}),
		},
		conns: map[string]net.Conn{}}
	// beta and gamma answer as probe, under their own id
	for _, id := range []string{"beta", "gamma"} {
		p := probe.Plugin("")
		p.ID = id
		e.b.behaviour[id] = serveWith(renamedPlugin(p, id), sdk.Options{})
	}
	b, _ := manifest.BuiltinFiles("probe")
	cfg := Config{
		Broker:    e.b,
		MainPID:   func(unit string) (int, error) { return fakePID, nil },
		Platform:  Platform{Arch: "arm64", OSAdapter: "raspberry_pi_os", Board: "pi_zero_2_w", Detected: []string{"systemd"}},
		Vocab:     v,
		Audit:     e.audit,
		Clock:     e.clk,
		SocketDir: dir,
		Builtins:  []manifest.Builtin{b, renamed(t, "beta"), renamed(t, "gamma")},
		Calls: map[string]Call{
			"system.summary": {
				Capability: func(map[string]string) (string, bool) { return "system.read", true },
				Run: func(context.Context, CallEnv, map[string]string) (any, string) {
					e.count("system.summary")
					return map[string]any{"memory_used_ratio": 0.5}, ""
				},
			},
			"service.restart": {
				Capability: func(a map[string]string) (string, bool) {
					u := a["unit"]
					return "service.control:" + u, u != ""
				},
				Family:   "service.control",
				Changing: true,
				Run: func(ctx context.Context, ce CallEnv, a map[string]string) (any, string) {
					e.count("service.restart")
					e.b.DoForPlugin(ctx, brokerclient.OpRestart, a["unit"], ce.Grant, ce.CID, ce.Plugin)
					return map[string]any{}, ""
				},
			},
			"host.read": {
				Capability: func(map[string]string) (string, bool) { return "system.read", true },
				Privileged: true,
				Run: func(context.Context, CallEnv, map[string]string) (any, string) {
					e.count("host.read")
					return map[string]any{"ok": true}, ""
				},
			},
		},
	}
	cfg.peer = func(conn) (int, int, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.uid, e.pid, nil
	}
	cfg.offerDiagnostics = true
	cfg.startDeadline = 500 * time.Millisecond
	cfg.viewDeadline = 500 * time.Millisecond
	cfg.actionDeadline = 500 * time.Millisecond
	for _, m := range mutate {
		m(&cfg)
	}
	e.h = New(cfg)
	e.h.Start(context.Background())
	t.Cleanup(e.h.stopAllLocal)
	return e
}

// renamedPlugin keeps the probe's handlers; the keys of its answers are
// renamed to the plugin's own prefix.
func renamedPlugin(p sdk.Plugin, id string) sdk.Plugin {
	wrap := func(h sdk.ViewHandler) sdk.ViewHandler {
		return func(ctx context.Context, x *sdk.Exchange) ([]sdk.Element, error) {
			els, err := h(ctx, x)
			if err != nil {
				return nil, err
			}
			b, _ := json.Marshal(els)
			b = []byte(strings.ReplaceAll(string(b), "plg.probe.", "plg."+id+"."))
			var out []sdk.Element
			_ = json.Unmarshal(b, &out)
			return out, nil
		}
	}
	views := map[string]sdk.ViewHandler{}
	for k, h := range p.Views {
		views[k] = wrap(h)
	}
	p.Views = views
	p.Providers = nil
	return p
}

func (e *env) count(name string) {
	e.mu.Lock()
	e.calls[name]++
	e.mu.Unlock()
}

func (e *env) called(name string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls[name]
}

func (e *env) view(id, point, view string) (ViewAnswer, error) {
	return e.h.View(context.Background(), ViewRequest{ID: id, Point: point, View: view})
}

// rawPlugin is a plugin that speaks the protocol by hand: hello, then f.
func rawPlugin(id string, f func(c net.Conn, read func() map[string]any)) func(net.Conn) {
	return func(c net.Conn) {
		defer c.Close()
		_, _ = c.Write([]byte(`{"type":"hello","plugin":"` + id + `","protocol":1}` + "\n"))
		buf := make([]byte, 0, 4096)
		read := func() map[string]any {
			for {
				if i := strings.IndexByte(string(buf), '\n'); i >= 0 {
					line := buf[:i]
					buf = buf[i+1:]
					var m map[string]any
					_ = json.Unmarshal(line, &m)
					return m
				}
				tmp := make([]byte, 4096)
				n, err := c.Read(tmp)
				if err != nil {
					return nil
				}
				buf = append(buf, tmp[:n]...)
			}
		}
		f(c, read)
	}
}

func write(c net.Conn, s string) { _, _ = c.Write([]byte(s + "\n")) }

// --- start and system state ---

// At its start the core sends plugin.stop_all and reads the registry; it
// starts no plugin.
func TestStartStopsAllAndStartsNothing(t *testing.T) {
	e := newEnv(t)
	if e.b.count("plugin.stop_all") != 1 || e.b.count("plugin.run") != 0 {
		t.Fatalf("requests %v", e.b.requests)
	}
	o := e.h.Overview(context.Background(), false)
	if o.System != SystemOK || !o.AnyAvailable || len(o.Plugins) != 3 {
		t.Fatalf("%+v", o)
	}
	if e.clk.Pending() != 0 {
		t.Fatal("the host keeps a timer")
	}
}

// The emergency switch: nothing starts, the page says so.
func TestEmergencySwitchStartsNothing(t *testing.T) {
	e := newEnv(t)
	e.b.mu.Lock()
	e.b.disabled = true
	e.b.mu.Unlock()
	e.clk.Advance(RegistryMinAge)
	if o := e.h.Overview(context.Background(), true); o.System != SystemDisabled {
		t.Fatalf("system %s", o.System)
	}
	if _, err := e.view("probe", "page", "start"); !errors.Is(err, ErrSystem) {
		t.Fatalf("got %v", err)
	}
	if e.b.count("plugin.run") != 0 {
		t.Fatal("a plugin was started under the switch")
	}
}

// An unreachable broker: nothing starts.
func TestUnreachableBrokerStartsNothing(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.Broker.(*fakeBroker).available = false })
	if o := e.h.Overview(context.Background(), true); o.System != SystemUnreachable {
		t.Fatalf("system %s", o.System)
	}
	if _, err := e.view("probe", "page", "start"); !errors.Is(err, ErrSystem) {
		t.Fatalf("got %v", err)
	}
	if e.b.count("plugin.run") != 0 {
		t.Fatal("started")
	}
}

// A broker without the plugin operations (too old) is unreachable for the
// plugin system.
func TestOldBrokerIsUnreachable(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.Broker.(*fakeBroker).ops = []string{"status", "service.start"} })
	if o := e.h.Overview(context.Background(), false); o.System != SystemUnreachable {
		t.Fatalf("system %s", o.System)
	}
}

// The states of P6 from manifest, platform and registry.
func TestStates(t *testing.T) {
	e := newEnv(t)
	set := func(id string, s brokerclient.PluginState, ok bool) {
		e.b.mu.Lock()
		if ok {
			e.b.reg[id] = s
		} else {
			delete(e.b.reg, id)
		}
		e.b.mu.Unlock()
	}
	cases := []struct {
		name   string
		state  brokerclient.PluginState
		inReg  bool
		want   string
		reason string
	}{
		{"not installed", brokerclient.PluginState{ID: "beta", Granted: []string{}}, true, StateAvailable, ""},
		{"installed", brokerclient.PluginState{ID: "beta", Installed: true, Granted: []string{"system.read"}}, true, StateInstalled, ""},
		{"active", brokerclient.PluginState{ID: "beta", Installed: true, Active: true, Granted: []string{"system.read"}}, true, StateActive, ""},
		{"needs approval", brokerclient.PluginState{ID: "beta", Installed: true, Active: true, Granted: []string{}}, true, StateNeedsApproval, ReasonNewCapabilities},
		{"forbidden grant ignored", brokerclient.PluginState{ID: "beta", Installed: true, Active: true, Granted: []string{"system.power"}}, true, StateNeedsApproval, ReasonNewCapabilities},
		{"not in the broker's table", brokerclient.PluginState{}, false, StateIncompatible, ReasonNotInBroker},
	}
	for _, c := range cases {
		set("beta", c.state, c.inReg)
		e.h.refresh(context.Background(), true)
		p, _ := e.h.Plugin("beta")
		if p.State != c.want || p.Reason != c.reason {
			t.Errorf("%s: %s/%s, want %s/%s", c.name, p.State, p.Reason, c.want, c.reason)
		}
	}
	// A page of the core asks only whether the person has the plugin on.
	for name, c := range map[string]struct {
		s     brokerclient.PluginState
		inReg bool
		want  bool
	}{
		"available":      {brokerclient.PluginState{ID: "beta", Granted: []string{}}, true, false},
		"installed":      {brokerclient.PluginState{ID: "beta", Installed: true, Granted: []string{"system.read"}}, true, false},
		"active":         {brokerclient.PluginState{ID: "beta", Installed: true, Active: true, Granted: []string{"system.read"}}, true, true},
		"needs approval": {brokerclient.PluginState{ID: "beta", Installed: true, Active: true, Granted: []string{}}, true, true},
		"old broker":     {brokerclient.PluginState{}, false, false},
	} {
		set("beta", c.s, c.inReg)
		e.h.refresh(context.Background(), true)
		if got := e.h.SwitchedOn(context.Background(), "beta"); got != c.want {
			t.Errorf("%s: switched on %v", name, got)
		}
	}
	if e.h.SwitchedOn(context.Background(), "none") {
		t.Error("a plugin that is not in the build is on")
	}
	// the platform does not fit
	e2 := newEnv(t, func(c *Config) { c.Platform.Arch = "armhf" })
	if p, _ := e2.h.Plugin("probe"); p.State != StateUnavailable || p.Reason != ReasonPlatform {
		t.Errorf("platform: %+v", p)
	}
	if o := e2.h.Overview(context.Background(), false); o.AnyAvailable {
		t.Error("the page exists without an available plugin")
	}
	// a manifest that does not decode
	e3 := newEnv(t, func(c *Config) {
		c.Builtins = []manifest.Builtin{{ID: "probe", Manifest: []byte("{"), Texts: fstest.MapFS{}}}
	})
	if p, _ := e3.h.Plugin("probe"); p.State != StateIncompatible || p.Reason != ReasonManifest {
		t.Errorf("manifest: %+v", p)
	}
}

// --- the stream ---

// A view: the plugin is started once, asked once, the answer is checked and
// cached; the core answers the plugin's call. The socket file is gone after
// the accept.
func TestViewRoundTripAndCache(t *testing.T) {
	e := newEnv(t)
	a, err := e.view("probe", "page", "start")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Elements) == 0 || a.Stale || e.called("system.summary") != 1 {
		t.Fatalf("%+v calls %d", a, e.called("system.summary"))
	}
	if _, err := os.Stat(filepath.Join(e.b.dir, "probe.sock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket file left: %v", err)
	}
	fi, err := os.Stat(e.b.dir)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("socket directory %v %v", fi.Mode(), err)
	}
	if _, err := e.view("probe", "page", "start"); err != nil {
		t.Fatal(err)
	}
	if e.called("system.summary") != 1 {
		t.Fatal("a second view within the minimum age asked the plugin")
	}
	e.clk.Advance(MinAgePage)
	if _, err := e.view("probe", "page", "start"); err != nil {
		t.Fatal(err)
	}
	if e.called("system.summary") != 2 || e.b.count("plugin.run") != 1 {
		t.Fatalf("calls %d runs %d", e.called("system.summary"), e.b.count("plugin.run"))
	}
}

// Requests for the same view in flight share one exchange.
func TestCoalescing(t *testing.T) {
	e := newEnv(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.view("probe", "page", "start"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := e.called("system.summary"); n != 1 {
		t.Fatalf("%d exchanges", n)
	}
}

// Every extension point of the probe answers through the host.
func TestEveryPointThroughTheHost(t *testing.T) {
	e := newEnv(t)
	for _, r := range []ViewRequest{
		{ID: "probe", Point: "page", View: "start"},
		{ID: "probe", Point: "section", View: "device", Page: "device"},
		{ID: "probe", Point: "dashboard.card", View: "card"},
		{ID: "probe", Point: "settings.section", View: "settings"},
		{ID: "probe", Point: "object.action", View: "service", Object: "service", Ref: "ssh.service"},
	} {
		if _, err := e.h.View(context.Background(), r); err != nil {
			t.Errorf("%s: %v", r.Point, err)
		}
	}
	pa, err := e.h.Provider(context.Background(), "probe", "diagnostic.probe", "state")
	if err != nil {
		t.Fatal(err)
	}
	if d := pa.Data.(DiagnosticState); d.State != "ready" || d.Version != probe.Version {
		t.Fatalf("%+v", d)
	}
	// contributions the manifest does not have
	for _, r := range []ViewRequest{
		{ID: "probe", Point: "section", View: "device", Page: "network"},
		{ID: "probe", Point: "section", View: "other", Page: "device"},
		{ID: "probe", Point: "dashboard.card", View: "other"},
		{ID: "probe", Point: "object.action", View: "service", Object: "network.interface", Ref: "eth0"},
		{ID: "probe", Point: "object.action", View: "service", Object: "service", Ref: "a b"},
		{ID: "probe", Point: "provider", View: "x"},
	} {
		if _, err := e.h.View(context.Background(), r); !errors.Is(err, ErrContribution) {
			t.Errorf("%+v: %v", r, err)
		}
	}
	if _, err := e.h.View(context.Background(), ViewRequest{ID: "nope", Point: "page", View: "start"}); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
	if _, err := e.h.Provider(context.Background(), "beta", "diagnostic.probe", "state"); !errors.Is(err, ErrContribution) {
		t.Errorf("a product plugin answered the diagnostic contract: %v", err)
	}
}

// Actions: only those offered in a checked answer, with their fixed
// arguments and their form's fields.
func TestActionsOnlyAsOffered(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.h.Action(ctx, ActionRequest{ID: "probe", Point: "page", Name: "ping"}); !errors.Is(err, ErrContribution) {
		t.Fatalf("an action that was not offered ran: %v", err)
	}
	if _, err := e.view("probe", "page", "start"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.Action(ctx, ActionRequest{ID: "probe", Point: "page", Name: "ping"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.Action(ctx, ActionRequest{ID: "probe", Point: "section", Name: "ping"}); !errors.Is(err, ErrContribution) {
		t.Fatal("an action ran at another point")
	}
	if _, err := e.h.Action(ctx, ActionRequest{ID: "probe", Point: "page", Name: "ping", Args: map[string]string{"x": "1"}}); !errors.Is(err, ErrBadRequest) {
		t.Fatal("an argument the action does not have was sent")
	}
	if _, err := e.h.View(ctx, ViewRequest{ID: "probe", Point: "settings.section", View: "settings"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []map[string]string{{"label": "Bad Name"}, {}, {"label": strings.Repeat("a", 33)}} {
		if _, err := e.h.Action(ctx, ActionRequest{ID: "probe", Point: "settings.section", Name: "save_label", Args: bad}); !errors.Is(err, ErrBadRequest) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if _, err := e.h.Action(ctx, ActionRequest{ID: "probe", Point: "settings.section", Name: "save_label", Args: map[string]string{"label": "ok-1"}}); err != nil {
		t.Fatal(err)
	}
	// the object action of the manifest needs no view first
	if _, err := e.h.Action(ctx, ActionRequest{ID: "probe", Point: "object.action", Name: "nope", Object: "service", Ref: "x.service"}); !errors.Is(err, ErrContribution) {
		t.Fatal(err)
	}
}

// The peer must be the unit's main process, as root at connect time.
func TestPeerRefused(t *testing.T) {
	for name, set := range map[string]func(e *env){
		"other pid": func(e *env) { e.pid = 77 },
		"not root":  func(e *env) { e.uid = 1000 },
		"pid 1":     func(e *env) { e.pid = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			set(e)
			if _, err := e.view("probe", "page", "start"); !errors.Is(err, ErrPlugin) {
				t.Fatalf("got %v", err)
			}
			if e.b.count("plugin.stop probe") != 1 || e.audit.failures() != 1 || e.h.Failures("probe") != 1 {
				t.Fatalf("stop %d failures %d", e.b.count("plugin.stop probe"), e.audit.failures())
			}
		})
	}
	e := newEnv(t, func(c *Config) { c.MainPID = func(string) (int, error) { return 0, errors.New("x") } })
	if _, err := e.view("probe", "page", "start"); !errors.Is(err, ErrPlugin) {
		t.Fatal("an unknown MainPID was accepted")
	}
}

// A wrong or missing hello, a silent plugin, a hanging handler, a line that is
// too long, an answer that breaks the rules, too many calls: each is one
// failure; the stream breaks for all but the invalid answer.
func TestMisbehavingPlugins(t *testing.T) {
	cases := map[string]struct {
		run    func(net.Conn)
		stops  int
		result error
	}{
		"wrong hello": {func(c net.Conn) {
			write(c, `{"type":"hello","plugin":"beta","protocol":1}`)
			time.Sleep(time.Second)
		}, 1, ErrPlugin},
		"hello with status": {func(c net.Conn) {
			write(c, `{"type":"hello","plugin":"probe","protocol":1,"status":"draft"}`)
			time.Sleep(time.Second)
		}, 1, ErrPlugin},
		"silent": {func(c net.Conn) { time.Sleep(time.Second) }, 1, ErrPlugin},
		"crash":  {func(c net.Conn) { c.Close() }, 1, ErrPlugin},
		"hangs": {rawPlugin("probe", func(c net.Conn, read func() map[string]any) {
			read()
			time.Sleep(2 * time.Second)
		}), 1, ErrPlugin},
		"line too long": {rawPlugin("probe", func(c net.Conn, read func() map[string]any) {
			read()
			write(c, `{"type":"result","cid":"x","ok":true,"elements":[{"type":"text","data":"`+strings.Repeat("a", MaxResultLine)+`"}]}`)
			time.Sleep(time.Second)
		}), 1, ErrPlugin},
		"invalid answer": {rawPlugin("probe", func(c net.Conn, read func() map[string]any) {
			m := read()
			write(c, `{"type":"result","cid":"`+m["cid"].(string)+`","ok":true,"elements":[{"type":"text","text_key":"plg.other.x"}]}`)
			read()
		}), 0, ErrPlugin},
		"wrong cid": {rawPlugin("probe", func(c net.Conn, read func() map[string]any) {
			read()
			write(c, `{"type":"result","cid":"0000000000000000","ok":false,"code":"failed"}`)
			read()
		}), 1, ErrPlugin},
		"unknown line": {rawPlugin("probe", func(c net.Conn, read func() map[string]any) {
			m := read()
			write(c, `{"type":"event","cid":"`+m["cid"].(string)+`"}`)
			read()
		}), 1, ErrPlugin},
		"five calls": {rawPlugin("probe", func(c net.Conn, read func() map[string]any) {
			m := read()
			cid := m["cid"].(string)
			for i := 1; i <= 5; i++ {
				write(c, `{"type":"call","cid":"`+cid+`","seq":`+string(rune('0'+i))+`,"name":"system.summary","args":{}}`)
				if read() == nil {
					return
				}
			}
		}), 1, ErrPlugin},
		"wrong seq": {rawPlugin("probe", func(c net.Conn, read func() map[string]any) {
			m := read()
			write(c, `{"type":"call","cid":"`+m["cid"].(string)+`","seq":2,"name":"system.summary","args":{}}`)
			read()
		}), 1, ErrPlugin},
		"refusal": {rawPlugin("probe", func(c net.Conn, read func() map[string]any) {
			m := read()
			write(c, `{"type":"result","cid":"`+m["cid"].(string)+`","ok":false,"code":"failed"}`)
			read()
		}), 0, ErrRefused},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.b.behaviour["probe"] = c.run
			_, err := e.view("probe", "page", "start")
			if !errors.Is(err, c.result) {
				t.Fatalf("got %v, want %v", err, c.result)
			}
			if got := e.b.count("plugin.stop probe"); got != c.stops {
				t.Errorf("stops %d, want %d", got, c.stops)
			}
			wantFail := 1
			if c.result == ErrRefused {
				wantFail = 0
			}
			if e.audit.failures() != wantFail {
				t.Errorf("failures %d, want %d", e.audit.failures(), wantFail)
			}
		})
	}
}

// Three failures within ten minutes make the plugin failed until "Erneut
// versuchen"; failures older than the window do not count.
func TestThreeFailuresMakeFailed(t *testing.T) {
	e := newEnv(t)
	e.b.behaviour["probe"] = func(c net.Conn) { c.Close() }
	for range 2 {
		_, _ = e.view("probe", "page", "start")
	}
	e.clk.Advance(FailureWindow)
	_, _ = e.view("probe", "page", "start")
	if p, _ := e.h.Plugin("probe"); p.State == StateFailed {
		t.Fatal("failures outside the window counted")
	}
	_, _ = e.view("probe", "page", "start")
	_, _ = e.view("probe", "page", "start")
	if p, _ := e.h.Plugin("probe"); p.State != StateFailed || p.Reason != ReasonFailures {
		t.Fatalf("%+v", p)
	}
	runs := e.b.count("plugin.run")
	if _, err := e.view("probe", "page", "start"); !errors.Is(err, ErrNotRunnable) || e.b.count("plugin.run") != runs {
		t.Fatal("a failed plugin was started")
	}
	if c := e.h.Manage(context.Background(), "probe", ManageRetry, ""); c != brokerclient.CodeSuccess {
		t.Fatal(c)
	}
	if p, _ := e.h.Plugin("probe"); p.State != StateActive {
		t.Fatalf("%+v", p)
	}
}

// Calls: a changing call in a view is refused with not_in_action, a call
// whose capability is not granted never runs, the second privileged read is
// refused.
func TestCallChecks(t *testing.T) {
	answers := make(chan map[string]any, 8)
	e := newEnv(t)
	e.b.behaviour["probe"] = rawPlugin("probe", func(c net.Conn, read func() map[string]any) {
		for {
			m := read()
			if m == nil {
				return
			}
			cid := m["cid"].(string)
			seq := 0
			call := func(name, args string) {
				seq++
				write(c, `{"type":"call","cid":"`+cid+`","seq":`+string(rune('0'+seq))+`,"name":"`+name+`","args":`+args+`}`)
				answers <- read()
			}
			if m["type"] == "view" {
				call("service.restart", `{"unit":"ssh.service"}`)
				call("host.read", `{}`)
				call("host.read", `{}`)
				call("nope", `{}`)
			} else {
				call("service.restart", `{"unit":"ssh.service"}`)
			}
			write(c, `{"type":"result","cid":"`+cid+`","ok":true,"elements":[{"type":"text","text_key":"plg.probe.status.ready"},{"type":"action","action":"go","label_key":"plg.probe.action.ping","tone":"default"}]}`)
		}
	})
	if _, err := e.view("probe", "page", "start"); err != nil {
		t.Fatal(err)
	}
	want := []string{CallNotInAction, "", CallLimit, CallUnknown}
	for i, w := range want {
		a := <-answers
		if w == "" {
			if a["ok"] != true {
				t.Errorf("call %d: %v", i, a)
			}
			continue
		}
		if a["ok"] != false || a["code"] != w {
			t.Errorf("call %d: %v, want %s", i, a, w)
		}
	}
	if e.called("service.restart") != 0 || e.called("host.read") != 1 {
		t.Fatalf("calls %v", e.calls)
	}
	// in an action, but the capability is not granted
	if _, err := e.h.Action(context.Background(), ActionRequest{ID: "probe", Point: "page", Name: "go"}); err != nil {
		t.Fatal(err)
	}
	if a := <-answers; a["code"] != CallNotGranted {
		t.Fatalf("%v", a)
	}
	if e.called("service.restart") != 0 || len(e.b.forPlugin) != 0 {
		t.Fatal("a call without its capability reached the broker")
	}
	// granted: it runs, with the person's grant
	e.b.mu.Lock()
	p := e.b.reg["probe"]
	p.Granted = []string{"system.read", "service.control:ssh.service"}
	e.b.reg["probe"] = p
	e.b.mu.Unlock()
	e.h.refresh(context.Background(), true)
	// the manifest does not declare it: still not granted for the host
	if _, err := e.h.Action(context.Background(), ActionRequest{ID: "probe", Point: "page", Name: "go", Grant: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	if a := <-answers; a["code"] != CallNotGranted {
		t.Fatalf("a grant outside the manifest counted: %v", a)
	}
}

// At most two processes: a third start stops the one idle longest.
func TestLimitOfTwo(t *testing.T) {
	e := newEnv(t)
	for _, id := range []string{"probe", "beta"} {
		if _, err := e.view(id, "page", "start"); err != nil {
			t.Fatal(id, err)
		}
		e.clk.Advance(time.Second)
	}
	if _, err := e.view("gamma", "page", "start"); err != nil {
		t.Fatal(err)
	}
	if e.b.count("plugin.stop probe") != 1 || e.b.count("plugin.stop beta") != 0 {
		t.Fatalf("%v", e.b.requests)
	}
	e.h.mu.Lock()
	n := len(e.h.procs)
	e.h.mu.Unlock()
	if n != 2 {
		t.Fatalf("%d processes", n)
	}
	if e.audit.failures() != 0 {
		t.Fatal("stopping the idle plugin counted as a failure")
	}
}

// A plugin that exited after its idle time is started again without a
// failure.
func TestIdleExitIsNoFailure(t *testing.T) {
	e := newEnv(t)
	e.b.behaviour["probe"] = serveWith(probe.Plugin(""), sdk.Options{Idle: 50 * time.Millisecond})
	if _, err := e.view("probe", "page", "start"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	e.clk.Advance(MinAgePage)
	if _, err := e.view("probe", "page", "start"); err != nil {
		t.Fatal(err)
	}
	if e.b.count("plugin.run") != 2 || e.audit.failures() != 0 {
		t.Fatalf("runs %d failures %d", e.b.count("plugin.run"), e.audit.failures())
	}
}

// A card that cannot be refreshed is served from memory, marked stale, for up
// to CardStaleAfter.
func TestCardStale(t *testing.T) {
	e := newEnv(t)
	if _, err := e.view("probe", "dashboard.card", "card"); err != nil {
		t.Fatal(err)
	}
	e.b.behaviour["probe"] = func(c net.Conn) { c.Close() }
	e.h.stopAllLocal()
	e.clk.Advance(MinAgeCard)
	a, err := e.view("probe", "dashboard.card", "card")
	if err != nil || !a.Stale {
		t.Fatalf("%+v %v", a, err)
	}
	e.clk.Advance(CardStaleAfter)
	if _, err := e.view("probe", "dashboard.card", "card"); err == nil {
		t.Fatal("an old card was served")
	}
}

// Broker refusals of plugin.run are not failures of the plugin.
func TestRunRefusals(t *testing.T) {
	for code, want := range map[brokerclient.Code]error{
		brokerclient.CodePluginInactive:  ErrNotRunnable,
		brokerclient.CodeRateLimited:     ErrRateLimited,
		brokerclient.CodePluginsDisabled: ErrSystem,
		brokerclient.CodeJobFailed:       ErrPlugin,
	} {
		e := newEnv(t)
		e.b.runCode = code
		if _, err := e.view("probe", "page", "start"); !errors.Is(err, want) {
			t.Errorf("%s: %v", code, err)
		}
		wantFail := 0
		if want == ErrPlugin {
			wantFail = 1
		}
		if e.audit.failures() != wantFail {
			t.Errorf("%s: failures %d", code, e.audit.failures())
		}
	}
}

// Manage: install grants the manifest's capabilities with the person's grant,
// remove deletes the data by default, remove_keep keeps it, both close the
// stream; the registry is read again.
func TestManage(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	grant := strings.Repeat("b", 64)
	e.b.mu.Lock()
	e.b.reg["beta"] = brokerclient.PluginState{ID: "beta", Granted: []string{}}
	e.b.mu.Unlock()
	e.h.refresh(ctx, true)
	if c := e.h.Manage(ctx, "beta", ManageInstall, grant); c != brokerclient.CodeSuccess {
		t.Fatal(c)
	}
	e.b.mu.Lock()
	last := e.b.caps[len(e.b.caps)-1]
	g := e.b.grants[len(e.b.grants)-1]
	e.b.mu.Unlock()
	if !slices.Equal(last, []string{"system.read"}) || g != grant {
		t.Fatalf("caps %v grant %q", last, g)
	}
	if p, _ := e.h.Plugin("beta"); p.State != StateInstalled {
		t.Fatalf("%+v", p)
	}
	if c := e.h.Manage(ctx, "beta", ManageInstall, grant); c != brokerclient.CodeStateUnexpected {
		t.Fatal("installed twice")
	}
	if c := e.h.Manage(ctx, "beta", ManageActivate, grant); c != brokerclient.CodeSuccess {
		t.Fatal(c)
	}
	if _, err := e.view("beta", "page", "start"); err != nil {
		t.Fatal(err)
	}
	if c := e.h.Manage(ctx, "beta", ManageRemove, grant); c != brokerclient.CodeSuccess || e.b.count("plugin.purge beta") != 1 {
		t.Fatal(c, e.b.requests)
	}
	e.h.mu.Lock()
	_, running := e.h.procs["beta"]
	e.h.mu.Unlock()
	if running {
		t.Fatal("the stream of a removed plugin stays open")
	}
	if c := e.h.Manage(ctx, "probe", ManageRemoveKeep, grant); c != brokerclient.CodeSuccess || e.b.count("plugin.remove probe") != 1 {
		t.Fatal(c)
	}
	if c := e.h.Manage(ctx, "probe", "explode", grant); c != brokerclient.CodeBadRequest {
		t.Fatal(c)
	}
}

// ActionNeedsGrant follows the granted capabilities.
func TestActionNeedsGrant(t *testing.T) {
	e := newEnv(t)
	if e.h.ActionNeedsGrant("probe") {
		t.Fatal("probe holds no changing capability")
	}
}

var _ = contract.PointPage

// The page has further views reached by its own links, at most C-7's eight
// distinct views per plugin; the second object action opens its view.
func TestPageViewsAndObjectViews(t *testing.T) {
	e := newEnv(t)
	if _, err := e.view("probe", "page", "elements"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.View(context.Background(), ViewRequest{ID: "probe", Point: "object.action", View: "interface", Object: "network.interface", Ref: "eth0"}); err != nil {
		t.Fatal(err)
	}
	// six more distinct names fill the eight; the ninth is refused before
	// the plugin is asked
	for _, v := range []string{"v3", "v4", "v5", "v6", "v7", "v8"} {
		_, err := e.view("probe", "page", v)
		if errors.Is(err, ErrContribution) {
			t.Fatalf("%s refused below the limit", v)
		}
	}
	if _, err := e.view("probe", "page", "v9"); !errors.Is(err, ErrContribution) {
		t.Fatalf("a ninth page view: %v", err)
	}
	if _, err := e.view("probe", "page", "Bad"); !errors.Is(err, ErrContribution) {
		t.Fatal("a view name outside the pattern")
	}
}

// A registry with a narrower grant than the manifest names, as after an update
// that widened it: the plugin waits for the approval, names what is missing and
// keeps running with what it has.
func TestNarrowerGrantKeepsRunning(t *testing.T) {
	e := newEnv(t, func(c *Config) {
		reg := c.Broker.(*fakeBroker).reg
		reg["probe"] = brokerclient.PluginState{ID: "probe", Installed: true, Active: true, Granted: []string{}}
	})
	e.h.Overview(context.Background(), true)
	p, _ := e.h.Plugin("probe")
	if p.State != StateNeedsApproval || p.Reason != ReasonNewCapabilities || len(p.Missing) == 0 {
		t.Fatalf("state %+v", p)
	}
	if _, err := e.view("probe", "page", "start"); err != nil {
		t.Fatalf("view: %v", err)
	}
	if e.b.count("plugin.run") != 1 {
		t.Errorf("started %d times", e.b.count("plugin.run"))
	}
}

// The product does not offer a diagnostic plugin (D-C151): it is not listed,
// not known and not installable. One that an earlier version installed is
// shown, can be removed, and is gone after it.
func TestDiagnosticPluginIsNotOffered(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.offerDiagnostics = false })
	ctx := context.Background()
	grant := strings.Repeat("b", 64)
	listed := func() bool {
		return slices.ContainsFunc(e.h.Overview(ctx, false).Plugins, func(p Plugin) bool { return p.ID == "probe" })
	}
	if p, ok := e.h.Plugin("probe"); !ok || p.State != StateActive || !listed() {
		t.Fatalf("an installed one is not shown: %+v", p)
	}
	if c := e.h.Manage(ctx, "probe", ManageRemove, grant); c != brokerclient.CodeSuccess || e.b.count("plugin.purge probe") != 1 {
		t.Fatal(c)
	}
	// The broker lists every plugin of its table, installed or not.
	e.b.mu.Lock()
	e.b.reg["probe"] = brokerclient.PluginState{ID: "probe", Granted: []string{}}
	e.b.mu.Unlock()
	e.h.refresh(ctx, true)
	if _, ok := e.h.Plugin("probe"); ok || listed() {
		t.Fatal("a diagnostic plugin is offered")
	}
	if c := e.h.Manage(ctx, "probe", ManageInstall, grant); c != brokerclient.CodeBadRequest || e.b.count("plugin.install probe") != 0 {
		t.Fatal(c)
	}
	if o := e.h.Overview(ctx, false); !o.AnyAvailable || len(o.Plugins) != 2 {
		t.Fatalf("the other plugins: %+v", o)
	}
}
