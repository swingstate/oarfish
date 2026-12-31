package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ---- request lines ------------------------------------------------------------

func pluginLine(op, plugin string, caps ...string) string {
	b := `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `"`
	if o, _ := lookupOp(op); o.Proof == proofAdmin {
		b += `,"grant":"` + testGrant + `"`
	}
	if plugin != "" {
		b += `,"plugin":` + jsonString(plugin)
	}
	switch op {
	case opPluginInstall, opPluginGrant, opPluginRevoke:
		c, _ := json.Marshal(append([]string{}, caps...))
		b += `,"capabilities":` + string(c)
	}
	return b + "}"
}

func svcFor(op, unit, plugin string) string {
	return `{"v":1,"op":"` + op + `","unit":` + jsonString(unit) + `,"correlation_id":"` + testCID +
		`","grant":"` + testGrant + `","plugin":` + jsonString(plugin) + `}`
}

// withTable replaces the plugin table for one test.
func withTable(t *testing.T, table []pluginDef) {
	t.Helper()
	old := pluginTable
	pluginTable = table
	t.Cleanup(func() { pluginTable = old })
}

// demoPlugin is a plugin of a test table with a privileged capability, so that
// the check of P4 can be followed on a service operation. Not a product id.
var demoPlugin = pluginDef{
	ID: "demo-fake", Ceiling: []string{"system.read", "service.control:" + demo}, Sandbox: sandboxNone,
	Arch: []string{"arm64"}, OSAdapters: []string{"raspberry_pi_os", "ubuntu", "debian_family"}, Boards: []string{"*"},
}

func (r *rig) registry(t *testing.T, id string) (registryEntry, bool) {
	t.Helper()
	e, found, err := r.readRegistry(id)
	if err != nil {
		t.Fatalf("registry of %s: %v", id, err)
	}
	return e, found
}

func (r *rig) putRegistry(t *testing.T, id, body string) {
	t.Helper()
	if err := os.MkdirAll(r.pluginsDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r.registryPath(id), body, 0o600)
}

func (r *rig) installActive(t *testing.T, id string, caps ...string) {
	t.Helper()
	for _, line := range []string{pluginLine(opPluginInstall, id, caps...), pluginLine(opPluginActivate, id)} {
		if a := r.ask(t, line); a.Code != codeSuccess {
			t.Fatalf("%s: %+v", line, a)
		}
	}
}

// ---- the table ----------------------------------------------------------------

var updatePluginTable = flag.Bool("update-plugin-table", false, "rewrite testdata/plugin-table.json from the code")

// pluginTableJSON is the readable form of the table.
func pluginTableJSON() []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(struct {
		Plugins []pluginDef `json:"plugins"`
	}{pluginTable}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// testdata/plugin-table.json is the table as the test of
// backend/internal/plugin reads it (TestBrokerTableEqualsManifest): that test
// may import the vocabulary and the manifest, this package may not.
func TestPluginTableFileEqualsCode(t *testing.T) {
	path := filepath.Join("testdata", "plugin-table.json")
	if *updatePluginTable {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, pluginTableJSON(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, pluginTableJSON()) {
		t.Fatalf("%s differs from the code; run: go test ./cmd/oarfish-broker -run TestPluginTableFileEqualsCode -update-plugin-table", path)
	}
}

// The form of the table: ids, capabilities, profiles and platforms the broker
// can check. The plugins are probe, tailscale, containers (G10.1), publish
// (PUB2), backup and files, and no entry of G11 is in it. The ceiling of
// tailscale holds the two package capabilities of its own package and one
// host for a link; that of containers the two of the engine Podman and the
// read of its domain; that of publish the one capability of publishing.
func TestPluginTableForm(t *testing.T) {
	if len(pluginTable) != 6 || pluginTable[5].ID != "files" || !slices.Equal(pluginTable[5].Ceiling, []string{"files.read", "files.write", "files.shares"}) ||
		pluginTable[4].ID != "backup" || !slices.Equal(pluginTable[4].Ceiling, []string{"backup.create", "files.shares"}) ||
		pluginTable[3].ID != pluginIDPublish || !slices.Equal(pluginTable[3].Ceiling, []string{capPublishManage}) || pluginTable[3].Sandbox != sandboxNone ||
		pluginTable[2].ID != "containers" || !slices.Equal(pluginTable[2].Ceiling, []string{"host.read:containers", "package.install:podman", "package.remove:podman", "container.read", "container.control", "container.deploy", "container.create", "registry.credentials"}) || pluginTable[0].ID != "probe" || !slices.Equal(pluginTable[0].Ceiling, []string{"system.read"}) || pluginTable[0].Sandbox != sandboxNone ||
		pluginTable[1].ID != "tailscale" || !slices.Equal(pluginTable[1].Ceiling, []string{"host.read:network", "tailscale.read", "tailscale.control", "package.install:tailscale", "package.remove:tailscale"}) || pluginTable[1].Sandbox != sandboxNone ||
		len(pluginTable[0].LinkHosts) != 0 || !slices.Equal(pluginTable[1].LinkHosts, []string{"login.tailscale.com"}) {
		t.Fatalf("table %+v", pluginTable)
	}
	for _, p := range pluginTable {
		if !validPluginForm(p.ID) || len(p.Ceiling) == 0 || len(p.Ceiling) > maxCapabilities {
			t.Errorf("%s: id or ceiling", p.ID)
		}
		for _, c := range p.Ceiling {
			if !validCapabilityForm(c) {
				t.Errorf("%s: capability %q", p.ID, c)
			}
			for _, never := range []string{"package.", "container.", "ai.", "admin.", "system.power", "os.", "network.routes.write", "plugin.", "host.diagnostic"} {
				if strings.HasPrefix(c, never) && c != capPackageInstall && c != capPackageRemove && c != capPackageInstallPodman && c != capPackageRemovePodman && c != capContainerRead && c != capContainerControl && c != capContainerDeploy && c != capContainerCreate {
					t.Errorf("%s: capability %q is not for a plugin of G8", p.ID, c)
				}
			}
		}
		if _, ok := sandboxProperties(p.Sandbox); !ok || p.Sandbox == sandboxEgress {
			t.Errorf("%s: sandbox %q (egress is unreachable before G11)", p.ID, p.Sandbox)
		}
		if !slices.Equal(p.Arch, []string{"arm64"}) || !slices.Equal(p.Boards, []string{"*"}) {
			t.Errorf("%s: arch %v boards %v (the broker reads no board)", p.ID, p.Arch, p.Boards)
		}
		for _, a := range p.OSAdapters {
			if !slices.Contains([]string{"raspberry_pi_os", "ubuntu", "debian_family"}, a) {
				t.Errorf("%s: adapter %q", p.ID, a)
			}
		}
		if slices.Contains(p.OSAdapters, "raspberry_pi_os") != slices.Contains(p.OSAdapters, "debian_family") {
			t.Errorf("%s: os-release does not tell Raspberry Pi OS from Debian; name both or neither", p.ID)
		}
	}
}

// Every operation needs exactly one capability (D-C87 item 12).
func TestEveryOperationHasOneCapability(t *testing.T) {
	for op := range opKeys {
		r := request{Op: op, Unit: demo, Engine: podmanRef}
		c := capabilityOf(r)
		if c == "" || !validCapabilityForm(c) {
			t.Errorf("%s: capability %q", op, c)
		}
		if optionalPlugin[op] != (strings.HasPrefix(c, "service.control:") || strings.HasPrefix(c, "files.")) {
			t.Errorf("%s: only the operations of a grantable capability take the member plugin", op)
		}
	}
	for _, o := range catalogue {
		if _, ok := opKeys[o.Name]; !ok {
			t.Errorf("%s is in the catalogue and has no member set", o.Name)
		}
	}
}

// ---- the decoder ------------------------------------------------------------------

func TestPluginMembersAreStrict(t *testing.T) {
	g := `"grant":"` + testGrant + `"`
	cid := `"correlation_id":"` + testCID + `"`
	for name, line := range map[string]string{
		"plugin on a power operation":  `{"v":1,"op":"system.reboot",` + cid + `,` + g + `,"plugin":"probe"}`,
		"plugin on admin.close":        `{"v":1,"op":"admin.close",` + cid + `,` + g + `,"plugin":"probe"}`,
		"plugin on worker.probe":       `{"v":1,"op":"worker.probe",` + cid + `,"plugin":"probe"}`,
		"plugin in capitals":           `{"v":1,"op":"plugin.run",` + cid + `,"plugin":"Probe"}`,
		"plugin with a dot":            `{"v":1,"op":"plugin.run",` + cid + `,"plugin":"a.b"}`,
		"plugin with a slash":          `{"v":1,"op":"plugin.run",` + cid + `,"plugin":"../x"}`,
		"plugin null":                  `{"v":1,"op":"plugin.run",` + cid + `,"plugin":null}`,
		"plugin as a number":           `{"v":1,"op":"plugin.run",` + cid + `,"plugin":1}`,
		"Plugin member":                `{"v":1,"op":"plugin.run",` + cid + `,"Plugin":"probe"}`,
		"run without plugin":           `{"v":1,"op":"plugin.run",` + cid + `}`,
		"install without capabilities": `{"v":1,"op":"plugin.install",` + cid + `,` + g + `,"plugin":"probe"}`,
		"capabilities not a list":      `{"v":1,"op":"plugin.install",` + cid + `,` + g + `,"plugin":"probe","capabilities":"system.read"}`,
		"capability twice":             `{"v":1,"op":"plugin.install",` + cid + `,` + g + `,"plugin":"probe","capabilities":["system.read","system.read"]}`,
		"capability null":              `{"v":1,"op":"plugin.install",` + cid + `,` + g + `,"plugin":"probe","capabilities":[null]}`,
		"capability with a space":      `{"v":1,"op":"plugin.install",` + cid + `,` + g + `,"plugin":"probe","capabilities":["system read"]}`,
		"capability with a path":       `{"v":1,"op":"plugin.install",` + cid + `,` + g + `,"plugin":"probe","capabilities":["service.control:/bin/sh"]}`,
		"seventeen capabilities":       `{"v":1,"op":"plugin.install",` + cid + `,` + g + `,"plugin":"probe","capabilities":[` + strings.Repeat(`"a.b",`, 16) + `"a.c"]}`,
		"capabilities on run":          `{"v":1,"op":"plugin.run",` + cid + `,"plugin":"probe","capabilities":[]}`,
		"activate without grant":       `{"v":1,"op":"plugin.activate",` + cid + `,"plugin":"probe"}`,
		"grant on run":                 `{"v":1,"op":"plugin.run",` + cid + `,` + g + `,"plugin":"probe"}`,
		"host.probe without preflight": `{"v":1,"op":"host.probe",` + cid + `,"action":"claim"}`,
		"host.probe other action":      `{"v":1,"op":"host.probe",` + cid + `,"action":"adopt","preflight":"` + strings.Repeat("a", 64) + `"}`,
		"host.probe short preflight":   `{"v":1,"op":"host.probe",` + cid + `,"action":"claim","preflight":"abc"}`,
		"host.ledger with a kind":      `{"v":1,"op":"host.ledger",` + cid + `,"action":"claim"}`,
	} {
		if _, err := decodeRequest([]byte(line)); err == nil {
			t.Errorf("%s: accepted", name)
		}
		r := newRig(t)
		if a := r.ask(t, line); a.Code != codeBadRequest {
			t.Errorf("%s: %+v", name, a)
		}
		if len(r.runList()) != 0 {
			t.Errorf("%s: something started", name)
		}
	}
	got, err := decodeRequest([]byte(svcFor(opServiceStart, demo, "probe")))
	if err != nil || got.Plugin != "probe" || got.Unit != demo {
		t.Errorf("service operation with plugin: %+v %v", got, err)
	}
	got, err = decodeRequest([]byte(pluginLine(opPluginInstall, "probe", "system.read")))
	if err != nil || !slices.Equal(got.Capabilities, []string{"system.read"}) {
		t.Errorf("install: %+v %v", got, err)
	}
	got, err = decodeRequest([]byte(pluginLine(opPluginInstall, "probe")))
	if err != nil || got.Capabilities == nil || len(got.Capabilities) != 0 {
		t.Errorf("install with an empty list: %+v %v", got, err)
	}
}

// ---- the lifecycle ------------------------------------------------------------------

func TestPluginLifecycle(t *testing.T) {
	r := newRig(t)
	r.stopOK = true
	list := func() []pluginState {
		t.Helper()
		a := r.ask(t, pluginLine(opPluginList, ""))
		if a.Code != codeSuccess || len(a.Plugins) != 6 {
			t.Fatalf("list %+v", a)
		}
		return a.Plugins
	}
	if p := list()[0]; p.ID != "probe" || p.Installed || p.Active || len(p.Granted) != 0 || p.Sandbox != sandboxNone {
		t.Fatalf("before install %+v", p)
	}
	if a := r.ask(t, pluginLine(opPluginRun, "probe")); a.Code != codePluginInactive {
		t.Fatalf("run before install: %+v", a)
	}
	if a := r.ask(t, pluginLine(opPluginInstall, "probe", "system.read")); a.Code != codeSuccess {
		t.Fatalf("install %+v", a)
	}
	if a := r.ask(t, pluginLine(opPluginInstall, "probe", "system.read")); a.Code != codeAlreadyInState {
		t.Fatalf("second install %+v", a)
	}
	e, found := r.registry(t, "probe")
	if !found || e.Active || !slices.Equal(e.Granted, []string{"system.read"}) || e.CID != testCID || e.Schema != 1 {
		t.Fatalf("registry %+v", e)
	}
	fi, err := os.Stat(r.registryPath("probe"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("registry file %v %v", fi, err)
	}
	if di, err := os.Stat(r.pluginsDir()); err != nil || di.Mode().Perm() != 0o700 {
		t.Fatalf("registry folder %v %v", di, err)
	}
	if a := r.ask(t, pluginLine(opPluginRun, "probe")); a.Code != codePluginInactive {
		t.Fatalf("run before activate: %+v", a)
	}
	if a := r.ask(t, pluginLine(opPluginActivate, "probe")); a.Code != codeSuccess {
		t.Fatalf("activate %+v", a)
	}
	if a := r.ask(t, pluginLine(opPluginActivate, "probe")); a.Code != codeAlreadyInState {
		t.Fatalf("second activate %+v", a)
	}
	if p := list()[0]; !p.Installed || !p.Active || !slices.Equal(p.Granted, []string{"system.read"}) {
		t.Fatalf("after activate %+v", p)
	}
	// Run: the fixed vector, nothing of the request in it.
	if a := r.ask(t, pluginLine(opPluginRun, "probe")); a.Code != codeSuccess {
		t.Fatalf("run %+v", a)
	}
	want, _ := pluginArgv(pluginTable[0])
	if runs := r.runList(); len(runs) != 1 || !slices.Equal(runs[0], want) {
		t.Fatalf("systemd-run %q", runs)
	}
	r.setActive(pluginUnit("probe"), true)
	if a := r.ask(t, pluginLine(opPluginRun, "probe")); a.Code != codeAlreadyInState {
		t.Fatalf("run while it runs: %+v", a)
	}
	if a := r.ask(t, pluginLine(opPluginStop, "probe")); a.Code != codeSuccess {
		t.Fatalf("stop %+v", a)
	}
	if a := r.ask(t, pluginLine(opPluginStop, "probe")); a.Code != codeAlreadyInState {
		t.Fatalf("second stop %+v", a)
	}
	// Revoke and grant: only within the ceiling.
	if a := r.ask(t, pluginLine(opPluginRevoke, "probe", "system.read")); a.Code != codeSuccess {
		t.Fatalf("revoke %+v", a)
	}
	if e, _ := r.registry(t, "probe"); len(e.Granted) != 0 {
		t.Fatalf("after revoke %+v", e)
	}
	if a := r.ask(t, pluginLine(opPluginGrant, "probe", "service.control:"+demo)); a.Code != codeCapabilityNotGranted {
		t.Fatalf("grant outside the ceiling %+v", a)
	}
	if a := r.ask(t, pluginLine(opPluginGrant, "probe", "system.read")); a.Code != codeSuccess {
		t.Fatalf("grant %+v", a)
	}
	// Deactivate stops a running plugin.
	r.setActive(pluginUnit("probe"), true)
	if a := r.ask(t, pluginLine(opPluginDeactivate, "probe")); a.Code != codeSuccess {
		t.Fatalf("deactivate %+v", a)
	}
	if r.active[pluginUnit("probe")] {
		t.Fatal("deactivate left the plugin running")
	}
	// Remove: the registry entry goes; a second remove has nothing to do.
	if a := r.ask(t, pluginLine(opPluginRemove, "probe")); a.Code != codeSuccess {
		t.Fatalf("remove %+v", a)
	}
	if _, found := r.registry(t, "probe"); found {
		t.Fatal("remove kept the registry entry")
	}
	if a := r.ask(t, pluginLine(opPluginRemove, "probe")); a.Code != codeAlreadyInState {
		t.Fatalf("second remove %+v", a)
	}
	// Purge without a state folder starts nothing; with one it starts the
	// purge vector.
	before := len(r.runList())
	if a := r.ask(t, pluginLine(opPluginPurge, "probe")); a.Code != codeSuccess || len(r.runList()) != before {
		t.Fatalf("purge without state %+v, runs %d", a, len(r.runList())-before)
	}
	if err := os.Mkdir(filepath.Join(r.o.privateStateDir, "oarfish-plugin-probe"), 0o700); err != nil {
		t.Fatal(err)
	}
	if a := r.ask(t, pluginLine(opPluginPurge, "probe")); a.Code != codeSuccess {
		t.Fatalf("purge %+v", a)
	}
	if runs := r.runList(); len(runs) != before+1 || !slices.Equal(runs[len(runs)-1], purgeArgv(pluginTable[0])) {
		t.Fatalf("purge vector %q", runs[len(runs)-1])
	}
	// The record: every change has its own line with the plugin, no secret.
	raw, _ := os.ReadFile(filepath.Join(r.state, recordFile))
	for _, op := range []string{opPluginInstall, opPluginActivate, opPluginRun, opPluginStop, opPluginRevoke, opPluginGrant, opPluginDeactivate, opPluginRemove, opPluginPurge} {
		if !strings.Contains(string(raw), `"op":"`+op+`","target":"plugin/probe","result":"success"`) {
			t.Errorf("no record line for %s:\n%s", op, raw)
		}
	}
	if strings.Contains(string(raw), testGrant) || !strings.Contains(string(raw), `"plugin":"probe"`) {
		t.Errorf("record:\n%s", raw)
	}
}

// A refused request leaves the registry as it was and changes nothing.
func TestPluginRefusals(t *testing.T) {
	for _, c := range []struct {
		name string
		prep func(r *rig)
		line string
		want code
	}{
		{"unknown id", nil, pluginLine(opPluginInstall, "assist", "system.read"), codePluginUnknown},
		{"unknown id for run", nil, pluginLine(opPluginRun, "nothere"), codePluginUnknown},
		{"capability outside the ceiling", nil, pluginLine(opPluginInstall, "probe", "network.read"), codeCapabilityNotGranted},
		{"never for a plugin", nil, pluginLine(opPluginInstall, "probe", "system.power"), codeCapabilityNotGranted},
		{"without the mode", nil, strings.Replace(pluginLine(opPluginInstall, "probe", "system.read"), testGrant, strings.Repeat("b", 64), 1), codeAdminRequired},
		{"grant before install", nil, pluginLine(opPluginGrant, "probe", "system.read"), codePluginInactive},
		{"activate before install", nil, pluginLine(opPluginActivate, "probe"), codePluginInactive},
		{"platform", func(r *rig) {
			r.o.platform = func() platformFacts { return platformFacts{Arch: "amd64", ID: "debian"} }
		},
			pluginLine(opPluginInstall, "probe", "system.read"), codePlatformNotAllowed},
		{"another os", func(r *rig) {
			r.o.platform = func() platformFacts { return platformFacts{Arch: "arm64", ID: "fedora"} }
		},
			pluginLine(opPluginInstall, "probe", "system.read"), codePlatformNotAllowed},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			if c.prep != nil {
				c.prep(r)
			}
			if a := r.ask(t, c.line); a.Code != c.want {
				t.Fatalf("%+v, want %s", a, c.want)
			}
			if _, found := r.registry(t, "probe"); found {
				t.Error("a refused request wrote the registry")
			}
			if len(r.runList()) != 0 {
				t.Error("a refused request started something")
			}
		})
	}
	// The platform allows Ubuntu and Debian of arm64.
	for _, f := range []platformFacts{{Arch: "arm64", ID: "ubuntu", IDLike: []string{"debian"}}, {Arch: "arm64", ID: "raspbian", IDLike: []string{"debian"}}} {
		r := newRig(t)
		r.o.platform = func() platformFacts { return f }
		if a := r.ask(t, pluginLine(opPluginInstall, "probe", "system.read")); a.Code != codeSuccess {
			t.Errorf("%+v: %+v", f, a)
		}
	}
}

// The rate window of plugin.run.
func TestPluginRunRateLimit(t *testing.T) {
	r := newRig(t)
	r.installActive(t, "probe", "system.read")
	for i := 0; i < pluginRunMax; i++ {
		if a := r.ask(t, pluginLine(opPluginRun, "probe")); a.Code != codeSuccess {
			t.Fatalf("run %d: %+v", i, a)
		}
	}
	a := r.ask(t, pluginLine(opPluginRun, "probe"))
	if a.Code != codeRateLimited || a.RetryAfterS < 1 {
		t.Fatalf("over the window: %+v", a)
	}
	if len(r.runList()) != pluginRunMax {
		t.Fatalf("%d starts", len(r.runList()))
	}
	if r.mayExit() {
		t.Error("the broker may exit while the run window holds slots")
	}
}

// systemd-run refuses (for example the core's socket is missing): job_failed,
// and nothing else changes.
func TestPluginRunStartFails(t *testing.T) {
	r := newRig(t)
	r.installActive(t, "probe", "system.read")
	r.runExit = 1
	if a := r.ask(t, pluginLine(opPluginRun, "probe")); a.Code != codeJobFailed {
		t.Fatalf("%+v", a)
	}
}

// ---- the check of P4 and its order ----------------------------------------------------

// A service operation made for a plugin passes the check of P4 in its order;
// each failing check answers its code, and a request that fails two checks
// answers the first. Nothing is looked up before the check passed.
func TestCheckOrderOfP4(t *testing.T) {
	type state struct {
		switchOn, unknown, notInstalled, inactive, notGranted, outsideCeiling, platform, noGrant bool
	}
	setup := func(t *testing.T, s state) (*rig, string) {
		withTable(t, []pluginDef{demoPlugin})
		r := newRig(t)
		caps := []string{"service.control:" + demo}
		if s.outsideCeiling {
			// Granted once, but this broker's ceiling no longer has it.
			pluginTable[0].Ceiling = []string{"system.read"}
		}
		if !s.notInstalled {
			granted := caps
			if s.notGranted {
				granted = []string{"system.read"}
			}
			body, _ := json.Marshal(registryEntry{Schema: 1, ID: demoPlugin.ID, Active: !s.inactive, Granted: granted, Changed: "2026-01-02T03:04:05Z", CID: testCID})
			r.putRegistry(t, demoPlugin.ID, string(body)+"\n")
		}
		if s.switchOn {
			writeFile(t, r.o.noPluginsPath, "", 0o644)
		}
		if s.platform {
			r.o.platform = func() platformFacts { return platformFacts{Arch: "amd64", ID: "debian"} }
		}
		id := demoPlugin.ID
		if s.unknown {
			id = "other-fake"
		}
		line := svcFor(opServiceStart, demo, id)
		if s.noGrant {
			line = strings.Replace(line, testGrant, strings.Repeat("b", 64), 1)
		}
		return r, line
	}
	cases := []struct {
		name string
		s    state
		want code
	}{
		{"all pass", state{}, codeSuccess},
		{"switch", state{switchOn: true}, codePluginsDisabled},
		{"unknown plugin", state{unknown: true}, codePluginUnknown},
		{"not installed", state{notInstalled: true}, codePluginInactive},
		{"inactive", state{inactive: true}, codePluginInactive},
		{"not granted", state{notGranted: true}, codeCapabilityNotGranted},
		{"outside the ceiling", state{outsideCeiling: true}, codeCapabilityNotGranted},
		{"platform", state{platform: true}, codePlatformNotAllowed},
		{"proof", state{noGrant: true}, codeAdminRequired},
		// Two failing checks: the first in the order answers.
		{"switch before unknown", state{switchOn: true, unknown: true}, codePluginsDisabled},
		{"switch before proof", state{switchOn: true, noGrant: true}, codePluginsDisabled},
		{"inactive before platform", state{inactive: true, platform: true}, codePluginInactive},
		{"not granted before platform", state{notGranted: true, platform: true}, codeCapabilityNotGranted},
		{"platform before proof", state{platform: true, noGrant: true}, codePlatformNotAllowed},
		{"unknown before not installed", state{unknown: true, notInstalled: true}, codePluginUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, line := setup(t, c.s)
			r.setActive(demo, false)
			r.stopOK = true
			a := r.ask(t, line)
			if c.want == codeSuccess {
				// Past the check the unit rules run: the start job of the rig
				// fails, so the answer is job_failed, which shows the check passed.
				if a.Code != codeJobFailed {
					t.Fatalf("%+v, want past the check", a)
				}
				return
			}
			if a.Code != c.want {
				t.Fatalf("%+v, want %s", a, c.want)
			}
			if len(r.calls) != 0 || len(r.window) != 0 {
				t.Errorf("a refused request reached systemctl or the rate window: %q", r.calls)
			}
			r.rec.flush()
			rec := r.records(t)
			if len(rec) == 0 || rec[len(rec)-1].Result != string(c.want) || rec[len(rec)-1].Op != opServiceStart {
				t.Errorf("the refusal is not in the record: %+v", rec)
			}
		})
	}
}

// An operation of a capability that only a plugin may hold is refused without
// plugin (P4). The package operations have one (G9.2); the rule is also
// tested with a table that marks service.control as such.
func TestPluginCapabilityWithoutPlugin(t *testing.T) {
	old := pluginOnly
	pluginOnly = []string{"service.control"}
	t.Cleanup(func() { pluginOnly = old })
	r := newRig(t)
	if a := r.ask(t, svc(opServiceStart, demo)); a.Code != codeCapabilityNotGranted {
		t.Fatalf("%+v", a)
	}
	if len(r.calls) != 0 {
		t.Error("systemctl ran")
	}
	pluginOnly = old
	for op := range opKeys {
		if only := isPluginOnly(capabilityOf(request{Op: op, Unit: demo})); only != isPackageOp(op) {
			t.Errorf("%s: plugin-only %v", op, only)
		}
	}
}

// ---- the emergency switch ---------------------------------------------------------------

func TestEmergencySwitch(t *testing.T) {
	r := newRig(t)
	r.installActive(t, "probe", "system.read")
	r.stopOK = true
	writeFile(t, r.o.noPluginsPath, "", 0o644)
	if s := r.status(); !s.PluginsDisabled {
		t.Error("status does not report the switch")
	}
	for _, line := range []string{
		pluginLine(opPluginList, ""), pluginLine(opPluginRun, "probe"), pluginLine(opPluginStop, "probe"),
		pluginLine(opPluginInstall, "probe", "system.read"), pluginLine(opPluginGrant, "probe", "system.read"),
		pluginLine(opPluginRevoke, "probe", "system.read"), pluginLine(opPluginActivate, "probe"),
		pluginLine(opPluginDeactivate, "probe"), pluginLine(opPluginRemove, "probe"), pluginLine(opPluginPurge, "probe"),
	} {
		if a := r.ask(t, line); a.Code != codePluginsDisabled {
			t.Errorf("%s: %+v", line, a)
		}
	}
	if len(r.runList()) != 0 {
		t.Error("a plugin started under the switch")
	}
	// stop_all still works and stops what runs.
	r.setActive(pluginUnit("probe"), true)
	if a := r.ask(t, pluginLine(opPluginStopAll, "")); a.Code != codeSuccess {
		t.Fatalf("stop_all: %+v", a)
	}
	if r.active[pluginUnit("probe")] {
		t.Error("stop_all left the plugin running")
	}
	if a := r.ask(t, pluginLine(opPluginStopAll, "")); a.Code != codeSuccess {
		t.Fatalf("stop_all with nothing running: %+v", a)
	}
	// Removed again: plugins work.
	os.Remove(r.o.noPluginsPath)
	if a := r.ask(t, pluginLine(opPluginList, "")); a.Code != codeSuccess {
		t.Fatalf("after the switch: %+v", a)
	}
}

// A switch that cannot be read (any error but "does not exist") counts as
// present.
func TestUnreadableSwitchCountsAsPresent(t *testing.T) {
	r := newRig(t)
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, file, "", 0o644)
	r.o.noPluginsPath = filepath.Join(file, "no-plugins") // ENOTDIR: not "does not exist"
	if !r.pluginsDisabled() {
		t.Error("an unreadable switch counts as absent")
	}
	if a := r.ask(t, pluginLine(opPluginList, "")); a.Code != codePluginsDisabled {
		t.Errorf("%+v", a)
	}
	if os.Geteuid() != 0 {
		dir := filepath.Join(t.TempDir(), "closed")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		r.o.noPluginsPath = filepath.Join(dir, "no-plugins")
		os.Chmod(dir, 0)
		t.Cleanup(func() { os.Chmod(dir, 0o700) })
		if !r.pluginsDisabled() {
			t.Error("a switch behind a closed folder counts as absent")
		}
	}
}

// ---- the registry file ------------------------------------------------------------------

func TestRegistryIsStrict(t *testing.T) {
	good := `{"schema":1,"id":"probe","active":true,"granted":["system.read"],"changed":"2026-01-02T03:04:05Z","cid":"` + testCID + `"}` + "\n"
	if _, err := decodeRegistry([]byte(good), "probe"); err != nil {
		t.Fatalf("good entry: %v", err)
	}
	for name, body := range map[string]string{
		"newer schema":     strings.Replace(good, `"schema":1`, `"schema":2`, 1),
		"schema as string": strings.Replace(good, `"schema":1`, `"schema":"1"`, 1),
		"unknown member":   strings.Replace(good, `"schema":1,`, `"schema":1,"x":1,`, 1),
		"duplicate member": strings.Replace(good, `"schema":1,`, `"schema":1,"schema":1,`, 1),
		"missing member":   strings.Replace(good, `"active":true,`, ``, 1),
		"null member":      strings.Replace(good, `"active":true`, `"active":null`, 1),
		"other id":         strings.Replace(good, `"id":"probe"`, `"id":"other"`, 1),
		"bad time":         strings.Replace(good, `2026-01-02T03:04:05Z`, `yesterday`, 1),
		"bad cid":          strings.Replace(good, testCID, "xyz", 1),
		"bad capability":   strings.Replace(good, `"system.read"`, `"system read"`, 1),
		"trailing data":    good + "{}",
		"oversize":         strings.Replace(good, `"probe"`, `"probe"`+strings.Repeat(" ", maxRegistrySize), 1),
		"not json":         "installed\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeRegistry([]byte(body), "probe"); err == nil {
				t.Fatal("accepted")
			}
			r := newRig(t)
			r.putRegistry(t, "probe", body)
			for _, line := range []string{pluginLine(opPluginList, ""), pluginLine(opPluginActivate, "probe"), pluginLine(opPluginInstall, "probe", "system.read")} {
				if a := r.ask(t, line); a.Code != codeInternal {
					t.Errorf("%s: %+v", line, a)
				}
			}
			// Refused, never reset: the file is as it was.
			if got, _ := os.ReadFile(r.registryPath("probe")); string(got) != body {
				t.Error("the file was changed")
			}
		})
	}
	// A link or a folder in place of the file.
	r := newRig(t)
	os.MkdirAll(r.pluginsDir(), 0o700)
	target := filepath.Join(t.TempDir(), "t")
	writeFile(t, target, good, 0o600)
	if err := os.Symlink(target, r.registryPath("probe")); err != nil {
		t.Fatal(err)
	}
	if a := r.ask(t, pluginLine(opPluginList, "")); a.Code != codeInternal {
		t.Errorf("link: %+v", a)
	}
}

// The registry is written atomically: no temporary file is left, and a folder
// that is not 0700 is refused.
func TestRegistryWriteAndFolder(t *testing.T) {
	r := newRig(t)
	if a := r.ask(t, pluginLine(opPluginInstall, "probe", "system.read")); a.Code != codeSuccess {
		t.Fatal(a)
	}
	ents, _ := os.ReadDir(r.pluginsDir())
	if len(ents) != 1 || ents[0].Name() != "probe.json" {
		t.Fatalf("folder %v", ents)
	}
	r2 := newRig(t)
	if err := os.Mkdir(r2.pluginsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if a := r2.ask(t, pluginLine(opPluginInstall, "probe", "system.read")); a.Code != codeInternal {
		t.Fatalf("open folder: %+v", a)
	}
}

// ---- the argument lists --------------------------------------------------------------

// The lists equal the blocks of ADR 0015 amendment A4; a changed line fails.
func TestPluginArgvMatchesTheADR(t *testing.T) {
	doc := readRepo(t, "docs/adr/0015-plugin-system.md")
	block := func(name string) []string {
		_, rest, ok := strings.Cut(doc, "```"+name+"\n")
		if !ok {
			t.Fatalf("no block %s in the ADR", name)
		}
		b, _, _ := strings.Cut(rest, "```")
		return strings.Split(strings.TrimRight(b, "\n"), "\n")
	}
	none, _ := pluginArgv(pluginTable[0])
	egress, _ := pluginArgv(pluginDef{ID: "probe", Sandbox: sandboxEgress})
	for name, got := range map[string][]string{
		"plugin-argv none probe":   none,
		"plugin-argv egress probe": egress,
		"plugin-purge probe":       purgeArgv(pluginTable[0]),
	} {
		if want := block(name); !slices.Equal(want, got) {
			t.Errorf("%s\nADR:  %q\ncode: %q", name, want, got)
		}
	}
	for _, line := range []string{"--property=PrivateNetwork=yes", "--property=IPAddressDeny=any", "--property=DynamicUser=yes", "--property=CapabilityBoundingSet="} {
		if !slices.Contains(none, line) {
			t.Errorf("profile none lacks %s", line)
		}
	}
	if slices.Contains(egress, "--property=PrivateNetwork=yes") || slices.Contains(egress, "--property=IPAddressDeny=any") {
		t.Error("the egress list closes the network")
	}
}

// Only the lists of the table start: any changed list is refused before
// systemd-run, and nothing of a request reaches a list.
func TestOnlyThePluginVectorsStart(t *testing.T) {
	good, _ := pluginArgv(pluginTable[0])
	if !allowedPluginShape(good) || !allowedPluginShape(purgeArgv(pluginTable[0])) {
		t.Fatal("the table's own lists are refused")
	}
	egress, _ := pluginArgv(pluginDef{ID: "probe", Sandbox: sandboxEgress})
	if allowedPluginShape(egress) {
		t.Error("the egress list starts although no plugin of the table has it")
	}
	for i := range good {
		bad := slices.Clone(good)
		bad[i] += "x"
		if allowedPluginShape(bad) {
			t.Errorf("a changed line %d is accepted", i)
		}
	}
	if allowedPluginShape(append(slices.Clone(good), "--property=User=root")) || allowedPluginShape(good[1:]) {
		t.Error("an added or a missing line is accepted")
	}
	other, _ := pluginArgv(pluginDef{ID: "other", Sandbox: sandboxNone})
	if allowedPluginShape(other) {
		t.Error("a list for an id outside the table is accepted")
	}
}

// ---- the deny list (ADR 0015 P6, "Activity page") -----------------------------------

func TestDenyListHasThePluginAndWorkerPrefixes(t *testing.T) {
	for _, unit := range []string{"oarfish-plugin-probe.service", "oarfish-op-hostread.service", "oarfish-op-packages.service"} {
		for _, op := range []string{opServiceStart, opServiceStop, opServiceRestart} {
			sys := (&fakeSys{}).show(showOut(unit))
			tb := newTestBroker(t, sys)
			if a := tb.ask(t, svc(op, unit)); a.Code != codeUnitDenied {
				t.Errorf("%s %s: %+v", op, unit, a)
			}
			// A transient one (as they really are) is refused by rule 7 already.
			sys = (&fakeSys{}).show(showOut(unit, "Transient", "yes"))
			tb = newTestBroker(t, sys)
			if a := tb.ask(t, svc(op, unit)); a.Code != codeUnitTransient {
				t.Errorf("transient %s %s: %+v", op, unit, a)
			}
		}
	}
	if denyList.matches("oarfish-plugins.service") || denyList.matches("oarfish-opx.service") {
		t.Error("the prefixes match more than the transient units")
	}
}

// TestReadPlatformFollowsLink: os-release is a link on Debian, Raspberry Pi OS
// and Ubuntu (/etc/os-release -> ../usr/lib/os-release). G8.2 opened it with
// O_NOFOLLOW, read no ids and refused every plugin with platform_not_allowed
// on a real device.
func TestReadPlatformFollowsLink(t *testing.T) {
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, "usr/lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "usr/lib/os-release"), []byte("PRETTY_NAME=\"x\"\nID=debian\nID_LIKE=\"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(d, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../usr/lib/os-release", filepath.Join(d, "etc/os-release")); err != nil {
		t.Fatal(err)
	}
	if f := readPlatform([]string{filepath.Join(d, "etc/os-release")}); f.ID != "debian" {
		t.Fatalf("through the link: %+v, want ID debian", f)
	}
	if f := readPlatform([]string{filepath.Join(d, "etc/missing"), filepath.Join(d, "usr/lib/os-release")}); f.ID != "debian" {
		t.Fatalf("fallback: %+v, want ID debian", f)
	}
	if f := readPlatform([]string{filepath.Join(d, "etc")}); f.ID != "" {
		t.Fatalf("a directory: %+v, want no ids", f)
	}
	if f := readPlatform(nil); f.ID != "" || !(adapterMatches("debian_family", f) == false) {
		t.Fatalf("no file: %+v, want no ids and no match", f)
	}
}

// A core of the release before G9 refuses a list with a member it does not
// know. It runs again when an update is rolled back after the component set
// changed: the answer must then carry no link_hosts, so no plugin that such a
// core can meet has one unless it was installed since.
func TestPluginListNamesLinkHostsOfInstalledPluginsOnly(t *testing.T) {
	r := newRig(t)
	raw := func() (string, []pluginState) {
		t.Helper()
		a := r.ask(t, pluginLine(opPluginList, ""))
		if a.Code != codeSuccess {
			t.Fatalf("list %+v", a)
		}
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		return string(b), a.Plugins
	}
	if text, _ := raw(); strings.Contains(text, "link_hosts") {
		t.Fatalf("nothing installed: %s", text)
	}
	r.installActive(t, "probe", "system.read")
	if text, _ := raw(); strings.Contains(text, "link_hosts") {
		t.Fatalf("probe installed: %s", text)
	}
	r.installActive(t, "tailscale", "host.read:network", "tailscale.read")
	if _, list := raw(); !slices.Equal(list[1].LinkHosts, []string{"login.tailscale.com"}) || len(list[0].LinkHosts) != 0 {
		t.Fatalf("tailscale installed: %+v", list)
	}
}
