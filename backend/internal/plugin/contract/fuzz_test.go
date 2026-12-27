package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

// FuzzDecodeAnswer: the answer decoder of the core never panics, is
// deterministic, and what it accepts stays within the limits of the point,
// uses only keys of the plugin, and re-encodes to an answer it accepts again.
func FuzzDecodeAnswer(f *testing.F) {
	for _, s := range []string{
		`[{"type":"text","text_key":"plg.p.a"}]`,
		`[{"type":"status","tone":"success","label_key":"plg.p.a"},{"type":"key_value","rows":[{"label_key":"plg.p.a","value":"x"}]}]`,
		`[{"type":"table","columns":["plg.p.a"],"table_rows":[{"cells":[{"data":"x"}],"actions":[{"type":"action","action":"go","label_key":"plg.p.a","tone":"default"}]}]}]`,
		`[{"type":"form","action":"save","submit_key":"plg.p.a","fields":[{"name":"n","kind":"text","label_key":"plg.p.a","pattern_id":"simple_name"}]}]`,
		`[{"type":"group","title_key":"plg.p.a","children":[{"type":"output","data":"password=x"}]}]`,
		`[{"type":"meter","value":0.5,"label_key":"plg.p.a","level":"ok","value_text":"50 %"}]`,
		`[{"type":"link_external","label_key":"plg.p.a","url":"https://example.org/x"}]`,
		`[{"type":"progress","operation":"0123456789abcdef","phase_key":"plg.p.a"}]`,
		`[{"type":"notice","tone":"warning","text_key":"plg.p.a"}]`,
		`[{"type":"key_value","rows":[{"label_key":"plg.p.a","value":""}]}]`,
		`[{"type":"table","columns":["plg.p.a"],"table_rows":[{"cells":[{"data":""}]}]}]`,
		`[]`, `{}`, `[null]`,
	} {
		for _, p := range []string{PointPage, PointSection, PointDashboardCard, PointSettingsSection} {
			f.Add([]byte(s), p)
		}
	}
	keys := func(k string) bool { return k == "plg.p.a" }
	f.Fuzz(func(t *testing.T, raw []byte, point string) {
		r := AnswerRules{PluginID: "p", Point: point, HasKey: keys, Sentences: func(string) int { return 1 }, LinkHosts: []string{"example.org"}}
		e1, err1 := DecodeAnswer(raw, r)
		e2, err2 := DecodeAnswer(raw, r)
		if (err1 == nil) != (err2 == nil) {
			t.Fatal("not deterministic")
		}
		if err1 != nil {
			if err1 != ErrAnswer {
				t.Fatalf("another error: %v", err1)
			}
			return
		}
		b1, _ := json.Marshal(e1)
		b2, _ := json.Marshal(e2)
		if string(b1) != string(b2) || len(b1) > AnswerLimit(point) {
			t.Fatal("unstable or too large")
		}
		for _, k := range strings.Split(string(b1), `"plg.`)[1:] {
			if !strings.HasPrefix(k, `p.a"`) {
				t.Fatalf("a key that is not the plugin's: %s", b1)
			}
		}
		if _, err := DecodeAnswer(b1, r); err != nil {
			t.Fatalf("its own output is refused: %s", b1)
		}
	})
}
