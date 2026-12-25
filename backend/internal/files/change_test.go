package files_test

import (
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/files"
	"github.com/swingstate/oarfish/backend/internal/files/filestest"
)

const grant = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func waitEnded(t *testing.T, c *files.Change) files.ChangeState {
	t.Helper()
	select {
	case <-c.Ended():
	case <-time.After(5 * time.Second):
		t.Fatal("the change did not end")
	}
	return c.State()
}

func TestChangeRunsReportsProgressAndEnds(t *testing.T) {
	b, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) {
		_ = c.JSON('H', nil)
		_ = c.JSON('P', map[string]any{"done": 1, "total": 3, "bytes": 10})
		_ = c.JSON('E', map[string]any{"code": "success", "entries": 3, "skipped": 1, "bytes": 30, "trashed": true})
		c.Closed()
	})
	q := files.ChangeRequest{Root: "home", Path: "u", Names: []string{"a"}, Expect: 3}
	c, ref := s.BeginChange(ctx, "owner", brokerclient.FilesDelete, q, grant, cid)
	if ref != nil {
		t.Fatalf("%+v", ref)
	}
	st := waitEnded(t, c)
	if st.State != files.StateDone || st.Code != "success" || st.Entries != 3 || st.Skipped != 1 || st.Bytes != 30 || !st.Trashed || st.ID != cid {
		t.Fatalf("%+v", st)
	}
	if w := b.Writes(); len(w) != 1 || w[0].Grant != grant || w[0].Op != brokerclient.FilesDelete || w[0].Q.Expect != 3 {
		t.Fatalf("%+v", w)
	}
	if _, ok := s.CurrentChange("owner", cid); !ok {
		t.Error("the owner cannot ask for its change")
	}
	if _, ok := s.CurrentChange("other", cid); ok {
		t.Error("another session can ask for the change")
	}
	// The place is free again.
	b2, s2 := b, s
	_ = b2
	if _, ref := s2.BeginChange(ctx, "owner", brokerclient.FilesMkdir, files.ChangeRequest{Root: "home", Name: "x"}, grant, "fedcba9876543210"); ref != nil {
		t.Fatalf("second change: %+v", ref)
	}
}

func TestChangeRefusalOfTheWorkerAtTheEnd(t *testing.T) {
	_, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) {
		_ = c.JSON('H', nil)
		_ = c.JSON('E', map[string]any{"code": "files_exists"})
		c.Closed()
	})
	c, ref := s.BeginChange(ctx, "o", brokerclient.FilesMkdir, files.ChangeRequest{Root: "home", Path: "u", Name: "x"}, grant, cid)
	if ref != nil {
		t.Fatalf("%+v", ref)
	}
	if st := waitEnded(t, c); st.Code != "files_exists" {
		t.Fatalf("%+v", st)
	}
}

func TestChangeAnUnknownCodeIsAFailure(t *testing.T) {
	_, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) {
		_ = c.JSON('H', nil)
		_ = c.JSON('E', map[string]any{"code": "<script>"})
		c.Closed()
	})
	c, _ := s.BeginChange(ctx, "o", brokerclient.FilesMkdir, files.ChangeRequest{Root: "home", Path: "u", Name: "x"}, grant, cid)
	if st := waitEnded(t, c); st.Code != "files_write_failed" {
		t.Fatalf("%+v", st)
	}
}

func TestChangeBrokerRefusalsAndFormAreAnswered(t *testing.T) {
	b, s := newBroker(t, nil)
	b.Answer = func(filestest.Call) brokerclient.FilesAnswer {
		return brokerclient.FilesAnswer{Code: brokerclient.CodeAdminRequired}
	}
	if _, ref := s.BeginChange(ctx, "o", brokerclient.FilesMkdir, files.ChangeRequest{Root: "home", Name: "x"}, grant, cid); ref == nil || ref.Code != brokerclient.CodeAdminRequired {
		t.Fatalf("%+v", ref)
	}
	if _, ref := s.BeginChange(ctx, "o", brokerclient.FilesMkdir, files.ChangeRequest{Root: "home", Path: "../x", Name: "x"}, grant, cid); ref == nil || ref.Code != brokerclient.CodeBadRequest {
		t.Fatalf("a bad path: %+v", ref)
	}
	if _, ref := s.BeginChange(ctx, "o", "files.format", files.ChangeRequest{Root: "home"}, grant, cid); ref == nil {
		t.Fatal("an unknown operation was started")
	}
}

func TestChangeOneAtATimeAndCancel(t *testing.T) {
	release := make(chan struct{})
	_, s := newBroker(t, func(_ filestest.Call, c *filestest.Conn) {
		_ = c.JSON('H', nil)
		_ = c.JSON('P', map[string]any{"done": 1, "total": 9, "bytes": 1})
		select {
		case <-release:
		}
		c.Closed()
	})
	defer close(release)
	c, ref := s.BeginChange(ctx, "o", brokerclient.FilesCopy, files.ChangeRequest{Root: "home", Path: "u", Names: []string{"a"}, DestRoot: "srv"}, grant, cid)
	if ref != nil {
		t.Fatalf("%+v", ref)
	}
	if _, ref := s.BeginChange(ctx, "o", brokerclient.FilesMkdir, files.ChangeRequest{Root: "home", Name: "x"}, grant, "fedcba9876543210"); ref == nil || ref.Code != brokerclient.CodeBusy {
		t.Fatalf("a second change: %+v", ref)
	}
	if s.CancelChange("other", cid) {
		t.Fatal("another session cancelled it")
	}
	if !s.CancelChange("o", cid) {
		t.Fatal("not cancelled")
	}
	if st := waitEnded(t, c); st.Code != "files_cancelled" || !c.Cancelled() {
		t.Fatalf("%+v", st)
	}
}

// Switching the plugin Files off ends a change as cancelled, and with it a
// download that waits for its ticket and one that is being read.
func TestStopAll(t *testing.T) {
	_, s := newBroker(t, func(q filestest.Call, c *filestest.Conn) {
		kinds := map[brokerclient.FilesOp]string{brokerclient.FilesView: "text", brokerclient.FilesRead: "binary"}
		if k := kinds[q.Op]; k != "" {
			_ = c.JSON('H', map[string]any{"size": 5, "kind": k})
		} else {
			_ = c.JSON('H', nil)
		}
		c.Closed()
	})
	c, ref := s.BeginChange(ctx, "o", brokerclient.FilesCopy, files.ChangeRequest{Root: "home", Path: "u", Names: []string{"a"}, DestRoot: "srv"}, grant, cid)
	if ref != nil {
		t.Fatalf("%+v", ref)
	}
	q := files.Request{Root: "home", Path: "a"}
	ticket, ref := s.Prepare(ctx, "o", q, "00000000000000a1")
	if ref != nil {
		t.Fatalf("%+v", ref)
	}
	view, ref := s.View(ctx, q, "00000000000000a2")
	if ref != nil {
		t.Fatalf("%+v", ref)
	}
	started := time.Now()
	s.StopAll(ctx)
	if st := waitEnded(t, c); st.Code != "files_cancelled" {
		t.Errorf("%+v", st)
	}
	if _, ok := s.Claim("o", ticket); ok {
		t.Error("the download that waited can still be fetched")
	}
	if _, err := view.Next(); err == nil {
		t.Error("the view goes on")
	}
	if time.Since(started) > 2*time.Second {
		t.Error("it waited although everything had ended")
	}
	// With nothing running it does nothing, and Files works again afterwards.
	s.StopAll(ctx)
	st, ref := s.View(ctx, q, "00000000000000a3")
	if ref != nil {
		t.Fatalf("after the stop: %+v", ref)
	}
	st.Close()
}
