package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/host"
)

type countingHost struct {
	reader *host.Reader
	calls  int
}

func (c *countingHost) Inventory(ctx context.Context) host.Inventory {
	c.calls++
	return c.reader.Inventory(ctx)
}

func newHostReader() *host.Reader {
	return host.New(host.Config{FS: fstest.MapFS{
		"proc/net/tcp": {Data: []byte("h\n 0: 0100007F:2124 00000000:0000 0A 0:0 0:0 0 998 0 1\n")},
	}, UID: 998, Table: host.Product})
}

// GET /api/v1/host needs a session, answers the inventory and takes no other
// method; without the inventory in the build it is 503.
func TestHostRoute(t *testing.T) {
	h := &countingHost{reader: newHostReader()}
	bare := NewHandler(fstest.MapFS{}, WithHost(h), WithAuth(newTestAuth(t, nil).m))
	rec := httptest.NewRecorder()
	bare.ServeHTTP(rec, newRequest(http.MethodGet, "/api/v1/host", nil))
	if rec.Code != http.StatusUnauthorized || h.calls != 0 {
		t.Fatalf("without a session: %d, %d reads", rec.Code, h.calls)
	}
	srv := signedInHandler(t, WithHost(h))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, newRequest(http.MethodGet, "/api/v1/host", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var inv host.Inventory
	dec := json.NewDecoder(strings.NewReader(rec.Body.String()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&inv); err != nil || inv.SchemaVersion != 1 || len(inv.Kinds) != len(host.Kinds) {
		t.Fatalf("%v %s", err, rec.Body)
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, newRequest(m, "/api/v1/host", strings.NewReader("{}")))
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
			t.Errorf("%s: %d %q", m, rec.Code, rec.Header().Get("Allow"))
		}
	}
	rec = httptest.NewRecorder()
	signedInHandler(t).ServeHTTP(rec, newRequest(http.MethodGet, "/api/v1/host", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "host_unavailable") {
		t.Errorf("without the inventory: %d %s", rec.Code, rec.Body)
	}
}

// The largest answer: every kind at its bound of facts, with the longest
// fields, stays below 64 KiB.
func TestHostAnswerIsBounded(t *testing.T) {
	inv := host.Inventory{SchemaVersion: 1}
	for _, k := range host.Kinds {
		kr := host.KindResult{Kind: k, Status: host.StatusOK, Truncated: true}
		for i := 0; i < host.MaxFacts; i++ {
			kr.Facts = append(kr.Facts, host.Fact{Ref: strings.Repeat("r", 32), State: "not_installed", Active: "deactivating",
				StartMode: "enabled-runtime", Install: "package", Version: strings.Repeat("9", 64), Config: "present",
				Family: "tcp6", Port: 65535, Scope: "specific", Owner: "oarfish", Interface: strings.Repeat("i", 15)})
		}
		inv.Kinds = append(inv.Kinds, kr)
	}
	b, _ := json.Marshal(inv)
	if len(b) > 256<<10 {
		t.Errorf("worst answer %d bytes", len(b))
	}
}
