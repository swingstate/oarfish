package brokerclient

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The administration mode on the wire (ADR 0014 S3, TR1b-1). Throwaway
// passwords only.

const (
	fakePw  = "fake-test-password-1"
	fakeNew = "fake-test-password-2"
)

func adminClient(path string) *Client { c := New(path); c.deadline = 2 * time.Second; return c }

func TestAdminRequestShapes(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"success"}`+"\n"))
	for name, tc := range map[string]struct {
		req  AdminRequest
		want string
	}{
		"enroll": {AdminRequest{Op: AdminEnroll, Password: fakePw}, `{"v":1,"op":"admin.enroll","correlation_id":"` + cid + `","password":"` + fakePw + `"}`},
		"close":  {AdminRequest{Op: AdminClose, Grant: testGrant}, `{"v":1,"op":"admin.close","correlation_id":"` + cid + `","grant":"` + testGrant + `"}`},
		"all":    {AdminRequest{Op: AdminCloseAll}, `{"v":1,"op":"admin.close_all","correlation_id":"` + cid + `"}`},
		"change": {AdminRequest{Op: AdminChange, Password: fakePw, NewPassword: fakeNew}, `{"v":1,"op":"admin.change","correlation_id":"` + cid + `","password":"` + fakePw + `","new_password":"` + fakeNew + `"}`},
	} {
		tc.req.CorrelationID = cid
		before := len(f.lines)
		if a := adminClient(f.path).Admin(context.Background(), tc.req); a.Code != CodeSuccess {
			t.Errorf("%s: %+v", name, a)
		}
		f.mu.Lock()
		got := f.lines[before]
		f.mu.Unlock()
		if got != tc.want+"\n" {
			t.Errorf("%s sent %q\nwant %q", name, got, tc.want)
		}
	}
}

// A password goes on the wire as it is: the characters that encoding/json would
// escape by default stay one byte each, so that a password of 128 characters
// never outgrows the broker's bound.
func TestAdminPasswordIsNotEscaped(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"success"}`+"\n"))
	pw := `<&>"\ ` + strings.Repeat("\U0001F40B", 120)
	if a := adminClient(f.path).Admin(context.Background(), AdminRequest{Op: AdminEnroll, Password: pw, CorrelationID: cid}); a.Code != CodeSuccess {
		t.Fatalf("%+v", a)
	}
	f.mu.Lock()
	got := f.lines[0]
	f.mu.Unlock()
	if !strings.Contains(got, `"password":"<&>\"\\ `) || !utf8.ValidString(got) || len(got) > maxRequest {
		t.Fatalf("%q", got)
	}
}

func TestAdminOpenAnswer(t *testing.T) {
	ok := `{"v":1,"code":"success","grant":"` + testGrant + `","expires_in_s":900}` + "\n"
	f := newFakeBroker(t, answering(ok))
	a := adminClient(f.path).Admin(context.Background(), AdminRequest{Op: AdminOpen, Password: fakePw, CorrelationID: cid})
	if a != (AdminAnswer{Code: CodeSuccess, Grant: testGrant, ExpiresInS: 900}) {
		t.Fatalf("%+v", a)
	}
	// A lifetime is sent only when one was asked for, and up to 12 hours come back.
	long := newFakeBroker(t, answering(strings.Replace(ok, "900", "43200", 1)))
	if a := adminClient(long.path).Admin(context.Background(), AdminRequest{Op: AdminOpen, Password: fakePw, Minutes: 720, CorrelationID: cid}); a.ExpiresInS != 43200 {
		t.Fatalf("%+v", a)
	}
	for f, want := range map[*fakeBroker]bool{f: false, long: true} {
		f.mu.Lock()
		if strings.Contains(f.lines[0], `"minutes":720`) != want || strings.Contains(f.lines[0], "minutes") != want {
			t.Errorf("%q", f.lines[0])
		}
		f.mu.Unlock()
	}
	for _, c := range AdminCodes[1:] {
		line := `{"v":1,"code":"` + string(c) + `"}` + "\n"
		if c == CodeRateLimited {
			line = `{"v":1,"code":"rate_limited","retry_after_s":3}` + "\n"
		}
		f := newFakeBroker(t, answering(line))
		got := adminClient(f.path).Admin(context.Background(), AdminRequest{Op: AdminOpen, Password: fakePw, CorrelationID: cid})
		want := AdminAnswer{Code: c}
		if c == CodeRateLimited {
			want.RetryAfterS = 3
		}
		if got != want {
			t.Errorf("%s: %+v", c, got)
		}
	}
}

// Anything but the exact shape of its operation's answer is internal: a grant
// where none belongs, a grant of the wrong form, a code of another kind, a
// missing grant, an extra member.
func TestAdminAnswersThatCannotBeUsed(t *testing.T) {
	good := `"grant":"` + testGrant + `","expires_in_s":900`
	for name, tc := range map[string]struct {
		op  AdminOp
		ans string
	}{
		"success without grant":  {AdminOpen, `{"v":1,"code":"success"}`},
		"grant without expiry":   {AdminOpen, `{"v":1,"code":"success","grant":"` + testGrant + `"}`},
		"short grant":            {AdminOpen, `{"v":1,"code":"success","grant":"abc","expires_in_s":900}`},
		"upper case grant":       {AdminOpen, `{"v":1,"code":"success","grant":"` + strings.Repeat("A", 64) + `","expires_in_s":900}`},
		"expiry beyond 12 hours": {AdminOpen, `{"v":1,"code":"success","grant":"` + testGrant + `","expires_in_s":43201}`},
		"expiry zero":            {AdminOpen, `{"v":1,"code":"success","grant":"` + testGrant + `","expires_in_s":0}`},
		"grant on close":         {AdminClose, `{"v":1,"code":"success",` + good + `}`},
		"grant with an error":    {AdminOpen, `{"v":1,"code":"wrong_password",` + good + `}`},
		"service code":           {AdminOpen, `{"v":1,"code":"unit_denied"}`},
		"power code":             {AdminOpen, `{"v":1,"code":"accepted"}`},
		"admin_required":         {AdminOpen, `{"v":1,"code":"admin_required"}`},
		"state":                  {AdminOpen, `{"v":1,"code":"wrong_password","state":"active"}`},
		"retry without limit":    {AdminOpen, `{"v":1,"code":"wrong_password","retry_after_s":3}`},
		"limit without retry":    {AdminOpen, `{"v":1,"code":"rate_limited"}`},
		"unknown member":         {AdminOpen, `{"v":1,"code":"wrong_password","x":1}`},
		"unknown word":           {AdminOpen, `{"v":1,"code":"my_new_code"}`},
		"v 2":                    {AdminOpen, `{"v":2,"code":"wrong_password"}`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeBroker(t, answering(tc.ans+"\n"))
			req := AdminRequest{Op: tc.op, Password: fakePw, Grant: testGrant, CorrelationID: cid}
			if a := adminClient(f.path).Admin(context.Background(), req); a != (AdminAnswer{Code: CodeInternal}) {
				t.Fatalf("%+v", a)
			}
		})
	}
	// A service or power answer never carries a grant.
	f := newFakeBroker(t, answering(`{"v":1,"code":"success","grant":"`+testGrant+`","expires_in_s":900}`+"\n"))
	if a := client(f.path).Do(context.Background(), OpStart, "a.service", testGrant, cid); a.Code != CodeInternal {
		t.Fatalf("%+v", a)
	}
}

func TestAdminRequestRefusedBeforeSending(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"success"}`+"\n"))
	long := strings.Repeat("p", maxPasswordBytes+1)
	for name, r := range map[string]AdminRequest{
		"no password":        {Op: AdminOpen, CorrelationID: cid},
		"long password":      {Op: AdminOpen, Password: long, CorrelationID: cid},
		"no new password":    {Op: AdminChange, Password: fakePw, CorrelationID: cid},
		"short grant":        {Op: AdminClose, Grant: "abc", CorrelationID: cid},
		"no grant":           {Op: AdminClose, CorrelationID: cid},
		"bad correlation id": {Op: AdminOpen, Password: fakePw, CorrelationID: "short"},
		"unknown operation":  {Op: "admin.status", CorrelationID: cid},
		"service operation":  {Op: "service.start", CorrelationID: cid},
	} {
		if a := adminClient(f.path).Admin(context.Background(), r); a.Code != CodeInternal {
			t.Errorf("%s: %+v", name, a)
		}
	}
	if n := f.conns.Load(); n != 0 {
		t.Errorf("%d connections", n)
	}
	// A service or power request without a grant is not built either.
	if a := client(f.path).Do(context.Background(), OpStart, "a.service", "", cid); a.Code != CodeInternal {
		t.Errorf("%+v", a)
	}
	if got := powerClient(f.path).Power(context.Background(), OpReboot, "short", cid); got != CodeInternal {
		t.Errorf("%s", got)
	}
	if n := f.conns.Load(); n != 0 {
		t.Errorf("%d connections", n)
	}
}

func TestAdminUnavailableAndNoRetry(t *testing.T) {
	f := newFakeBroker(t, func(c net.Conn, _ string) {})
	f.ln.Close()
	if a := adminClient(f.path).Admin(context.Background(), AdminRequest{Op: AdminCloseAll, CorrelationID: cid}); a.Code != CodeUnavailable {
		t.Fatalf("%+v", a)
	}
	if AdminDeadline != 20*time.Second {
		t.Error("admin deadline")
	}
}

// FuzzDecodeAdminAnswer: the decoder never panics, and what it accepts has the
// shape of its operation: a grant and an expiry only with a successful open, a
// wait only with rate_limited, a code of the closed set of admin answers.
func FuzzDecodeAdminAnswer(f *testing.F) {
	for _, s := range []string{
		`{"v":1,"code":"success","grant":"` + testGrant + `","expires_in_s":900}`,
		`{"v":1,"code":"success"}`, `{"v":1,"code":"rate_limited","retry_after_s":3}`, `{"v":1,"code":"wrong_password"}`,
		`{"v":1,"code":"success","grant":"abc","expires_in_s":900}`, `{"v":1,"code":"unit_denied"}`, `{"v":2}`, `[`, ``,
	} {
		f.Add([]byte(s), true)
		f.Add([]byte(s), false)
	}
	f.Fuzz(func(t *testing.T, data []byte, open bool) {
		op := AdminClose
		if open {
			op = AdminOpen
		}
		a, ok := decodeAdminAnswer(data, op)
		if !ok {
			return
		}
		if !adminCodeSet[a.Code] {
			t.Fatalf("accepted code %q", a.Code)
		}
		if (a.Grant != "") != (open && a.Code == CodeSuccess) || (a.Grant != "" && !ValidGrant(a.Grant)) || (a.ExpiresInS != 0) != (a.Grant != "") {
			t.Fatalf("accepted %q as %+v for %s", data, a, op)
		}
		if (a.RetryAfterS != 0) != (a.Code == CodeRateLimited) {
			t.Fatalf("wait %d with %s", a.RetryAfterS, a.Code)
		}
	})
}

// TR1-FIX2: the full open window reaches the service as its own code.
func TestAdminOpenWindowCode(t *testing.T) {
	for _, op := range []AdminOp{AdminOpen, AdminChange} {
		a, ok := decodeAdminAnswer([]byte(`{"v":1,"code":"open_rate_limited"}`), op)
		if !ok || a != (AdminAnswer{Code: CodeOpenRateLimited}) {
			t.Errorf("%s: %+v %v", op, a, ok)
		}
	}
}
