package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/admin"
	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/clock"
)

const orderNext = "Another-Sentinel-Pw-71c2"

func orderFixture(t *testing.T) (*accessFixture, *fakeAdmin, session) {
	t.Helper()
	f := newAccessFixture(t, clock.System())
	a := &fakeAdmin{}
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	f.handler = NewHandler(assets, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(a))
	return f, a, f.setupViaAPI()
}

// accountPasswordIs checks which password signs in.
func accountPasswordIs(t *testing.T, f *accessFixture, password string) {
	t.Helper()
	expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/session", body: loginBody(testUser, password)}), http.StatusOK, "")
}

// blockAccountStore makes the next write of the account fail: a directory
// cannot be replaced by the file.
func blockAccountStore(t *testing.T, f *accessFixture) {
	t.Helper()
	path := filepath.Join(f.auth.stateDir, auth.AuthDirName, "account.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func change(f *accessFixture, s session) req {
	return req{method: http.MethodPost, path: "/api/v1/account/password", session: &s, body: passwordBody(testPassword, orderNext)}
}

// ADR 0014 TP6, A5: the broker is changed first. When it fails, the account is
// not touched.
func TestPasswordChangeStopsWhenTheBrokerRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"unavailable": {admin.ErrUnavailable, http.StatusServiceUnavailable, "unavailable"},
		"mismatch":    {admin.ErrVerifierMismatch, http.StatusConflict, "verifier_mismatch"},
		"limited":     {&admin.Error{Code: "rate_limited", RetryAfterS: 4}, http.StatusTooManyRequests, "rate_limited"},
		"window full": {&admin.Error{Code: "open_rate_limited"}, http.StatusTooManyRequests, "open_rate_limited"},
		"internal":    {&admin.Error{Code: "internal"}, http.StatusBadGateway, "internal"},
	} {
		t.Run(name, func(t *testing.T) {
			f, a, s := orderFixture(t)
			a.changeErr = []error{tc.err}
			rec := f.do(change(f, s))
			expect(t, rec, tc.status, tc.code)
			if tc.code == "verifier_mismatch" && !strings.Contains(rec.Body.String(), "docs/AUTH.md") {
				t.Errorf("no pointer to the recovery: %s", rec.Body)
			}
			if len(a.changes) != 1 {
				t.Fatalf("changes %q", a.changes)
			}
			accountPasswordIs(t, f, testPassword)
		})
	}
}

// When the account cannot be stored, the broker is changed back and the failure
// is reported; when that fails too, the answer names the mismatch.
func TestPasswordChangeUndoesTheBrokerWhenTheAccountFails(t *testing.T) {
	for name, tc := range map[string]struct {
		undo   error
		status int
		code   string
	}{
		"undone":     {nil, http.StatusServiceUnavailable, "account_unavailable"},
		"not undone": {errors.New("broker gone"), http.StatusConflict, "verifier_mismatch"},
	} {
		t.Run(name, func(t *testing.T) {
			f, a, s := orderFixture(t)
			a.changeErr = []error{nil, tc.undo}
			blockAccountStore(t, f)
			expect(t, f.do(change(f, s)), tc.status, tc.code)
			want := []string{testPassword + ">" + orderNext, orderNext + ">" + testPassword}
			if len(a.changes) != 2 || a.changes[0] != want[0] || a.changes[1] != want[1] {
				t.Fatalf("changes %q, want %q", a.changes, want)
			}
			accountPasswordIs(t, f, testPassword)
		})
	}
}

// TR1-FIX2: the two refusals have their own answer on both routes that hash at
// the broker, without a wait, and the audit names the reason.
func TestBrokerRefusalsHaveTheirOwnAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		err          *admin.Error
		status       int
		changeResult audit.Result
	}{
		"mismatch":    {admin.ErrVerifierMismatch, http.StatusConflict, audit.Failed},
		"window full": {&admin.Error{Code: "open_rate_limited"}, http.StatusTooManyRequests, audit.OpenRateLimited},
	} {
		t.Run(name, func(t *testing.T) {
			f, a, s := orderFixture(t)
			a.openErr, a.changeErr = tc.err, []error{tc.err}
			open := req{method: http.MethodPost, path: adminPath, session: &s, body: `{"password":"` + testPassword + `"}`}
			for _, rq := range []req{open, change(f, s)} {
				rec := f.do(rq)
				expect(t, rec, tc.status, tc.err.Code)
				if rec.Header().Get("Retry-After") != "" || strings.Contains(rec.Body.String(), "retry_after") {
					t.Errorf("%s: a wait: %s", rq.path, rec.Body)
				}
			}
			var got []string
			for _, e := range f.auditLines(t) {
				if e["action"] == string(audit.PasswordChangeFailed) {
					got = append(got, e["result"].(string))
				}
			}
			if len(got) != 1 || got[0] != string(tc.changeResult) {
				t.Errorf("audit %v, want %s", got, tc.changeResult)
			}
		})
	}
}
