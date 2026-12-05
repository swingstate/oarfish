package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/clock/clocktest"
	"github.com/swingstate/oarfish/backend/internal/version"
)

func TestAbout(t *testing.T) {
	c := clocktest.New()
	a := newTestAuth(t, c)
	assets := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Oarfish</title>")}}
	f := &laneFixture{t: t, clock: c, auth: a}
	f.base = NewHandler(assets, WithAuth(a.m), WithAbout(AboutConfig{
		Architecture: "arm64", BoardProfile: "generic", ReleaseKeys: func() []string { return []string{"0123456789ABCDEF"} },
	}))
	f.setup()
	expect(t, f.do(lr{h: f.base, method: http.MethodGet, path: "/api/v1/about"}), http.StatusUnauthorized, "unauthenticated")
	rec := f.do(lr{h: f.base, method: http.MethodPost, path: "/api/v1/session", body: loginBody(testUser, testPassword)})
	cookie := cookieNamed(rec, cookieName)
	if cookie == nil {
		t.Fatalf("no session: %d %s", rec.Code, rec.Body)
	}
	rec = f.do(lr{h: f.base, method: http.MethodGet, path: "/api/v1/about", cookies: []*http.Cookie{cookie}})
	var v aboutView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if v.SchemaVersion != 1 || v.Version != version.Version || v.Commit != version.Commit || v.Architecture != "arm64" ||
		v.BoardProfile != "generic" || v.Plugins == nil || len(v.Plugins) != 0 || !slices.Equal(v.ReleaseKeys, []string{"0123456789ABCDEF"}) {
		t.Errorf("%+v", v)
	}
}
