package containers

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

// The manifest decodes with the product vocabulary and asks for the read of
// the domain and for its engine's package only. The plugin has no action: the
// installation is the core's own dialog.
func TestManifestOnlyReadsAndNamesTheEngine(t *testing.T) {
	m := decoded(t)
	var caps []string
	for _, c := range m.Capabilities {
		caps = append(caps, c.ID)
	}
	if !slices.Equal(caps, []string{"host.read:containers", "package.install:podman", "package.remove:podman", "container.read", "container.control", "container.deploy", "container.create", "registry.credentials"}) || m.Sandbox != "none" ||
		!slices.Equal(m.HostSoftware, []string{"podman"}) {
		t.Fatalf("capabilities %v, sandbox %s, software %v", caps, m.Sandbox, m.HostSoftware)
	}
	p := Plugin("")
	if len(p.Actions) != 0 {
		t.Fatal("the package operations are the core's")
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

const objectOf = `{"state":"%s","confirmable":false,"version":"5.4.2","unit":"inactive","interface":""}`

// The page holds against the core's own decoder, has every text in both
// languages and no element that acts. It asks one call, host.object for the
// engine, and nothing else.
func TestPageForEveryState(t *testing.T) {
	m := decoded(t)
	for _, state := range []string{"absent", "foreign", "in_use", "managed", "drifted", "unknown"} {
		a := ask(t, `{"type":"view","cid":"0123456789abcdef","point":"page","view":"engine","args":{}}`,
			map[string]string{CallObject: strings.Replace(objectOf, "%s", state, 1)})
		if !a.OK || !slices.Equal(a.calls, []string{CallObject}) {
			t.Fatalf("%s: %s %v", state, a.raw, a.calls)
		}
		raw, _ := json.Marshal(a.Elements)
		rules := contract.AnswerRules{PluginID: ID, Point: "page",
			HasKey: func(k string) bool { return m.Texts["de"][k] != "" && m.Texts["en"][k] != "" },
			Sentences: func(k string) int {
				return max(contract.Sentences(m.Texts["de"][k]), contract.Sentences(m.Texts["en"][k]))
			}}
		if _, err := contract.DecodeAnswer(raw, rules); err != nil {
			t.Fatalf("%s: the core's decoder refuses the answer: %v: %s", state, err, raw)
		}
		for _, k := range keyRe.FindAllStringSubmatch(a.raw, -1) {
			for _, lang := range []string{"de", "en"} {
				if m.Texts[lang][k[1]] == "" {
					t.Errorf("key %s missing in %s", k[1], lang)
				}
			}
		}
		if !strings.Contains(a.raw, "plg.containers.object."+state) || strings.Contains(a.raw, `"type":"action"`) {
			t.Errorf("%s: %s", state, a.raw)
		}
	}
}

// An answer that is not an object state is no state: the page says so.
func TestPageWhenTheCoreFails(t *testing.T) {
	for name, calls := range map[string]map[string]string{
		"no answer": {},
		"bad state": {CallObject: `{"state":"mine","confirmable":false}`},
	} {
		a := ask(t, `{"type":"view","cid":"0123456789abcdef","point":"page","view":"engine","args":{}}`, calls)
		if !a.OK || !strings.Contains(a.raw, "plg.containers.unreadable.title") {
			t.Errorf("%s: %s", name, a.raw)
		}
	}
}
