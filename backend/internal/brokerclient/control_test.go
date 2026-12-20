package brokerclient

import (
	"context"
	"strings"
	"testing"
)

func TestTailscaleControlRequests(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"success"}`+"\n"))
	c, ctx := client(f.path), context.Background()
	var want []string
	for _, a := range []TailscaleAction{TailscaleLogin, TailscaleUp, TailscaleDown, TailscaleLogout} {
		if code := c.TailscaleControl(ctx, a, testGrant, hostCID); code != CodeSuccess {
			t.Errorf("%s: %s", a, code)
		}
		want = append(want, `{"v":1,"op":"tailscale.`+string(a)+`","correlation_id":"`+hostCID+`","grant":"`+testGrant+`","plugin":"tailscale"}`+"\n")
	}
	if strings.Join(f.lines, "") != strings.Join(want, "") {
		t.Errorf("lines %q", f.lines)
	}
	sent := len(f.lines)
	for _, code := range []Code{
		c.TailscaleControl(ctx, "set", testGrant, hostCID),
		c.TailscaleControl(ctx, TailscaleUp, "no grant", hostCID),
		c.TailscaleControl(ctx, TailscaleUp, testGrant, "x"),
	} {
		if code != CodeInternal {
			t.Errorf("%s", code)
		}
	}
	if len(f.lines) != sent {
		t.Error("a malformed request was sent")
	}
}

func TestTailscaleControlAnswers(t *testing.T) {
	for answer, want := range map[string]Code{
		`{"v":1,"code":"tailscale_state"}`:                 CodeTailscaleState,
		`{"v":1,"code":"tailscale_login_url_invalid"}`:     CodeTailscaleLoginURLInvalid,
		`{"v":1,"code":"host_not_managed"}`:                CodeHostNotManaged,
		`{"v":1,"code":"rate_limited","retry_after_s":30}`: CodeRateLimited,
		`{"v":1,"code":"os_busy"}`:                         CodeOSBusy,
		`{"v":1,"code":"success","login_url":"x"}`:         CodeInternal,
		`{"v":2,"code":"success"}`:                         CodeInternal,
		`{"v":1,"code":"nonsense"}`:                        CodeInternal,
	} {
		f := newFakeBroker(t, answering(answer+"\n"))
		if code := client(f.path).TailscaleControl(context.Background(), TailscaleDown, testGrant, hostCID); code != want {
			t.Errorf("%s: %s, want %s", answer, code, want)
		}
	}
}

// ADR 0012 A6 T-7: down carries the grant, up does not.
func TestTailscaleShieldsRequests(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"success"}`+"\n"))
	c, ctx := client(f.path), context.Background()
	if code := c.TailscaleShields(ctx, true, testGrant, hostCID); code != CodeSuccess {
		t.Errorf("down: %s", code)
	}
	if code := c.TailscaleShields(ctx, false, "", hostCID); code != CodeSuccess {
		t.Errorf("up: %s", code)
	}
	want := `{"v":1,"op":"tailscale.shields_down","correlation_id":"` + hostCID + `","grant":"` + testGrant + `","plugin":"tailscale"}` + "\n" +
		`{"v":1,"op":"tailscale.shields_up","correlation_id":"` + hostCID + `","plugin":"tailscale"}` + "\n"
	if strings.Join(f.lines, "") != want {
		t.Errorf("lines %q", f.lines)
	}
	sent := len(f.lines)
	if c.TailscaleShields(ctx, true, "no grant", hostCID) != CodeInternal || c.TailscaleShields(ctx, false, "", "x") != CodeInternal {
		t.Error("a malformed request was accepted")
	}
	if len(f.lines) != sent {
		t.Error("a malformed request was sent")
	}
}
