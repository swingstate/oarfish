package files_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/files"
	"github.com/swingstate/oarfish/backend/internal/files/filestest"
)

const cid = "0123456789abcdef"

var ctx = context.Background()

func newBroker(t *testing.T, worker func(filestest.Call, *filestest.Conn)) (*filestest.Broker, *files.Service) {
	t.Helper()
	dir, err := os.MkdirTemp("", "f") // the path of a socket is short
	if err != nil {
		t.Fatal(err)
	}
	b := &filestest.Broker{Dir: filepath.Join(dir, "s"), Worker: worker}
	s := b.Service()
	t.Cleanup(func() { s.Close(); b.Wait(); os.RemoveAll(dir) })
	return b, s
}

func readAll(st *files.Stream) (string, error) {
	var out strings.Builder
	for {
		p, err := st.Next()
		if err != nil || p == nil {
			return out.String(), err
		}
		out.Write(p)
	}
}

func TestList(t *testing.T) {
	b, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) {
		c.List(`{"name":"a","kind":"directory","size":0,"mtime":5}`+"\n"+`{"name":"<b>","kind":"file","size":7,"mtime":6}`+"\n", map[string]any{"total": 3, "left_out": 1, "more": true})
	})
	q := files.Request{Root: "home", Path: "ada", After: "x", Hidden: true}
	for i := 0; i < 2; i++ { // the turn is given back
		l, ref := s.List(ctx, q, cid)
		if ref != nil || len(l.Entries) != 2 || l.Entries[1] != (files.Entry{Name: "<b>", Kind: "file", Size: 7, MTime: 6}) || l.Total != 3 || l.LeftOut != 1 || !l.More {
			t.Fatalf("%+v %+v", l, ref)
		}
	}
	if c := b.Calls(); c[0] != (filestest.Call{Op: brokerclient.FilesList, Q: q, CID: cid}) {
		t.Errorf("%+v", c)
	}
	if fi, err := os.Stat(b.Dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the folder: %v %v", fi, err)
	}
	if fi, err := os.Stat(filepath.Join(b.Dir, "stream.sock")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the socket: %v %v", fi, err)
	}
}

// What containers use comes from the broker; a worker cannot say it.
func TestListingNamesWhatIsUsed(t *testing.T) {
	b, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) {
		c.List(`{"name":"a","kind":"directory","size":0,"mtime":5}`+"\n"+`{"name":"b","kind":"directory","size":0,"mtime":5,"used":["x"]}`+"\n", map[string]any{"total": 2})
	})
	web := []string{"web"}
	for want, used := range map[string][]brokerclient.FilesUsed{
		"- -": nil, "[web] -": {{Name: "a", By: web}}, "[web] [web]": {{By: web}}, "- []": {{Name: "b", By: []string{}}},
	} {
		b.Used = used
		l, ref := s.List(ctx, files.Request{Root: "srv"}, cid)
		if ref != nil || len(l.Entries) != 2 {
			t.Fatalf("%+v %+v", l, ref)
		}
		got := []string{"-", "-"}
		for i, e := range l.Entries {
			if e.Used != nil {
				got[i] = fmt.Sprint(*e.Used)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%v: %v", used, got)
		}
	}
}

func TestListingIsNotTrusted(t *testing.T) {
	row := `{"name":"a","kind":"file","size":1,"mtime":1}` + "\n"
	for name, lines := range map[string]string{
		"a path as a name":  `{"name":"a/b","kind":"file","size":1,"mtime":1}` + "\n",
		"dots":              `{"name":"..","kind":"directory","size":0,"mtime":1}` + "\n",
		"a direction mark":  `{"name":"a\u202eb","kind":"file","size":1,"mtime":1}` + "\n",
		"an unknown kind":   `{"name":"a","kind":"device","size":0,"mtime":1}` + "\n",
		"a negative size":   `{"name":"a","kind":"file","size":-1,"mtime":1}` + "\n",
		"an unknown member": `{"name":"a","kind":"file","size":1,"mtime":1,"owner":"x"}` + "\n",
		"no line end":       strings.TrimSpace(row),
		"201 entries":       strings.Repeat(row, 201),
	} {
		_, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) { c.List(lines, map[string]any{"total": 1}) })
		if _, ref := s.List(ctx, files.Request{Root: "home"}, cid); ref == nil || ref.Code != brokerclient.CodeInternal {
			t.Errorf("%s: %+v", name, ref)
		}
	}
}

func TestViewAndRefusals(t *testing.T) {
	long := strings.Repeat("Grüße\n", 20_000)
	_, s := newBroker(t, func(call filestest.Call, c *filestest.Conn) {
		if call.Q.Path == "long" {
			c.File("text", long)
			return
		}
		c.Refuse(call.Q.Path)
	})
	st, ref := s.View(ctx, files.Request{Root: "home", Path: "long"}, cid)
	if ref != nil {
		t.Fatal(ref)
	}
	if got, err := readAll(st); err != nil || got != long || st.Size() != int64(len(long)) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
	st.Close()
	for _, code := range []string{"files_not_text", "files_too_large", "files_blocked", "files_not_found"} {
		if _, ref := s.View(ctx, files.Request{Root: "home", Path: code}, cid); ref == nil || string(ref.Code) != code {
			t.Errorf("%s: %+v", code, ref)
		}
	}
	if _, ref := s.View(ctx, files.Request{Root: "home", Path: "made_up"}, cid); ref == nil || ref.Code != brokerclient.CodeInternal {
		t.Errorf("an unknown code: %+v", ref)
	}
}

// A stream that lies about its length, or ends early, is never complete.
func TestBrokenStreams(t *testing.T) {
	for name, w := range map[string]func(*filestest.Conn){
		"ends early":     func(c *filestest.Conn) { c.Frame('D', []byte("abc")) },
		"end before all": func(c *filestest.Conn) { c.Frame('D', []byte("abc")); c.JSON('E', map[string]any{"code": "success"}) },
		"more than said": func(c *filestest.Conn) { c.Frame('D', []byte("abcdefg")) },
		"a failed read": func(c *filestest.Conn) {
			c.Frame('D', []byte("abc"))
			c.JSON('E', map[string]any{"code": "files_read_failed"})
		},
		"a frame too long": func(c *filestest.Conn) { c.Write([]byte{'D', 0, 1, 0, 1}) },
		"an unknown frame": func(c *filestest.Conn) { c.Frame('X', nil) },
		"an empty piece":   func(c *filestest.Conn) { c.Frame('D', nil) },
	} {
		_, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) {
			c.JSON('H', map[string]any{"kind": "text", "size": 6})
			w(c)
		})
		st, ref := s.View(ctx, files.Request{Root: "home", Path: "a"}, cid)
		if ref != nil {
			t.Fatalf("%s: %+v", name, ref)
		}
		if got, err := readAll(st); err == nil {
			t.Errorf("%s: complete with %q", name, got)
		}
		st.Close()
	}
}

func TestHeadersAreChecked(t *testing.T) {
	for name, h := range map[string]map[string]any{
		"too large":    {"kind": "text", "size": files.MaxView + 1},
		"negative":     {"kind": "text", "size": -1},
		"another kind": {"kind": "binary", "size": 1},
		"version":      {"kind": "text", "size": 1, "v": 2},
	} {
		_, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) { c.JSON('H', h); c.Closed() })
		if _, ref := s.View(ctx, files.Request{Root: "home", Path: "a"}, cid); ref == nil || ref.Code != brokerclient.CodeInternal {
			t.Errorf("%s: %+v", name, ref)
		}
	}
}

// F-6: root, the main process of the unit, and a request that waits.
func TestPeerCheck(t *testing.T) {
	for name, c := range map[string]struct {
		uid, pid int
		mainErr  error
		admitted bool
	}{
		"the worker":      {0, filestest.Pid, nil, true},
		"another process": {0, filestest.Pid + 1, nil, false},
		"no unit":         {0, filestest.Pid, errors.New("no unit"), false},
		"not root":        {1000, filestest.Pid, nil, false},
	} {
		dir, _ := os.MkdirTemp("", "f")
		defer os.RemoveAll(dir)
		b := &filestest.Broker{Dir: filepath.Join(dir, "s"), Worker: func(_ filestest.Call, c *filestest.Conn) { c.File("text", "x") }}
		var unit string
		s := files.New(files.Config{Broker: b, Dir: b.Dir, MainPID: func(u string) (int, error) { unit = u; return filestest.Pid, c.mainErr },
			Peer: func(net.Conn) (int, int, error) { return c.uid, c.pid, nil }})
		short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		st, ref := s.View(short, files.Request{Root: "home", Path: "a"}, cid)
		cancel()
		if (ref == nil) != c.admitted {
			t.Errorf("%s: %+v", name, ref)
		}
		if c.admitted && unit != "oarfish-op-files.service" {
			t.Errorf("unit %q", unit)
		}
		if st != nil {
			st.Close()
		}
		s.Close()
		b.Wait()
	}
}

// A connection that no request waits for is closed.
func TestUninvitedConnection(t *testing.T) {
	b, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) { c.List("", map[string]any{}) })
	if _, ref := s.List(ctx, files.Request{Root: "home"}, cid); ref != nil {
		t.Fatal(ref)
	}
	nc, err := net.Dial("unix", filepath.Join(b.Dir, "stream.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	h := `{"v":1,"correlation_id":"` + cid + `","op":"files.list","code":"success","kind":"list","size":0}`
	nc.Write(append([]byte{'H', 0, 0, 0, byte(len(h))}, h...))
	nc.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := nc.Read(make([]byte, 1)); err == nil || os.IsTimeout(err) {
		t.Errorf("the connection stays open: %v", err)
	}
}

func TestBusyIsTriedAgain(t *testing.T) {
	b, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) { c.List("", map[string]any{}) })
	var n atomic.Int32
	b.Answer = func(filestest.Call) brokerclient.FilesAnswer {
		if n.Add(1) < 3 {
			return brokerclient.FilesAnswer{Code: brokerclient.CodeBusy}
		}
		return brokerclient.FilesAnswer{}
	}
	if _, ref := s.List(ctx, files.Request{Root: "home"}, cid); ref != nil || n.Load() != 3 {
		t.Errorf("%+v after %d", ref, n.Load())
	}
	b.Answer = func(filestest.Call) brokerclient.FilesAnswer {
		return brokerclient.FilesAnswer{Code: brokerclient.CodeRateLimited, RetryAfterS: 9}
	}
	before := len(b.Calls())
	if _, ref := s.List(ctx, files.Request{Root: "home"}, cid); ref == nil || ref.RetryAfterS != 9 || len(b.Calls()) != before+1 {
		t.Errorf("%+v", ref)
	}
}

func TestRootsAndAvailable(t *testing.T) {
	b, s := newBroker(t, nil)
	if s.Available(ctx, cid) {
		t.Error("available with a broker that lacks the operations")
	}
	b.Operations = []string{"files.roots", "files.list", "files.view", "files.read"}
	if !s.Available(ctx, cid) {
		t.Error("not available")
	}
	b.Answer = func(filestest.Call) brokerclient.FilesAnswer {
		return brokerclient.FilesAnswer{Code: brokerclient.CodeSuccess, Roots: []string{"home", "srv"}}
	}
	if ids, ref := s.ListRoots(ctx, cid); ref != nil || !slices.Equal(ids, []string{"home", "srv"}) {
		t.Errorf("%v %+v", ids, ref)
	}
	b.Answer = func(filestest.Call) brokerclient.FilesAnswer {
		return brokerclient.FilesAnswer{Code: brokerclient.CodeSuccess, Roots: []string{"etc"}}
	}
	if _, ref := s.ListRoots(ctx, cid); ref == nil {
		t.Error("an unknown root was passed on")
	}
}

func TestDownloadTickets(t *testing.T) {
	_, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) { c.File("binary", "content") })
	me, other := new(int), new(int)
	q := files.Request{Root: "home", Path: "ada/pic.jpg"}
	ticket, ref := s.Prepare(ctx, me, q, cid)
	if ref != nil || len(ticket) != 32 {
		t.Fatalf("%q %+v", ticket, ref)
	}
	if _, ok := s.Claim(other, ticket); ok {
		t.Error("another session got the download")
	}
	if _, ref := s.Prepare(ctx, other, q, "00000000000000a1"); ref == nil || ref.Code != brokerclient.CodeBusy {
		t.Errorf("a second download: %+v", ref)
	}
	// Browsing goes on beside a download.
	if st, ref := s.View(ctx, q, "00000000000000a2"); ref == nil {
		st.Close()
	} else if ref.Code == brokerclient.CodeBusy {
		t.Error("a view waits for a download")
	}
	// The same session may start again; the first ticket is void then.
	second, ref := s.Prepare(ctx, me, q, "00000000000000a3")
	if ref != nil {
		t.Fatal(ref)
	}
	if _, ok := s.Claim(me, ticket); ok {
		t.Error("the ticket that was replaced still works")
	}
	st, ok := s.Claim(me, second)
	if !ok || st.Name != "pic.jpg" || st.Root != "home" || st.CID != "00000000000000a3" {
		t.Fatalf("%+v", st)
	}
	if got, err := readAll(st); err != nil || got != "content" {
		t.Errorf("%q %v", got, err)
	}
	if _, ok := s.Claim(me, second); ok {
		t.Error("a ticket works twice")
	}
	st.Close()
	if _, ref := s.Prepare(ctx, other, q, "00000000000000a4"); ref != nil {
		t.Errorf("after the end: %+v", ref)
	}
	if _, ref := s.Prepare(ctx, me, files.Request{Root: "home"}, "00000000000000a5"); ref == nil || ref.Code != brokerclient.CodeFilesPathInvalid {
		t.Errorf("a download of a root: %+v", ref)
	}
}

// The vectors are shared with the broker and the worker.
func TestNames(t *testing.T) {
	data, err := os.ReadFile("testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Roots   [][2]string `json:"roots"`
		Valid   []string    `json:"path_valid"`
		Invalid []string    `json:"path_invalid"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	for _, p := range v.Valid {
		if !files.ValidRequest(files.Request{Path: p}) {
			t.Errorf("%q refused", p)
		}
	}
	for _, p := range v.Invalid {
		if files.ValidRequest(files.Request{Path: p}) {
			t.Errorf("%q accepted", p)
		}
	}
	var ids []string
	for _, r := range v.Roots {
		ids = append(ids, r[0])
	}
	if !slices.Equal(ids, files.Roots) || !slices.Equal(ids, audit.FilesRoots) {
		t.Errorf("roots %v, %v, %v", ids, files.Roots, audit.FilesRoots)
	}
}
