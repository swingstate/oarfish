package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/files/filestest"
)

func filesAreOn(context.Context) bool { return true }

type filesFixture struct {
	t      *testing.T
	broker *filestest.Broker
	srv    *httptest.Server
	auth   *testAuth
	s      session
	log    *audit.Log
}

func newFilesFixture(t *testing.T, worker func(filestest.Call, *filestest.Conn)) *filesFixture {
	t.Helper()
	dir, err := os.MkdirTemp("", "f")
	if err != nil {
		t.Fatal(err)
	}
	b := &filestest.Broker{Dir: filepath.Join(dir, "s"), Worker: worker, Operations: []string{"files.roots", "files.list", "files.view", "files.read"}}
	a := newTestAuth(t, clock.System())
	log, err := audit.Open(a.stateDir, clock.System(), nil)
	if err != nil {
		t.Fatal(err)
	}
	src := b.Service()
	f := &filesFixture{t: t, broker: b, auth: a, s: a.completeSetup(t), log: log}
	f.srv = httptest.NewServer(NewHandler(fstest.MapFS{}, WithAuth(a.m), WithAudit(log), WithFiles(src), WithFilesActive(filesAreOn)))
	t.Cleanup(func() { f.srv.Close(); src.Close(); b.Wait(); os.RemoveAll(dir) })
	return f
}

func (f *filesFixture) do(s session, method, path, body string) *http.Response {
	f.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r, err := http.NewRequest(method, f.srv.URL+path, rd)
	if err != nil {
		f.t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
	if method == http.MethodPost {
		r.Header.Set("Origin", f.srv.URL)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(csrfHeader, s.csrf)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { res.Body.Close() })
	return res
}

func body(t *testing.T, r *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f *filesFixture) ticket(place string) string {
	f.t.Helper()
	var v struct{ Ticket string }
	if err := json.Unmarshal([]byte(body(f.t, f.do(f.s, http.MethodPost, "/api/v1/files/download", place))), &v); err != nil || v.Ticket == "" {
		f.t.Fatalf("no ticket: %v", err)
	}
	return v.Ticket
}

// entries are the lines of the audit, without the times.
func (f *filesFixture) entries() []string {
	f.t.Helper()
	f.log.Close()
	raw, _ := os.ReadFile(filepath.Join(f.auth.stateDir, audit.DirName, audit.FileName))
	if strings.Contains(string(raw), "geheim") {
		f.t.Errorf("a name is in the audit: %s", raw)
	}
	var out []string
	for _, l := range readLines(f.t, f.auth.stateDir, audit.FileName) {
		out = append(out, l["action"].(string)+" "+l["target"].(string)+" "+l["result"].(string))
	}
	return out
}

func TestFilesRoutes(t *testing.T) {
	f := newFilesFixture(t, func(c filestest.Call, w *filestest.Conn) {
		switch {
		case c.Q.Path == "zu":
			w.Refuse("files_blocked")
		case c.Op == brokerclient.FilesList:
			w.List(`{"name":"geheim.txt","kind":"file","size":3,"mtime":1}`+"\n", map[string]any{"total": 1})
		case c.Op == brokerclient.FilesView:
			w.File("text", "<script>alert(1)</script>")
		default:
			w.File("binary", "\x00\x01<html>")
		}
	})
	if got := body(t, f.do(f.s, http.MethodGet, "/api/v1/files", "")); !strings.Contains(got, `"available":true`) {
		t.Error(got)
	}
	r := f.do(f.s, http.MethodPost, "/api/v1/files/list", `{"root":"home","path":"ada","after":"","hidden":false}`)
	if got := body(t, r); r.StatusCode != 200 || !strings.Contains(got, `"schema_version":1`) || !strings.Contains(got, `"entries":[{"name":"geheim.txt"`) || !strings.Contains(got, `"more":false`) {
		t.Errorf("%d %s", r.StatusCode, got)
	}
	r = f.do(f.s, http.MethodPost, "/api/v1/files/list", `{"root":"home","path":"zu"}`)
	if got := body(t, r); r.StatusCode != http.StatusForbidden || !strings.Contains(got, `"code":"files_blocked"`) {
		t.Errorf("%d %s", r.StatusCode, got)
	}
	// Content of a file is never a document of this origin.
	r = f.do(f.s, http.MethodPost, "/api/v1/files/view", `{"root":"home","path":"ada/geheim.txt"}`)
	if got := body(t, r); got != "<script>alert(1)</script>" || r.Header.Get("Content-Type") != "text/plain; charset=utf-8" ||
		r.Header.Get("X-Content-Type-Options") != "nosniff" || r.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("%q %v", got, r.Header)
	}
	ticket := f.ticket(`{"root":"srv","path":"geheim/a \"b\";ü.html"}`)
	other := f.auth.login(t)
	if r := f.do(other, http.MethodGet, "/api/v1/files/download/"+ticket, ""); r.StatusCode != http.StatusNotFound {
		t.Errorf("another session: %d", r.StatusCode)
	}
	r = f.do(f.s, http.MethodGet, "/api/v1/files/download/"+ticket, "")
	if got := body(t, r); got != "\x00\x01<html>" || r.ContentLength != 8 || r.Header.Get("Content-Type") != "application/octet-stream" ||
		r.Header.Get("X-Content-Type-Options") != "nosniff" || r.Header.Get("Cache-Control") != "no-store" ||
		r.Header.Get("Content-Disposition") != `attachment; filename="a _b___.html"; filename*=UTF-8''a%20%22b%22%3B%C3%BC.html` {
		t.Errorf("%q %v", got, r.Header)
	}
	if r := f.do(f.s, http.MethodGet, "/api/v1/files/download/"+ticket, ""); r.StatusCode != http.StatusNotFound {
		t.Errorf("a second use: %d", r.StatusCode)
	}
	got := strings.Join(f.entries(), "\n")
	for _, want := range []string{"files_listed files/home success", "files_listed files/home files_blocked", "files_viewed files/home success", "files_downloaded files/srv success"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("audit lacks %q:\n%s", want, got)
		}
	}
}

// What a request names never reaches the audit, not as a root either.
func TestFilesUnknownRootInAudit(t *testing.T) {
	f := newFilesFixture(t, nil)
	f.broker.Answer = func(filestest.Call) brokerclient.FilesAnswer {
		return brokerclient.FilesAnswer{Code: brokerclient.CodeFilesRootUnknown}
	}
	if r := f.do(f.s, http.MethodPost, "/api/v1/files/list", `{"root":"geheim"}`); r.StatusCode != http.StatusNotFound {
		t.Error(r.StatusCode)
	}
	if got := strings.Join(f.entries(), "\n"); !strings.Contains(got, "files_listed files files_root_unknown") {
		t.Error(got)
	}
}

func TestFilesNeedASessionAndCSRF(t *testing.T) {
	f := newFilesFixture(t, nil)
	for _, p := range []string{"/api/v1/files", "/api/v1/files/roots", "/api/v1/files/download/00"} {
		if r := f.do(session{token: "none"}, http.MethodGet, p, ""); r.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: %d", p, r.StatusCode)
		}
	}
	for _, p := range []string{"/api/v1/files/list", "/api/v1/files/view", "/api/v1/files/download"} {
		if r := f.do(session{token: "none"}, http.MethodPost, p, `{"root":"home"}`); r.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: %d", p, r.StatusCode)
		}
		if r := f.do(session{token: f.s.token, csrf: "wrong"}, http.MethodPost, p, `{"root":"home"}`); r.StatusCode != http.StatusForbidden {
			t.Errorf("%s without the token of the page: %d", p, r.StatusCode)
		}
		if r := f.do(f.s, http.MethodGet, p, ""); r.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: %d", p, r.StatusCode)
		}
		if r := f.do(f.s, http.MethodPost, p, `{"root":"home","command":"x"}`); r.StatusCode != http.StatusBadRequest {
			t.Errorf("%s with an unknown member: %d", p, r.StatusCode)
		}
	}
	if n := len(f.broker.Calls()); n != 0 {
		t.Errorf("%d requests reached the broker", n)
	}
}

// A file that shrinks while it is sent ends the connection, so that the browser
// reports a failed download.
func TestFilesDownloadIsAborted(t *testing.T) {
	f := newFilesFixture(t, func(_ filestest.Call, w *filestest.Conn) {
		_ = w.JSON('H', map[string]any{"kind": "binary", "size": 200_000})
		_ = w.Frame('D', make([]byte, 60_000))
		_ = w.JSON('E', map[string]any{"code": "files_read_failed", "changed": true})
		w.Closed()
	})
	r := f.do(f.s, http.MethodGet, "/api/v1/files/download/"+f.ticket(`{"root":"home","path":"a"}`), "")
	if b, err := io.ReadAll(r.Body); err == nil {
		t.Errorf("complete with %d bytes", len(b))
	}
	if got := strings.Join(f.entries(), "\n"); !strings.Contains(got, "files_downloaded files/home files_read_failed") {
		t.Error(got)
	}
}

// When the browser goes away the worker's next write fails.
func TestFilesClientGone(t *testing.T) {
	stopped := make(chan error, 1)
	f := newFilesFixture(t, func(_ filestest.Call, w *filestest.Conn) {
		_ = w.JSON('H', map[string]any{"kind": "binary", "size": 1 << 30})
		piece := make([]byte, 64<<10)
		for i := 0; i < 16<<10; i++ {
			if err := w.Frame('D', piece); err != nil {
				stopped <- err
				return
			}
		}
		stopped <- errors.New("all was sent")
	})
	r := f.do(f.s, http.MethodGet, "/api/v1/files/download/"+f.ticket(`{"root":"home","path":"a"}`), "")
	_, _ = io.ReadFull(r.Body, make([]byte, 100_000))
	r.Body.Close()
	if err := <-stopped; err.Error() == "all was sent" {
		t.Error("the worker sent everything")
	}
	f.srv.Close()
	if got := strings.Join(f.entries(), "\n"); !strings.Contains(got, "files_downloaded files/home files_client_gone") {
		t.Error(got)
	}
}

func TestFilesWithoutABroker(t *testing.T) {
	h := signedInHandler(t, WithFilesActive(filesAreOn))
	for path, want := range map[string]int{"/api/v1/files": 200, "/api/v1/files/roots": 503, "/api/v1/files/download/00": 503} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newRequest(http.MethodGet, path, nil))
		if w.Code != want || path == "/api/v1/files" && !strings.Contains(w.Body.String(), `"available":false`) {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}
