package brokerclient

import (
	"context"
	"strings"
	"testing"
)

// The three requests of the device name, byte for byte, and what is never
// sent.
func TestHostnameRequests(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"success"}`+"\n"))
	c, ctx := client(f.path), context.Background()
	if code, _ := c.HostnameSet(ctx, "oarfish-test-a", testGrant, hostCID); code != CodeSuccess {
		t.Errorf("set: %s", code)
	}
	if code := c.HostnameRevert(ctx, hostCID); code != CodeSuccess {
		t.Errorf("revert: %s", code)
	}
	if code := c.HostnameConfirm(ctx, hostCID); code != CodeSuccess {
		t.Errorf("confirm: %s", code)
	}
	want := `{"v":1,"op":"system.hostname_set","correlation_id":"` + hostCID + `","grant":"` + testGrant + `","name":"oarfish-test-a"}` + "\n" +
		`{"v":1,"op":"system.hostname_revert","correlation_id":"` + hostCID + `"}` + "\n" +
		`{"v":1,"op":"system.hostname_confirm","correlation_id":"` + hostCID + `"}` + "\n"
	if strings.Join(f.lines, "") != want {
		t.Errorf("lines %q", f.lines)
	}
	sent := len(f.lines)
	for _, name := range []string{"", "Oarfish", "a b", "a;b", "-a", "localhost", "123", strings.Repeat("a", 64), "a.b"} {
		if code, _ := c.HostnameSet(ctx, name, testGrant, hostCID); code != CodeHostnameInvalid {
			t.Errorf("%q: %s", name, code)
		}
	}
	if code, _ := c.HostnameSet(ctx, "oarfish-test-a", "no grant", hostCID); code != CodeInternal {
		t.Errorf("no grant: %s", code)
	}
	if c.HostnameRevert(ctx, "x") != CodeInternal || c.HostnameConfirm(ctx, "x") != CodeInternal {
		t.Error("a malformed correlation id was accepted")
	}
	if len(f.lines) != sent {
		t.Error("a request that must not leave was sent")
	}
}

func TestDecodeHostnameAnswer(t *testing.T) {
	for raw, want := range map[string]struct {
		code  Code
		retry int
	}{
		`{"v":1,"code":"success"}`:                         {CodeSuccess, 0},
		`{"v":1,"code":"hostname_pending"}`:                {CodeHostnamePending, 0},
		`{"v":1,"code":"hostname_invalid"}`:                {CodeHostnameInvalid, 0},
		`{"v":1,"code":"hostname_unsupported"}`:            {CodeHostnameUnsupported, 0},
		`{"v":1,"code":"hostname_failed"}`:                 {CodeHostnameFailed, 0},
		`{"v":1,"code":"operation_unknown"}`:               {CodeOperationUnknown, 0},
		`{"v":1,"code":"admin_required"}`:                  {CodeAdminRequired, 0},
		`{"v":1,"code":"rate_limited","retry_after_s":30}`: {CodeRateLimited, 30},
		`{"v":1,"code":"rate_limited"}`:                    {CodeInternal, 0},
		`{"v":1,"code":"success","retry_after_s":3}`:       {CodeInternal, 0},
		`{"v":1,"code":"rate_limited","retry_after_s":0}`:  {CodeInternal, 0},
		`{"v":1,"code":"success","name":"oarfish-test-a"}`: {CodeInternal, 0},
		`{"v":1,"code":"success","state":"active"}`:        {CodeInternal, 0},
		`{"v":2,"code":"success"}`:                         {CodeInternal, 0},
		`{"v":1,"code":"unit_masked"}`:                     {CodeInternal, 0},
		`{"v":1,"code":"success","code":"success"}`:        {CodeInternal, 0},
		`{"v":1,"Code":"success"}`:                         {CodeInternal, 0},
		`{"v":1,"code":null}`:                              {CodeInternal, 0},
		`[]`:                                               {CodeInternal, 0},
		``:                                                 {CodeInternal, 0},
	} {
		if code, retry := decodeHostnameAnswer([]byte(raw)); code != want.code || retry != want.retry {
			t.Errorf("%s: %s %d", raw, code, retry)
		}
	}
}

func FuzzDecodeHostnameAnswer(f *testing.F) {
	for _, s := range []string{`{"v":1,"code":"success"}`, `{"v":1,"code":"rate_limited","retry_after_s":30}`, `{"v":1,"code":"x"}`, `{`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		code, retry := decodeHostnameAnswer(raw)
		if !hostnameCodeSet[code] {
			t.Fatalf("code %q", code)
		}
		if (retry > 0) != (code == CodeRateLimited) {
			t.Fatalf("retry %d with %s", retry, code)
		}
	})
}
