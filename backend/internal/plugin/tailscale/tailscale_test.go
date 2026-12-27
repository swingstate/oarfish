package tailscale

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
)

func decoded(t *testing.T) *manifest.Manifest {
	t.Helper()
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range manifest.Builtins() {
		if b.ID != ID {
			continue
		}
		m, err := manifest.Decode(b.Manifest, b.Texts, v, manifest.Product)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	t.Fatal("no built-in manifest")
	return nil
}

// The embedded manifest decodes with the product vocabulary, asks for reading
// and for its own package only, and each contribution has its handler. The
// plugin itself installs nothing: it has no action.
func TestManifestOnlyReads(t *testing.T) {
	m := decoded(t)
	var caps []string
	for _, c := range m.Capabilities {
		caps = append(caps, c.ID)
	}
	if !slices.Equal(caps, []string{"host.read:network", "tailscale.read", "tailscale.control", "package.install:tailscale", "package.remove:tailscale"}) || len(m.Packages) != 0 || m.Sandbox != "none" {
		t.Fatalf("capabilities %v, packages %v, sandbox %s", caps, m.Packages, m.Sandbox)
	}
	if !slices.Equal(m.Platforms.Requires, []string{"systemd", "tun"}) || !slices.Equal(m.Platforms.OSAdapters, []string{"raspberry_pi_os", "ubuntu"}) {
		t.Fatalf("platforms %+v", m.Platforms)
	}
	p := Plugin("")
	if len(p.Actions) != 0 {
		t.Fatal("the package operations are the core's, not actions of the plugin")
	}
	for _, c := range m.Contributions {
		if c.Point == contract.PointProvider {
			for _, r := range []string{"/state", "/claims"} {
				if p.Providers[c.Contract+r] == nil {
					t.Errorf("no provider %s%s", c.Contract, r)
				}
			}
			continue
		}
		if p.Views[c.Point+"/"+c.View] == nil {
			t.Errorf("no view %s/%s", c.Point, c.View)
		}
	}
}

const (
	objectOf    = `{"state":"%s","confirmable":%s,"version":"1.104.6","unit":"active","interface":"tailscale0"}`
	absentData  = `{"state":"absent","confirmable":false,"version":"","unit":"","interface":""}`
	runningData = `{"code":"success","state":"Running","tailnet":"example-net","node":"device-a","addresses":["100.64.0.1","fd7a:115c:a1e0::1"],"version":"1.104.6","health":["the clock is <wrong>"]}`
)

func object_(state string, confirmable bool) string {
	c := "false"
	if confirmable {
		c = "true"
	}
	return strings.Replace(strings.Replace(objectOf, "%s", state, 1), "%s", c, 1)
}

type answered struct {
	OK       bool              `json:"ok"`
	Elements []json.RawMessage `json:"elements"`
	Data     map[string]any    `json:"data"`
	Type     string            `json:"type"`
	Name     string            `json:"name"`
	Seq      int               `json:"seq"`
	raw      string
	calls    []string
}

// ask runs one request against a fake core: calls maps a call name to the data
// of its answer; a call without an entry is refused.
func ask(t *testing.T, req string, calls map[string]string) answered {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	conn := func(fd int) net.Conn {
		f := os.NewFile(uintptr(fd), "s")
		defer f.Close()
		c, err := net.FileConn(f)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	pc, hc := conn(fds[0]), conn(fds[1])
	done := make(chan error, 1)
	go func() { done <- sdk.Serve(pc, Plugin(""), sdk.Options{}) }()
	defer func() { hc.Close(); <-done }()
	r := bufio.NewReader(hc)
	read := func() []byte {
		_ = hc.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, err := r.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	read() // hello
	_, _ = hc.Write([]byte(req + "\n"))
	var names []string
	for {
		line := read()
		var a answered
		if err := json.Unmarshal(line, &a); err != nil {
			t.Fatal(err)
		}
		if a.Type != "call" {
			a.raw, a.calls = string(line), names
			return a
		}
		names = append(names, a.Name)
		out := `{"type":"answer","cid":"0123456789abcdef","seq":` + string(rune('0'+a.Seq)) + `,"ok":false,"code":"failed"}`
		if data, ok := calls[a.Name]; ok {
			out = `{"type":"answer","cid":"0123456789abcdef","seq":` + string(rune('0'+a.Seq)) + `,"ok":true,"data":` + data + `}`
		}
		_, _ = hc.Write([]byte(out + "\n"))
	}
}

var keyRe = regexp.MustCompile(`"(plg\.[a-z0-9_.]+)"`)

// view asks one view and holds it against the core's own decoder: within the
// limits of its point, every key in both languages, no action.
func view(t *testing.T, point, name string, calls map[string]string) answered {
	t.Helper()
	m := decoded(t)
	a := ask(t, `{"type":"view","cid":"0123456789abcdef","point":"`+point+`","view":"`+name+`","args":{}}`, calls)
	if !a.OK {
		t.Fatalf("%s: %s", point, a.raw)
	}
	raw, _ := json.Marshal(a.Elements)
	rules := contract.AnswerRules{PluginID: ID, Point: point,
		HasKey: func(k string) bool { return m.Texts["de"][k] != "" && m.Texts["en"][k] != "" },
		Sentences: func(k string) int {
			return max(contract.Sentences(m.Texts["de"][k]), contract.Sentences(m.Texts["en"][k]))
		}}
	if _, err := contract.DecodeAnswer(raw, rules); err != nil {
		t.Fatalf("%s: the core's decoder refuses the answer: %v: %s", point, err, raw)
	}
	for _, k := range keyRe.FindAllStringSubmatch(a.raw, -1) {
		for _, lang := range []string{"de", "en"} {
			if m.Texts[lang][k[1]] == "" {
				t.Errorf("key %s missing in %s", k[1], lang)
			}
		}
	}
	for _, bad := range []string{`"type":"action"`, `"type":"form"`, `"type":"link_external"`} {
		if strings.Contains(a.raw, bad) {
			t.Errorf("%s: %s in a part that only reads", point, bad)
		}
	}
	return a
}

// The daemon is read only for an object the person confirmed or Oarfish set
// up; a foreign or absent one is never asked about, on the page, the card and
// through the provider.
func TestDaemonIsReadOnlyForAConfirmedObject(t *testing.T) {
	for _, c := range []struct {
		name, object string
		reads        bool
	}{
		{"absent", absentData, false},
		{"unknown", `{"state":"unknown","confirmable":false,"version":"","unit":"","interface":""}`, false},
		{"foreign", object_("foreign", true), false},
		{"foreign, not usable", object_("foreign", false), false},
		{"in_use", object_("in_use", false), true},
		{"managed", object_("managed", false), true},
		{"drifted", object_("drifted", false), true},
	} {
		calls := map[string]string{CallObject: c.object, CallStatus: runningData}
		want := []string{CallObject}
		if c.reads {
			want = []string{CallObject, CallStatus}
		}
		for _, v := range [][2]string{{contract.PointSection, "network"}, {contract.PointDashboardCard, "card"}} {
			a := view(t, v[0], v[1], calls)
			if !slices.Equal(a.calls, want) {
				t.Errorf("%s %s: calls %v", c.name, v[0], a.calls)
			}
			if !c.reads && strings.Contains(a.raw, "plg.tailscale.state.connected") {
				t.Errorf("%s: a connection state without a read", c.name)
			}
		}
	}
}

func TestSection(t *testing.T) {
	a := view(t, contract.PointSection, "network", map[string]string{CallObject: absentData})
	if !strings.Contains(a.raw, "plg.tailscale.absent.text") || strings.Contains(a.raw, "key_value") {
		t.Errorf("absent: %s", a.raw)
	}
	a = view(t, contract.PointSection, "network", map[string]string{CallObject: object_("foreign", true)})
	for _, want := range []string{"plg.tailscale.object.foreign", "plg.tailscale.foreign.text", `"1.104.6"`, "plg.tailscale.service.active", `"tailscale0"`} {
		if !strings.Contains(a.raw, want) {
			t.Errorf("foreign: %s is missing: %s", want, a.raw)
		}
	}
	a = view(t, contract.PointSection, "network", map[string]string{CallObject: object_("in_use", false), CallStatus: runningData})
	for _, want := range []string{"plg.tailscale.object.in_use", "plg.tailscale.state.connected", "example-net", "device-a", "plg.tailscale.health.title"} {
		if !strings.Contains(a.raw, want) {
			t.Errorf("in_use: %s is missing: %s", want, a.raw)
		}
	}
	// The page shows the addresses in the same tab.
	if strings.Contains(a.raw, "100.64.0.1") {
		t.Errorf("in_use: the address stands twice: %s", a.raw)
	}
	for code, key := range errorTexts {
		a = view(t, contract.PointSection, "network", map[string]string{CallObject: object_("in_use", false), CallStatus: `{"code":"` + code + `"}`})
		if !strings.Contains(a.raw, key) {
			t.Errorf("%s: %s is missing: %s", code, key, a.raw)
		}
	}
	// a refused call, a broken answer and no object at all
	for _, calls := range []map[string]string{
		{CallObject: object_("in_use", false)},
		{CallObject: object_("in_use", false), CallStatus: `{"code":"success","peers":[]}`},
		{},
		{CallObject: `{"state":"mine","confirmable":true}`},
	} {
		a = view(t, contract.PointSection, "network", calls)
		if !strings.Contains(a.raw, "plg.tailscale.unreadable") {
			t.Errorf("%v: %s", calls, a.raw)
		}
	}
	for word, state := range map[string]string{"Stopped": "stopped", "NeedsLogin": "needs_login", "Starting": "connecting",
		"NeedsMachineAuth": "connecting", "NoState": "error", "InUseOtherUser": "error"} {
		a = view(t, contract.PointSection, "network", map[string]string{CallObject: object_("in_use", false),
			CallStatus: `{"code":"success","state":"` + word + `","tailnet":"","node":"","addresses":[],"version":"","health":[]}`})
		if !strings.Contains(a.raw, "plg.tailscale.state."+state) {
			t.Errorf("%s: %s", word, a.raw)
		}
	}
}

// The card shows state, first address and version: no name of the network or
// of the device, and a link to the page Netzwerk.
func TestCard(t *testing.T) {
	a := view(t, contract.PointDashboardCard, "card", map[string]string{CallObject: object_("in_use", false), CallStatus: runningData})
	for _, want := range []string{"plg.tailscale.state.connected", "100.64.0.1", "1.104.6", `"page":"network"`} {
		if !strings.Contains(a.raw, want) {
			t.Errorf("%s is missing: %s", want, a.raw)
		}
	}
	for _, bad := range []string{"example-net", "device-a", "fd7a:", "clock"} {
		if strings.Contains(a.raw, bad) {
			t.Errorf("%s on the card: %s", bad, a.raw)
		}
	}
}

func TestProvider(t *testing.T) {
	req := func(r string) string {
		return `{"type":"provider","cid":"0123456789abcdef","contract":"network.connectivity","request":"` + r + `","args":{}}`
	}
	calls := map[string]string{CallObject: object_("in_use", false), CallStatus: runningData}
	a := ask(t, req("state"), calls)
	if !a.OK || a.Data["state"] != "connected" || a.Data["object_state"] != "in_use" || a.Data["network"] != "example-net" ||
		a.Data["interface"] != "tailscale0" || len(a.Data) != 5 {
		t.Fatalf("%s", a.raw)
	}
	a = ask(t, req("claims"), calls)
	want := `"prefixes":["100.64.0.1/32","fd7a:115c:a1e0::1/128"]`
	if !a.OK || !strings.Contains(a.raw, want) || a.Data["default_route"] != "no" || a.Data["dns"] != "no" || a.Data["firewall"] != "no" {
		t.Fatalf("%s", a.raw)
	}
	a = ask(t, req("state"), map[string]string{CallObject: absentData})
	if !a.OK || a.Data["state"] != "not_installed" || a.Data["object_state"] != "absent" || !slices.Equal(a.calls, []string{CallObject}) {
		t.Fatalf("%s", a.raw)
	}
	a = ask(t, req("state"), map[string]string{CallObject: object_("foreign", true)})
	if !a.OK || a.Data["state"] != "error" || !slices.Equal(a.calls, []string{CallObject}) {
		t.Fatalf("%s", a.raw)
	}
	if a = ask(t, req("claims"), map[string]string{}); a.OK {
		t.Fatalf("claims without facts: %s", a.raw)
	}
}

// The note that only repeats "Gestoppt" is left out, a known note has a text of
// its own, any other stays as Tailscale wrote it.
func TestHealthNotes(t *testing.T) {
	notes := healthNotes(status{State: "Stopped", Health: []string{
		"Tailscale is stopped.",
		"Some peers are advertising routes but --accept-routes is false",
		"something new",
	}})
	want := []sdk.Element{sdk.Text("plg.tailscale.health.routes"), sdk.TextData("something new")}
	if !reflect.DeepEqual(notes, want) {
		t.Fatalf("notes = %+v, want %+v", notes, want)
	}
}
