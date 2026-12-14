package probe

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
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
	m, err := manifest.Decode(Manifest(), Texts(), v, manifest.Product)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// handlerKey is the SDK key of a contribution: the view of an object action
// is asked at the point page (ADR 0015 A5).
func handlerKey(c manifest.Contribution) string {
	switch c.Point {
	case contract.PointProvider:
		return c.Contract + "/state"
	case contract.PointObjectAction:
		return contract.PointPage + "/" + c.View
	}
	return c.Point + "/" + c.View
}

// The embedded manifest decodes with the product vocabulary, names this
// package's id and version, contributes at every extension point, and each
// contribution has its handler.
func TestManifestMatchesTheHandlers(t *testing.T) {
	m := decoded(t)
	if m.ID != ID || m.Version != Version {
		t.Fatalf("manifest %s %s, code %s %s", m.ID, m.Version, ID, Version)
	}
	p := Plugin("")
	points := map[string]bool{}
	views := 0
	for _, c := range m.Contributions {
		points[c.Point] = true
		k := handlerKey(c)
		_, view := p.Views[k]
		_, prov := p.Providers[k]
		if !view && !prov {
			t.Errorf("no handler for %s", k)
		}
		if view {
			views++
		}
	}
	for _, pt := range contract.Points {
		if !points[pt.ID] {
			t.Errorf("no contribution at %s", pt.ID)
		}
	}
	// the page's further views are reached by link_internal, within C-7
	extra := len(p.Views) - views
	if extra != 1 || len(p.Views) > views+contract.Limits.PageViews-1 {
		t.Errorf("%d page views beyond the contributions", extra)
	}
}

type host struct {
	t  *testing.T
	hc net.Conn
	r  *bufio.Reader
}

func serve(t *testing.T, dir string) (*host, chan error) {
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
	go func() { done <- sdk.Serve(pc, Plugin(dir), sdk.Options{}) }()
	h := &host{t: t, hc: hc, r: bufio.NewReader(hc)}
	h.read() // hello
	return h, done
}

func (h *host) read() []byte {
	h.t.Helper()
	_ = h.hc.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := h.r.ReadBytes('\n')
	if err != nil {
		h.t.Fatal(err)
	}
	return line
}

func (h *host) send(s string) { _, _ = h.hc.Write([]byte(s + "\n")) }

type result struct {
	Type     string            `json:"type"`
	CID      string            `json:"cid"`
	OK       bool              `json:"ok"`
	Code     string            `json:"code"`
	Elements []json.RawMessage `json:"elements"`
	Data     map[string]any    `json:"data"`
	Name     string            `json:"name"`
	Seq      int               `json:"seq"`
}

// exchange sends a request and answers the probe's calls: system.summary with
// a ratio, or a refusal when refuse is set.
func (h *host) exchange(req string, refuse bool) (result, []byte) {
	h.t.Helper()
	h.send(req)
	for {
		line := h.read()
		var r result
		if err := json.Unmarshal(line, &r); err != nil {
			h.t.Fatal(err)
		}
		if r.Type != "call" {
			return r, line
		}
		if r.Name != "system.summary" {
			h.t.Fatalf("unexpected call %s", r.Name)
		}
		if refuse {
			h.send(`{"type":"answer","cid":"` + r.CID + `","seq":1,"ok":false,"code":"capability_not_granted"}`)
		} else {
			h.send(`{"type":"answer","cid":"` + r.CID + `","seq":1,"ok":true,"data":{"memory_used_ratio":0.42}}`)
		}
	}
}

var keyRe = regexp.MustCompile(`"(plg\.[a-z0-9_.]+)"`)

func checkKeys(t *testing.T, m *manifest.Manifest, what string, line []byte) {
	t.Helper()
	for _, k := range keyRe.FindAllStringSubmatch(string(line), -1) {
		for _, lang := range []string{"de", "en"} {
			if m.Texts[lang][k[1]] == "" {
				t.Errorf("%s: key %s missing in %s", what, k[1], lang)
			}
		}
	}
}

// Each view over a socket pair with a fake host: a valid answer within the
// limits of its point (checked again by the core's decoder), and every key it
// uses is in both locale files. The page shows 14 elements, never
// link_external or progress (D-C124 item 2a).
func TestViewsAnswerInBothLanguages(t *testing.T) {
	m := decoded(t)
	h, done := serve(t, t.TempDir())
	seen := map[string]bool{}
	rules := func(point string) contract.AnswerRules {
		return contract.AnswerRules{PluginID: ID, Point: point,
			HasKey: func(k string) bool { return m.Texts["de"][k] != "" && m.Texts["en"][k] != "" },
			Sentences: func(k string) int {
				return max(contract.Sentences(m.Texts["de"][k]), contract.Sentences(m.Texts["en"][k]))
			}}
	}
	asked := append(slices.Clone(m.Contributions), manifest.Contribution{Point: contract.PointPage, View: "elements"})
	for _, c := range asked {
		if c.Point == contract.PointProvider {
			continue
		}
		point, args := c.Point, `{}`
		if c.Point == contract.PointObjectAction {
			point, args = contract.PointPage, `{"object":"`+c.Object+`","ref":"x1"}`
		}
		r, line := h.exchange(`{"type":"view","cid":"0123456789abcdef","point":"`+point+`","view":"`+c.View+`","args":`+args+`}`, false)
		if r.Type != "result" || !r.OK {
			t.Fatalf("%s: %s", c.Point, line)
		}
		raw, _ := json.Marshal(r.Elements)
		if _, err := contract.DecodeAnswer(raw, rules(point)); err != nil {
			t.Errorf("%s: the core's decoder refuses the answer", c.Point)
		}
		for _, e := range regexp.MustCompile(`"type":"([a-z_]+)"`).FindAllStringSubmatch(string(raw), -1) {
			seen[e[1]] = true
		}
		checkKeys(t, m, c.Point, line)
	}
	for _, e := range shown {
		if !seen[e] {
			t.Errorf("element %s is not shown", e)
		}
	}
	for _, e := range []string{"link_external", "progress"} {
		if seen[e] {
			t.Errorf("element %s is shown, D-C124 item 2a says tests only", e)
		}
	}
	if len(seen) != 14 {
		t.Errorf("%d elements shown, want 14", len(seen))
	}
	h.hc.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Without the system summary the page shows a notice instead of the meter.
func TestPageWithoutTheSummary(t *testing.T) {
	h, done := serve(t, "")
	r, line := h.exchange(`{"type":"view","cid":"0123456789abcdef","point":"page","view":"start","args":{}}`, true)
	if !r.OK || !strings.Contains(string(line), "plg.probe.notice.no_summary") || strings.Contains(string(line), `"type":"meter"`) {
		t.Fatalf("%s", line)
	}
	h.hc.Close()
	<-done
}

// The settings form stores the name in the state directory and nowhere else;
// the settings view shows it; a name outside the pattern is refused by the
// plugin itself.
func TestSettingsFormStoresInTheStateDirectory(t *testing.T) {
	m := decoded(t)
	dir := t.TempDir()
	h, done := serve(t, dir)
	r, line := h.exchange(`{"type":"action","cid":"0123456789abcdef","point":"settings.section","name":"save_label","args":{"label":"probe-1"}}`, false)
	if !r.OK {
		t.Fatalf("%s", line)
	}
	checkKeys(t, m, "save", line)
	b, err := os.ReadFile(filepath.Join(dir, "label"))
	if err != nil || string(b) != "probe-1\n" {
		t.Fatalf("state file %q %v", b, err)
	}
	// the same value again: nothing is written
	before, _ := os.Stat(filepath.Join(dir, "label"))
	time.Sleep(20 * time.Millisecond)
	if r, _ := h.exchange(`{"type":"action","cid":"0123456789abcdef","point":"settings.section","name":"save_label","args":{"label":"probe-1"}}`, false); !r.OK {
		t.Fatal("the same value was refused")
	}
	after, _ := os.Stat(filepath.Join(dir, "label"))
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("the same value was written again")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("%d files in the state directory", len(entries))
	}
	_, line = h.exchange(`{"type":"view","cid":"0123456789abcdef","point":"settings.section","view":"settings","args":{}}`, false)
	if !strings.Contains(string(line), `"probe-1"`) {
		t.Fatalf("settings view does not show the name: %s", line)
	}
	for _, bad := range []string{`{"label":"Probe"}`, `{"label":"a/b"}`, `{"label":"ok","x":"y"}`, `{}`} {
		r, _ = h.exchange(`{"type":"action","cid":"0123456789abcdef","point":"settings.section","name":"save_label","args":`+bad+`}`, false)
		if r.OK || r.Code != sdk.CodeFailed {
			t.Errorf("%s: accepted", bad)
		}
	}
	h.hc.Close()
	<-done
}

// Without a state directory the form fails and nothing is written.
func TestSettingsFormWithoutStateDirectory(t *testing.T) {
	h, done := serve(t, "")
	r, _ := h.exchange(`{"type":"action","cid":"0123456789abcdef","point":"settings.section","name":"save_label","args":{"label":"x1"}}`, false)
	if r.OK {
		t.Fatal("saved without a state directory")
	}
	h.hc.Close()
	<-done
}

// The action ping and the provider answer.
func TestPingAndProvider(t *testing.T) {
	h, done := serve(t, "")
	r, line := h.exchange(`{"type":"action","cid":"0123456789abcdef","point":"page","name":"ping","args":{}}`, false)
	if !r.OK || !strings.Contains(string(line), "plg.probe.notice.pong") {
		t.Fatalf("%s", line)
	}
	r, line = h.exchange(`{"type":"provider","cid":"0123456789abcdef","contract":"diagnostic.probe","request":"state","args":{}}`, false)
	if !r.OK || r.Data["state"] != "ready" || r.Data["version"] != Version || len(r.Data) != 2 {
		t.Fatalf("%s", line)
	}
	h.hc.Close()
	<-done
}
