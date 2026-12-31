package publish

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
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
	b, ok := manifest.BuiltinFiles(ID)
	if !ok {
		t.Fatal("no built-in manifest")
	}
	m, err := manifest.Decode(b.Manifest, b.Texts, v, manifest.Product)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The manifest decodes with the product vocabulary and asks for the one
// capability of publishing only. The plugin has no action: every change is
// the core's own route, and the plugin process reads and shows only.
func TestManifestAsksOnlyForPublishManage(t *testing.T) {
	m := decoded(t)
	var caps []string
	for _, c := range m.Capabilities {
		caps = append(caps, c.ID)
	}
	if !slices.Equal(caps, []string{"publish.manage"}) || m.Sandbox != "none" || len(m.HostSoftware) != 0 {
		t.Fatalf("capabilities %v, sandbox %s, software %v", caps, m.Sandbox, m.HostSoftware)
	}
	p := Plugin("")
	if len(p.Actions) != 0 {
		t.Fatal("the plugin changes nothing")
	}
	for _, c := range m.Contributions {
		if p.Views[c.Point+"/"+c.View] == nil {
			t.Errorf("no view %s/%s", c.Point, c.View)
		}
	}
}

type answered struct {
	OK       bool              `json:"ok"`
	Elements []json.RawMessage `json:"elements"`
	Type     string            `json:"type"`
	Name     string            `json:"name"`
	Seq      int               `json:"seq"`
	raw      string
	calls    []string
}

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

// stateDoc is the answer of publish.status for one state of the page.
func stateDoc(setup, second, off, pending bool, proxyRunning, proxyPinned, loginRunning, loginPinned bool, apps int) string {
	var b strings.Builder
	b.WriteString(`{"setup":` + map[bool]string{true: "true", false: "false"}[setup] +
		`,"second":` + map[bool]string{true: "true", false: "false"}[second] +
		`,"off":` + map[bool]string{true: "true", false: "false"}[off] +
		`,"pending":` + map[bool]string{true: "true", false: "false"}[pending] +
		`,"proxy":{"running":` + map[bool]string{true: "true", false: "false"}[proxyRunning] +
		`,"pinned":` + map[bool]string{true: "true", false: "false"}[proxyPinned] + `}` +
		`,"login":{"running":` + map[bool]string{true: "true", false: "false"}[loginRunning] +
		`,"pinned":` + map[bool]string{true: "true", false: "false"}[loginPinned] + `}` +
		`,"apps":[`)
	for i := 0; i < apps; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"app":"jellyfin","sub":"fotos","login":"extra","class":"own","up":true}`)
	}
	b.WriteString(`]}`)
	if setup {
		doc := b.String()
		return strings.Replace(doc, `"setup":true`, `"setup":true,"base":"home.example.org","user":"name"`, 1)
	}
	return b.String()
}

// The compact view holds against the core's own decoder, has every text in
// both languages and no element that acts. It asks one call, publish.status,
// and nothing else.
func TestPageForEveryState(t *testing.T) {
	m := decoded(t)
	for _, c := range []struct {
		name string
		doc  string
		want []string
	}{
		{"not set up", stateDoc(false, false, false, false, false, false, false, false, 0),
			[]string{"plg.publish.state.not_setup"}},
		{"set up and on", stateDoc(true, true, false, false, true, true, true, true, 0),
			[]string{"plg.publish.state.on", "plg.publish.second.on", "plg.publish.component.running", "home.example.org"}},
		{"switched off", stateDoc(true, true, true, false, false, true, false, true, 0),
			[]string{"plg.publish.state.off", "plg.publish.notice.off", "plg.publish.component.stopped"}},
		{"second factor pending", stateDoc(true, false, false, true, true, true, true, true, 0),
			[]string{"plg.publish.second.pending"}},
		{"an update pending", stateDoc(true, true, false, false, true, false, true, true, 0),
			[]string{"plg.publish.notice.update", "plg.publish.component.update"}},
		{"apps published", stateDoc(true, true, false, false, true, true, true, true, 2),
			[]string{"plg.publish.row.apps", `"2"`}},
	} {
		a := ask(t, `{"type":"view","cid":"0123456789abcdef","point":"page","view":"start","args":{}}`,
			map[string]string{CallStatus: c.doc})
		if !a.OK || !slices.Equal(a.calls, []string{CallStatus}) {
			t.Fatalf("%s: %s %v", c.name, a.raw, a.calls)
		}
		raw, _ := json.Marshal(a.Elements)
		rules := contract.AnswerRules{PluginID: ID, Point: "page",
			HasKey: func(k string) bool { return m.Texts["de"][k] != "" && m.Texts["en"][k] != "" },
			Sentences: func(k string) int {
				return max(contract.Sentences(m.Texts["de"][k]), contract.Sentences(m.Texts["en"][k]))
			}}
		if _, err := contract.DecodeAnswer(raw, rules); err != nil {
			t.Fatalf("%s: the core's decoder refuses the answer: %v: %s", c.name, err, raw)
		}
		for _, k := range keyRe.FindAllStringSubmatch(a.raw, -1) {
			for _, lang := range []string{"de", "en"} {
				if m.Texts[lang][k[1]] == "" {
					t.Errorf("%s: key %s missing in %s", c.name, k[1], lang)
				}
			}
		}
		for _, w := range c.want {
			if !strings.Contains(a.raw, w) {
				t.Errorf("%s: no %s in %s", c.name, w, a.raw)
			}
		}
		if strings.Contains(a.raw, `"type":"action"`) {
			t.Errorf("%s: an element that acts: %s", c.name, a.raw)
		}
	}
}

// An answer that is not the state is no state: the view says so, and a
// refusal of the read is not guessed away.
func TestPageWhenTheCoreFails(t *testing.T) {
	for name, calls := range map[string]map[string]string{
		"no answer":        {},
		"a refusal":        {CallStatus: `{"code":"publish_engine_missing"}`},
		"a member missing": {CallStatus: `{"setup":true,"second":true,"off":false,"pending":false}`},
		"a base missing":   {CallStatus: strings.Replace(stateDoc(true, true, false, false, true, true, true, true, 0), `"base":"home.example.org",`, "", 1)},
	} {
		a := ask(t, `{"type":"view","cid":"0123456789abcdef","point":"page","view":"start","args":{}}`, calls)
		if !a.OK || !strings.Contains(a.raw, "plg.publish.unreadable.title") {
			t.Errorf("%s: %s", name, a.raw)
		}
	}
}
