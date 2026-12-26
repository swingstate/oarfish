package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestAuthorityDownload(t *testing.T) {
	var der []byte
	h := NewHandler(fstest.MapFS{"index.html": {Data: []byte("<html></html>")}}, WithAuthority(func() []byte { return der }))
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost:8484/ca.crt", nil))
		return rec
	}
	if rec := get(); rec.Code != http.StatusNotFound {
		t.Fatalf("off: %d", rec.Code)
	}
	der = []byte{0x30, 0x00}
	rec := get()
	if rec.Code != http.StatusOK || rec.Body.String() != string(der) || rec.Header().Get("Content-Type") != "application/x-x509-ca-cert" {
		t.Fatalf("on: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestSwitchingTheAuthority(t *testing.T) {
	f := newSettingsFixture(t)
	s := f.loopbackSession()
	body := `{"op":"set_own_ca","own_ca":"on"}`
	// The certificate belongs to the LAN listeners.
	expect(t, f.send(s, false, http.MethodPost, settingsPath, body), http.StatusConflict, "lan_off")
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_lan","lan":"on"}`), http.StatusOK, "")
	expect(t, f.send(s, false, http.MethodPost, settingsPath, body), http.StatusConflict, "change_pending")
	expect(t, f.send(s, false, http.MethodPost, settingsPath+"/confirm", `{}`), http.StatusOK, "")
	f.admin.closed = true
	expect(t, f.send(s, false, http.MethodPost, settingsPath, body), http.StatusForbidden, "admin_required")
	f.admin.closed = false
	expect(t, f.send(s, false, http.MethodPost, settingsPath, `{"op":"set_own_ca","own_ca":"yes"}`), http.StatusBadRequest, "invalid_request")
	expect(t, f.send(s, false, http.MethodPost, settingsPath, body), http.StatusOK, "")
	if got := f.net.calls[len(f.net.calls)-1]; got != "ownca" {
		t.Fatalf("network calls = %v", f.net.calls)
	}
}
