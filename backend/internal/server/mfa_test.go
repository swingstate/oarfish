package server

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/clock"
)

func appCode(t *testing.T, secret string) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(time.Now().Unix()/30))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[sum[19]&15:])&0x7fffffff)%1000000)
}

// The whole way over HTTP: switch on, sign in in two steps, use a recovery
// code, switch off; no secret and no code in the audit.
func TestSecondFactorOverHTTP(t *testing.T) {
	a := newTestAuth(t, clock.System())
	s := a.completeSetup(t)
	dir := t.TempDir()
	log, err := audit.Open(dir, clock.System(), func(msg string) { t.Error(msg) })
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(fstest.MapFS{}, WithAuth(a.m), WithAudit(log))

	cookies := []*http.Cookie{{Name: cookieName, Value: s.token}}
	csrf := s.csrf
	call := func(method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		var r *http.Request
		if body == "" {
			r = newRequest(method, path, nil)
		} else {
			r = newRequest(method, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", "http://"+r.Host)
			r.Header.Set(csrfHeader, csrf)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w, out
	}
	password := `{"password":"` + testPassword + `"}`

	w, out := call(http.MethodPost, "/api/v1/account/mfa/setup", password)
	if w.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	secret := out["secret"].(string)
	if w, _ := call(http.MethodPost, "/api/v1/account/mfa/enable", `{"code":"abc"}`); w.Code != http.StatusForbidden {
		t.Errorf("wrong code: %d %s", w.Code, w.Body)
	}
	code := appCode(t, secret)
	w, out = call(http.MethodPost, "/api/v1/account/mfa/enable", `{"code":"`+code+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	recovery := out["recovery_codes"].([]any)

	// Sign in: the password alone gives no session.
	cookies, csrf = nil, ""
	login := `{"username":"` + testUser + `","password":"` + testPassword + `"}`
	w, out = call(http.MethodPost, "/api/v1/session", login)
	if w.Code != http.StatusOK || out["state"] != "mfa_required" || out["csrf_token"] != nil {
		t.Fatalf("password step: %d %s", w.Code, w.Body)
	}
	got := w.Result().Cookies()
	if len(got) != 1 || got[0].Name != challengeCookie || !got[0].HttpOnly || got[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookies %v", got)
	}
	// The challenge is not a session.
	cookies = []*http.Cookie{{Name: cookieName, Value: got[0].Value}, got[0]}
	if w, _ := call(http.MethodGet, "/api/v1/account", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("challenge as session: %d", w.Code)
	}
	cookies = got
	w, out = call(http.MethodPost, "/api/v1/session/mfa", `{"code":"`+recovery[0].(string)+`"}`)
	if w.Code != http.StatusOK || out["state"] != "authenticated" {
		t.Fatalf("code step: %d %s", w.Code, w.Body)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName {
			cookies = []*http.Cookie{c}
		}
	}
	csrf = out["csrf_token"].(string)

	w, out = call(http.MethodGet, "/api/v1/account/mfa", "")
	if out["enabled"] != true || out["recovery_codes_left"] != float64(9) || out["recovery_codes"] != nil {
		t.Errorf("status %s", w.Body)
	}
	// Trust this browser: the next sign-in needs the password alone.
	cookies, csrf = nil, ""
	w, _ = call(http.MethodPost, "/api/v1/session", login)
	cookies = w.Result().Cookies()
	w, out = call(http.MethodPost, "/api/v1/session/mfa", `{"code":"`+recovery[2].(string)+`","trust":true}`)
	var trusted *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == trustCookie {
			trusted = c
		}
	}
	if trusted == nil || !trusted.HttpOnly || trusted.MaxAge != 30*24*3600 || trusted.SameSite != http.SameSiteStrictMode {
		t.Fatalf("trust cookie %v %s", trusted, w.Body)
	}
	cookies = []*http.Cookie{trusted}
	w, out = call(http.MethodPost, "/api/v1/session", login)
	if out["state"] != "authenticated" {
		t.Fatalf("trusted sign-in: %s", w.Body)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName {
			cookies = []*http.Cookie{c, trusted}
		}
	}
	csrf = out["csrf_token"].(string)
	w, out = call(http.MethodGet, "/api/v1/account/mfa", "")
	list := out["trusted_browsers"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["current"] != true {
		t.Fatalf("list %s", w.Body)
	}
	w, out = call(http.MethodPost, "/api/v1/account/mfa/trusted", `{"all":true}`)
	if w.Code != http.StatusOK || len(out["trusted_browsers"].([]any)) != 0 {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}

	w, out = call(http.MethodPost, "/api/v1/account/mfa/disable", `{"password":"`+testPassword+`","code":"`+recovery[1].(string)+`"}`)
	if w.Code != http.StatusOK || out["enabled"] != false {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}

	log.Close()
	var text strings.Builder
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			text.Write(b)
		}
		return nil
	})
	for _, want := range []string{"mfa_enabled", "mfa_disabled", "mfa_recovery_code_used", "mfa_failed", "login_succeeded"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("no %s in the audit", want)
		}
	}
	for _, secretText := range []string{secret, code, recovery[0].(string), testPassword} {
		if strings.Contains(text.String(), secretText) {
			t.Errorf("the audit holds %q", secretText)
		}
	}
}

func TestCodeStepWithoutChallenge(t *testing.T) {
	a := newTestAuth(t, clock.System())
	a.completeSetup(t)
	h := NewHandler(fstest.MapFS{}, WithAuth(a.m))
	r := newRequest(http.MethodPost, "/api/v1/session/mfa", strings.NewReader(`{"code":"123456"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://"+r.Host)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "mfa_expired") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
