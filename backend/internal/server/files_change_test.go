package server

import (
	"encoding/json"
	"io"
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
	b := &filestest.Broker{Dir: filepath.Join(dir, "s"), Worker: worker, Operations: []string{"files.roots", "files.list", "files.view", "files.read", "files.mkdir", "files.upload", "files.save"}}
	a := newTestAuth(t, clock.System())
	log, err := audit.Open(a.stateDir, clock.System(), nil)
	if err != nil {
		t.Fatal(err)
	}
	src := b.Service()
	f := &filesFixture{t: t, broker: b, auth: a, s: a.completeSetup(t), log: log}
	f.srv = httptest.NewServer(NewHandler(fstest.MapFS{}, WithAuth(a.m), WithAudit(log), WithFiles(src), WithFilesActive(filesAreOn), WithAdmin(admin), WithFilesTrash(func() int { return 7 })))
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
	// The record has the root and no name. It is written when the change has
	// ended, which can be after the page has read that: flush and look, and close
	// the log (entries) only once it is there.
	deadline = time.Now().Add(10 * time.Second)
	for {
		f.log.Flush()
		raw, _ := os.ReadFile(filepath.Join(f.auth.stateDir, audit.DirName, audit.FileName))
		if strings.Contains(string(raw), "files_created") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("audit: %v", f.entries())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(strings.Join(f.entries(), "\n"), "files_created files/home success") {
		t.Fatalf("audit: %v", f.entries())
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

// put sends the content of an upload the way the page does.
func (f *filesFixture) put(ticket, content, token string) *http.Response {
	f.t.Helper()
	r, err := http.NewRequest(http.MethodPut, f.srv.URL+"/api/v1/files/upload/"+ticket, strings.NewReader(content))
	if err != nil {
		f.t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: cookieName, Value: f.s.token})
	r.Header.Set("Origin", f.srv.URL)
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set(csrfHeader, token)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestUploadHasATicketThatWorksOnce(t *testing.T) {
	got := make(chan string, 1)
	f := newChangeFixture(t, &fakeAdmin{}, func(_ filestest.Call, c *filestest.Conn) {
		_ = c.JSON('H', nil)
		b, _ := io.ReadAll(c)
		got <- string(b)
		_ = c.JSON('E', map[string]any{"code": "success", "entries": 1, "bytes": len(b)})
	})
	r := f.do(f.s, http.MethodPost, "/api/v1/files/upload", `{"root":"home","path":"u","name":"a.txt","size":5,"replace":false}`)
	var ticket struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal([]byte(body(t, r)), &ticket); err != nil || len(ticket.Ticket) != 32 {
		t.Fatalf("status %d", r.StatusCode)
	}
	if r := f.put(ticket.Ticket, "hello", "wrong"); r.StatusCode != http.StatusForbidden {
		t.Fatalf("without the token: %d", r.StatusCode)
	}
	r = f.put(ticket.Ticket, "hello", f.s.csrf)
	if s := body(t, r); r.StatusCode != http.StatusOK || !strings.Contains(s, `"code":"success"`) {
		t.Fatalf("%d %s", r.StatusCode, s)
	}
	if c := <-got; c != "hello" {
		t.Fatalf("content %q", c)
	}
	if r := f.put(ticket.Ticket, "hello", f.s.csrf); r.StatusCode != http.StatusNotFound {
		t.Errorf("a used ticket: %d", r.StatusCode)
	}
}

func TestUploadNeedsTheAdministrationModeAndALimit(t *testing.T) {
	f := newChangeFixture(t, &fakeAdmin{closed: true}, nil)
	if r := f.do(f.s, http.MethodPost, "/api/v1/files/upload", `{"root":"home","path":"u","name":"a","size":1}`); r.StatusCode != http.StatusForbidden {
		t.Errorf("closed: %d", r.StatusCode)
	}
	f = newChangeFixture(t, &fakeAdmin{}, nil)
	if r := f.do(f.s, http.MethodPost, "/api/v1/files/upload", `{"root":"home","path":"u","name":"a","size":1073741825}`); r.StatusCode == http.StatusOK {
		t.Error("too large")
	}
	if len(f.broker.Writes()) != 0 {
		t.Error("a write reached the broker")
	}
}

func TestTheTrashSettingNeedsTheAdministrationMode(t *testing.T) {
	f := newChangeFixture(t, &fakeAdmin{closed: true}, nil)
	if s := body(t, f.do(f.s, http.MethodGet, "/api/v1/files/settings", "")); !strings.Contains(s, `"trash_percent":7`) {
		t.Fatalf("%s", s)
	}
	if r := f.do(f.s, http.MethodPost, "/api/v1/files/settings", `{"trash_percent":0}`); r.StatusCode != http.StatusForbidden {
		t.Errorf("closed: %d", r.StatusCode)
	}
	if r := f.do(f.s, http.MethodPost, "/api/v1/files/settings", `{"trash_percent":21}`); r.StatusCode != http.StatusBadRequest {
		t.Errorf("out of range: %d", r.StatusCode)
	}
}

func TestSavingAnOpenedTextIsItsOwnOperation(t *testing.T) {
	ops := make(chan string, 1)
	f := newChangeFixture(t, &fakeAdmin{}, func(call filestest.Call, c *filestest.Conn) {
		ops <- string(call.Op)
		_ = c.JSON('H', nil)
		b, _ := io.ReadAll(c)
		_ = c.JSON('E', map[string]any{"code": "success", "entries": 1, "bytes": len(b)})
	})
	r := f.do(f.s, http.MethodPost, "/api/v1/files/upload", `{"root":"home","path":"u","name":"a","size":2,"base_size":1,"base_mtime":7}`)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", r.StatusCode, body(t, r))
	}
	if op := <-ops; op != "files.save" {
		t.Errorf("op %s", op)
	}
}
