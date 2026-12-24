package server

import (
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
	"github.com/swingstate/oarfish/backend/internal/files/filestest"
)

func newChangeFixture(t *testing.T, admin *fakeAdmin, worker func(filestest.Call, *filestest.Conn)) *filesFixture {
	t.Helper()
	dir, err := os.MkdirTemp("", "f")
	if err != nil {
		t.Fatal(err)
	}
	b := &filestest.Broker{Dir: filepath.Join(dir, "s"), Worker: worker, Operations: []string{"files.roots", "files.list", "files.view", "files.read", "files.mkdir"}}
	a := newTestAuth(t, clock.System())
	log, err := audit.Open(a.stateDir, clock.System(), nil)
	if err != nil {
		t.Fatal(err)
	}
	src := b.Service()
	f := &filesFixture{t: t, broker: b, auth: a, s: a.completeSetup(t), log: log}
	f.srv = httptest.NewServer(NewHandler(fstest.MapFS{}, WithAuth(a.m), WithAudit(log), WithFiles(src), WithAdmin(admin), WithFilesTrash(func() int { return 7 })))
	t.Cleanup(func() { f.srv.Close(); src.Close(); b.Wait(); os.RemoveAll(dir) })
	return f
}

func TestChangeNeedsTheAdministrationMode(t *testing.T) {
	f := newChangeFixture(t, &fakeAdmin{closed: true}, nil)
	r := f.do(f.s, http.MethodPost, "/api/v1/files/change", `{"op":"mkdir","root":"home","path":"u","name":"x"}`)
	if r.StatusCode != http.StatusForbidden || !strings.Contains(body(t, r), "admin_required") {
		t.Fatalf("status %d", r.StatusCode)
	}
	if len(f.broker.Writes()) != 0 {
		t.Fatal("a write reached the broker")
	}
}

func TestChangeRunsAndIsFollowed(t *testing.T) {
	f := newChangeFixture(t, &fakeAdmin{}, func(_ filestest.Call, c *filestest.Conn) {
		_ = c.JSON('H', nil)
		_ = c.JSON('E', map[string]any{"code": "success", "entries": 1})
		c.Closed()
	})
	r := f.do(f.s, http.MethodPost, "/api/v1/files/change", `{"op":"mkdir","root":"home","path":"u","name":"x"}`)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("status %d %s", r.StatusCode, body(t, r))
	}
	got := body(t, r)
	if !strings.Contains(got, `"state":"running"`) && !strings.Contains(got, `"state":"done"`) {
		t.Fatalf("%s", got)
	}
	cid := correlationFrom(t, got)
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := body(t, f.do(f.s, http.MethodGet, "/api/v1/files/change?id="+cid, ""))
		if strings.Contains(st, `"state":"done"`) && strings.Contains(st, `"code":"success"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not done: %s", st)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if w := f.broker.Writes(); len(w) != 1 || w[0].Q.Name != "x" || len(w[0].Grant) != 64 {
		t.Fatalf("%+v", w)
	}
	// The record has the root and no name.
	deadline = time.Now().Add(3 * time.Second)
	for !strings.Contains(strings.Join(f.entries(), "\n"), "files_created files/home success") {
		if time.Now().After(deadline) {
			t.Fatalf("audit: %v", f.entries())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.Contains(strings.Join(f.entries(), "\n"), "\"x\"") {
		t.Error("a name is in the record")
	}
	if r := f.do(f.s, http.MethodGet, "/api/v1/files/change?id=ffffffffffffffff", ""); r.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown change: %d", r.StatusCode)
	}
}

func TestChangeRefusesAnUnknownOperationAndAnUnknownField(t *testing.T) {
	f := newChangeFixture(t, &fakeAdmin{}, nil)
	for _, b := range []string{`{"op":"format","root":"home"}`, `{"op":"mkdir","root":"home","path":"u","name":"x","grant":"x"}`} {
		if r := f.do(f.s, http.MethodPost, "/api/v1/files/change", b); r.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d", b, r.StatusCode)
		}
	}
}

func correlationFrom(t *testing.T, s string) string {
	t.Helper()
	const key = `"id":"`
	i := strings.Index(s, key)
	if i < 0 {
		t.Fatalf("no id in %s", s)
	}
	rest := s[i+len(key):]
	return rest[:strings.IndexByte(rest, '"')]
}
