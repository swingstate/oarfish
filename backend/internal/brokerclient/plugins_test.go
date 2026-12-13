package brokerclient

import (
	"context"
	"strings"
	"testing"
)

// Each plugin operation is sent with exactly the members the broker's
// operation table names (cmd/oarfish-broker, opKeys).
func TestPluginRequestShapes(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"success"}`+"\n"))
	head := `{"v":1,"op":"%s","correlation_id":"0123456789abcdef"`
	h := func(op string) string { return strings.Replace(head, "%s", op, 1) }
	cases := []struct {
		op    PluginOp
		caps  []string
		grant string
		want  string
	}{
		{PluginStopAll, nil, "", h("plugin.stop_all") + "}\n"},
		{PluginRun, nil, "", h("plugin.run") + `,"plugin":"probe"}` + "\n"},
		{PluginStop, nil, "", h("plugin.stop") + `,"plugin":"probe"}` + "\n"},
		{PluginActivate, nil, testGrant, h("plugin.activate") + `,"grant":"` + testGrant + `","plugin":"probe"}` + "\n"},
		{PluginDeactivate, nil, testGrant, h("plugin.deactivate") + `,"grant":"` + testGrant + `","plugin":"probe"}` + "\n"},
		{PluginRemove, nil, testGrant, h("plugin.remove") + `,"grant":"` + testGrant + `","plugin":"probe"}` + "\n"},
		{PluginPurge, nil, testGrant, h("plugin.purge") + `,"grant":"` + testGrant + `","plugin":"probe"}` + "\n"},
		{PluginInstall, []string{"system.read"}, testGrant, h("plugin.install") + `,"grant":"` + testGrant + `","plugin":"probe","capabilities":["system.read"]}` + "\n"},
		{PluginGrant, []string{"service.control:demo.service"}, testGrant, h("plugin.grant") + `,"grant":"` + testGrant + `","plugin":"probe","capabilities":["service.control:demo.service"]}` + "\n"},
		{PluginRevoke, []string{}, testGrant, h("plugin.revoke") + `,"grant":"` + testGrant + `","plugin":"probe","capabilities":[]}` + "\n"},
	}
	for _, c := range cases {
		before := len(f.lines)
		a := client(f.path).PluginDo(context.Background(), c.op, "probe", c.caps, c.grant, cid)
		if a.Code != CodeSuccess {
			t.Errorf("%s: %+v", c.op, a)
			continue
		}
		f.mu.Lock()
		got := f.lines[before]
		f.mu.Unlock()
		if got != c.want {
			t.Errorf("%s sent %q\nwant %q", c.op, got, c.want)
		}
	}
}

// A request without the shape of its operation is not sent.
func TestPluginRequestRefusedBeforeSending(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"success"}`+"\n"))
	for name, c := range map[string]struct {
		op          PluginOp
		id          string
		caps        []string
		grant, cid0 string
	}{
		"bad id":            {PluginRun, "Probe", nil, "", cid},
		"bad cid":           {PluginRun, "probe", nil, "", "x"},
		"no grant":          {PluginActivate, "probe", nil, "", cid},
		"no caps":           {PluginInstall, "probe", nil, testGrant, cid},
		"bad cap":           {PluginInstall, "probe", []string{"System.Read"}, testGrant, cid},
		"duplicate cap":     {PluginInstall, "probe", []string{"system.read", "system.read"}, testGrant, cid},
		"list via PluginDo": {PluginList, "probe", nil, "", cid},
		"unknown op":        {PluginOp("plugin.exec"), "probe", nil, "", cid},
	} {
		if a := client(f.path).PluginDo(context.Background(), c.op, c.id, c.caps, c.grant, c.cid0); a.Code != CodeInternal {
			t.Errorf("%s: %+v", name, a)
		}
	}
	if n := f.conns.Load(); n != 0 {
		t.Fatalf("%d connections", n)
	}
}

// Plugin codes pass, others and malformed answers are internal.
func TestPluginAnswers(t *testing.T) {
	for answer, want := range map[string]Answer{
		`{"v":1,"code":"plugins_disabled"}`:               {Code: CodePluginsDisabled},
		`{"v":1,"code":"capability_not_granted"}`:         {Code: CodeCapabilityNotGranted},
		`{"v":1,"code":"rate_limited","retry_after_s":3}`: {Code: CodeRateLimited, RetryAfterS: 3},
		`{"v":1,"code":"rate_limited"}`:                   {Code: CodeInternal},
		`{"v":1,"code":"success","retry_after_s":3}`:      {Code: CodeInternal},
		`{"v":1,"code":"power_requested"}`:                {Code: CodeInternal},
		`{"v":1,"code":"success","x":1}`:                  {Code: CodeInternal},
		`{"v":2,"code":"success"}`:                        {Code: CodeInternal},
		`{"V":1,"code":"success"}`:                        {Code: CodeInternal},
	} {
		f := newFakeBroker(t, answering(answer+"\n"))
		if a := client(f.path).PluginDo(context.Background(), PluginRun, "probe", nil, "", cid); a != want {
			t.Errorf("%s: %+v, want %+v", answer, a, want)
		}
	}
}

// The status: operations and the switch; a broker before G8.2 has no switch.
func TestStatusDecode(t *testing.T) {
	cases := map[string]struct {
		ok   bool
		want Status
	}{
		`{"v":1,"code":"success","operations":["status","plugin.run"],"plugins_disabled":true}`: {true, Status{Operations: []string{"status", "plugin.run"}, PluginsDisabled: true, PluginSystem: true}},
		`{"v":1,"code":"success","operations":["status"]}`:                                      {true, Status{Operations: []string{"status"}}},
		`{"v":1,"code":"success","plugins_disabled":null}`:                                      {false, Status{}},
		`{"v":1,"code":"success","operations":"x"}`:                                             {false, Status{}},
		`{"v":1,"code":"internal"}`:                                                             {false, Status{}},
		`{"v":1,"code":"success","Operations":[]}`:                                              {false, Status{}},
	}
	for raw, c := range cases {
		s, ok := decodeStatus([]byte(raw))
		if ok != c.ok || ok && (strings.Join(s.Operations, ",") != strings.Join(c.want.Operations, ",") || s.PluginsDisabled != c.want.PluginsDisabled || s.PluginSystem != c.want.PluginSystem) {
			t.Errorf("%s: %+v %v", raw, s, ok)
		}
	}
	f := newFakeBroker(t, answering(`{"v":1,"code":"success","operations":["status"],"plugins_disabled":false}`+"\n"))
	s, code := client(f.path).Status(context.Background(), cid)
	if code != CodeSuccess || !s.PluginSystem || s.PluginsDisabled {
		t.Fatalf("%+v %s", s, code)
	}
	if f.lines[0] != `{"v":1,"op":"status","correlation_id":"0123456789abcdef"}`+"\n" {
		t.Fatalf("%q", f.lines[0])
	}
}

// plugin.list: strict entries; a refusal has no list.
func TestPluginList(t *testing.T) {
	for answer, wantCode := range map[string]Code{
		`{"v":1,"code":"success","plugins":[{"id":"probe","installed":true,"active":true,"granted":["system.read"],"sandbox":"none"}]}`: CodeSuccess,
		`{"v":1,"code":"success"}`:                       CodeSuccess,
		`{"v":1,"code":"plugins_disabled"}`:              CodePluginsDisabled,
		`{"v":1,"code":"plugins_disabled","plugins":[]}`: CodeInternal,
		`{"v":1,"code":"success","plugins":[{"id":"probe","installed":false,"active":true,"granted":[],"sandbox":"none"}]}`:      CodeInternal,
		`{"v":1,"code":"success","plugins":[{"id":"probe","installed":true,"active":true,"sandbox":"none"}]}`:                    CodeInternal,
		`{"v":1,"code":"success","plugins":[{"id":"probe","installed":true,"active":true,"granted":[],"sandbox":"none","x":1}]}`: CodeInternal,
		`{"v":1,"code":"success","plugins":[{"id":"Probe","installed":true,"active":true,"granted":[],"sandbox":"none"}]}`:       CodeInternal,
	} {
		f := newFakeBroker(t, answering(answer+"\n"))
		list, code := client(f.path).PluginList(context.Background(), cid)
		if code != wantCode {
			t.Errorf("%s: %s, want %s", answer, code, wantCode)
		}
		if code == CodeSuccess && strings.Contains(answer, "probe") && (len(list) != 1 || list[0].ID != "probe" || !list[0].Active) {
			t.Errorf("%s: %+v", answer, list)
		}
	}
}

// DoForPlugin adds the member plugin; a refusal of the check of P4 passes.
func TestDoForPlugin(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"capability_not_granted"}`+"\n"))
	a := client(f.path).DoForPlugin(context.Background(), OpRestart, "demo-app.service", testGrant, cid, "probe")
	if a.Code != CodeCapabilityNotGranted {
		t.Fatalf("%+v", a)
	}
	want := `{"v":1,"op":"service.restart","unit":"demo-app.service","correlation_id":"0123456789abcdef","grant":"` + testGrant + `","plugin":"probe"}` + "\n"
	if f.lines[0] != want {
		t.Fatalf("%q", f.lines[0])
	}
	if a := client(f.path).DoForPlugin(context.Background(), OpRestart, "demo-app.service", testGrant, cid, "a"); a.Code != CodeInternal {
		t.Fatal("a bad plugin id was sent")
	}
}
