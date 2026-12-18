package brokerclient

import (
	"context"
	"strings"
	"testing"
)

const hostCID = "0123456789abcdef"

var preflightA = strings.Repeat("a", 64)

// The request lines have exactly the members of the broker.
func TestHostRequestShapes(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"internal"}`+"\n"))
	c := client(f.path)
	ctx := context.Background()
	c.HostLedger(ctx, hostCID)
	c.TailscaleStatus(ctx, hostCID)
	c.TailscaleUse(ctx, preflightA, testGrant, hostCID)
	want := []string{
		`{"v":1,"op":"host.ledger","correlation_id":"` + hostCID + `"}` + "\n",
		`{"v":1,"op":"tailscale.status","correlation_id":"` + hostCID + `","plugin":"tailscale"}` + "\n",
		`{"v":1,"op":"tailscale.use","correlation_id":"` + hostCID + `","grant":"` + testGrant + `","plugin":"tailscale","preflight":"` + preflightA + `"}` + "\n",
	}
	if strings.Join(f.lines, "") != strings.Join(want, "") {
		t.Errorf("lines %q", f.lines)
	}
	// A request without the right form is not sent.
	sent := len(f.lines)
	for _, a := range []Answer{
		c.TailscaleUse(ctx, "short", testGrant, hostCID),
		c.TailscaleUse(ctx, preflightA, "no grant", hostCID),
		c.TailscaleUse(ctx, preflightA, testGrant, "x"),
	} {
		if a.Code != CodeInternal {
			t.Errorf("%+v", a)
		}
	}
	if len(f.lines) != sent {
		t.Error("a malformed request was sent")
	}
}

func TestHostLedgerAnswers(t *testing.T) {
	row := `{"kind":"package","ref":"tailscale","state":"in_use","cid":"` + hostCID + `","plugin":"tailscale","time":"2026-01-02T03:04:05Z"}`
	for name, c := range map[string]struct {
		answer string
		code   Code
		rows   int
	}{
		"empty":          {`{"v":1,"code":"success","ledger":[]}`, CodeSuccess, 0},
		"one":            {`{"v":1,"code":"success","ledger":[` + row + `]}`, CodeSuccess, 1},
		"refused":        {`{"v":1,"code":"internal"}`, CodeInternal, 0},
		"no list":        {`{"v":1,"code":"success"}`, CodeInternal, 0},
		"another state":  {`{"v":1,"code":"success","ledger":[` + strings.Replace(row, "in_use", "foreign", 1) + `]}`, CodeInternal, 0},
		"an extra field": {`{"v":1,"code":"success","ledger":[` + strings.Replace(row, `"kind"`, `"x":1,"kind"`, 1) + `]}`, CodeInternal, 0},
		"not JSON":       {`x`, CodeInternal, 0},
	} {
		f := newFakeBroker(t, answering(c.answer+"\n"))
		rows, code := client(f.path).HostLedger(context.Background(), hostCID)
		if code != c.code || len(rows) != c.rows {
			t.Errorf("%s: %s %+v", name, code, rows)
		}
	}
}

func TestTailscaleStatusAnswers(t *testing.T) {
	member := `{"state":"Running","tailnet":"Example Net","node":"device-a","addresses":["192.0.2.10"],"version":"1.104.6","health":["a notice"],"login_url":""}`
	ok := `{"v":1,"code":"success","tailscale":` + member + `}`
	bad := func(old, new string) string { return strings.Replace(ok, old, new, 1) }
	for name, c := range map[string]struct {
		answer string
		code   Code
	}{
		"good":                  {ok, CodeSuccess},
		"a refusal":             {`{"v":1,"code":"tailscale_daemon_unreachable"}`, CodeTailscaleDaemonUnreachable},
		"rate":                  {`{"v":1,"code":"rate_limited","retry_after_s":2}`, CodeRateLimited},
		"an unknown code":       {`{"v":1,"code":"something"}`, CodeInternal},
		"success alone":         {`{"v":1,"code":"success"}`, CodeInternal},
		"refusal and member":    {bad(`"success"`, `"job_failed"`), CodeInternal},
		"an extra member":       {bad(`"health":["a notice"]`, `"health":[],"peers":[]`), CodeInternal},
		"a missing member":      {bad(`,"node":"device-a"`, ""), CodeInternal},
		"not an address":        {bad("192.0.2.10", "device-b"), CodeInternal},
		"a control sign":        {bad("device-a", `a\u001bb`), CodeInternal},
		"five notices":          {bad(`["a notice"]`, `["a","b","c","d","e"]`), CodeInternal},
		"null addresses":        {bad(`["192.0.2.10"]`, `null`), CodeInternal},
		"an address, connected": {bad(`"login_url":""`, `"login_url":"https://login.tailscale.com/a/0123456789abc"`), CodeInternal},
	} {
		f := newFakeBroker(t, answering(c.answer+"\n"))
		s, code := client(f.path).TailscaleStatus(context.Background(), hostCID)
		if code != c.code {
			t.Errorf("%s: %s, want %s", name, code, c.code)
		}
		if (code == CodeSuccess) != (s.State == "Running") {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

// Whatever the broker answers, what the core takes over keeps the bounds.
func FuzzDecodeTailscale(f *testing.F) {
	f.Add([]byte(`{"state":"Running","tailnet":"example-net","node":"device-a","addresses":["100.64.0.1"],"version":"1.104.6","health":["a"]}`))
	f.Add([]byte(`{"state":"","tailnet":"","node":"","addresses":[],"version":"","health":[]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		s, ok := decodeTailscale(raw)
		if !ok {
			return
		}
		if len(s.Addresses) > 4 || len(s.Health) > 4 || len([]rune(s.Tailnet)) > 128 || len([]rune(s.State)) > 32 {
			t.Fatalf("accepted %+v", s)
		}
	})
}
