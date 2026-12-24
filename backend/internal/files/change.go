package files

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// The writing side (ADR 0017 A3; F3). One change runs at a time on the
// hardware. It is started by the page, runs on after the request is answered,
// and is followed by asking for its state; the stream of its worker carries
// the progress and the end. A change that is cancelled, or whose follower is
// gone, ends because the service closes the stream: the worker's next look at
// its socket shows that, and it stops (ADR 0017 F-6).

// ChangeRequest names what a write does.
type ChangeRequest = brokerclient.FilesChange

// The states of a change.
const (
	StateRunning = "running"
	StateDone    = "done"
)

// ChangeState is what the page is told of a change.
type ChangeState struct {
	ID      string `json:"id"`
	Op      string `json:"op"`
	State   string `json:"state"`
	Code    string `json:"code,omitempty"` // when done: success, or the refusal
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Bytes   int64  `json:"bytes"`
	Entries int    `json:"entries"`
	Skipped int    `json:"skipped"`
	Trashed bool   `json:"trashed"`
	// Elsewhere: restore, what did not get its old place or name.
	Elsewhere int `json:"elsewhere,omitempty"`
	// Name is the name that is taken, with files_exists.
	Name string `json:"name,omitempty"`
	// Items is the trash list.
	Items []TrashItem `json:"items,omitempty"`
}

// TrashItem is one item of a trash.
type TrashItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Dir     string `json:"dir"`
	Time    int64  `json:"time"`
	Bytes   int64  `json:"bytes"`
	Entries int    `json:"entries"`
}

// maxTrashItems is the most a trash list holds.
const maxTrashItems = 200

// Change is one running or finished write.
type Change struct {
	mu     sync.Mutex
	st     ChangeState
	root   string
	conn   *Stream
	ended  chan struct{}
	owner  any
	cancel bool
}

// State is a copy of the state.
func (c *Change) State() ChangeState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st
}

// Root is the root of the change, for the audit.
func (c *Change) Root() string { return c.root }

// Ended is closed when the change is done.
func (c *Change) Ended() <-chan struct{} { return c.ended }

// Cancelled says that the page asked for the end.
func (c *Change) Cancelled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cancel
}

// BeginChange starts a write. The grant is the one of the administration mode.
// A refusal is the broker's, or the worker's in its header; once it returns
// without one, the change runs and ends by itself.
func (s *Service) BeginChange(ctx context.Context, owner any, op brokerclient.FilesOp, q ChangeRequest, grant, cid string) (*Change, *Refusal) {
	if !validOp(op) || !ValidChange(q) {
		return nil, refuse(brokerclient.CodeBadRequest)
	}
	if !take(ctx, s.write, 0) {
		return nil, refuse(brokerclient.CodeBusy)
	}
	st, ref := s.startWith(ctx, op, unitWrite, cid, func() brokerclient.FilesAnswer {
		return s.askWrite(ctx, op, q, grant, cid)
	})
	if ref != nil {
		<-s.write
		return nil, ref
	}
	c := &Change{st: ChangeState{ID: cid, Op: string(op), State: StateRunning}, root: q.Root, conn: st, ended: make(chan struct{}), owner: owner}
	s.mu.Lock()
	s.change = c
	s.mu.Unlock()
	go s.follow(c)
	return c, nil
}

func validOp(op brokerclient.FilesOp) bool {
	return slices.Contains([]brokerclient.FilesOp{brokerclient.FilesMkdir, brokerclient.FilesRename, brokerclient.FilesMove,
		brokerclient.FilesCopy, brokerclient.FilesDelete, brokerclient.FilesCount,
		brokerclient.FilesTrashList, brokerclient.FilesRestore, brokerclient.FilesTrashEmpty, brokerclient.FilesUpload,
		brokerclient.FilesSave, brokerclient.FilesSymlink, brokerclient.FilesChmod, brokerclient.FilesPack, brokerclient.FilesUnpack}, op)
}

// ValidChange is the form of a write; the root side checks it again.
func ValidChange(q ChangeRequest) bool {
	return validPath(q.Path) && validPath(q.DestPath) && len(q.Names) <= brokerclient.MaxChangeNames &&
		!slices.ContainsFunc(q.Names, func(n string) bool { return !validElement(n) }) &&
		(q.Name == "" || validElement(q.Name)) && (q.NewName == "" || validElement(q.NewName))
}

// askWrite sends the write. busy is tried again for a moment, as for a read: a
// broker that answers busy has started nothing.
func (s *Service) askWrite(ctx context.Context, op brokerclient.FilesOp, q ChangeRequest, grant, cid string) brokerclient.FilesAnswer {
	for i := 0; ; i++ {
		a := s.cfg.Writer.FilesWrite(ctx, op, q, grant, cid)
		if a.Code != brokerclient.CodeBusy || i == busyTries {
			return a
		}
		select {
		case <-ctx.Done():
			return a
		case <-time.After(s.cfg.BusyPause):
		}
	}
}

// follow reads the frames of the worker until its end and keeps the state.
func (s *Service) follow(c *Change) {
	defer func() {
		c.conn.Close()
		<-s.write
		close(c.ended)
	}()
	finish := func(code string, e end) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.st.State, c.st.Code = StateDone, code
		c.st.Entries, c.st.Skipped, c.st.Bytes, c.st.Trashed = e.Entries, e.Skipped, e.Bytes, e.Trashed
		c.st.Elsewhere, c.st.Name = e.Elsewhere, e.Name
	}
	buf := make([]byte, maxPiece)
	for {
		_ = c.conn.conn.SetReadDeadline(time.Now().Add(changeFrameWait))
		kind, body, err := readFrame(c.conn.conn, buf)
		if err != nil {
			code := string(brokerclient.CodeFilesWriteFailed)
			if c.Cancelled() {
				code = string(brokerclient.CodeFilesCancelled)
			}
			finish(code, end{})
			return
		}
		switch kind {
		case frameProgress:
			var p struct {
				Done  int   `json:"done"`
				Total int   `json:"total"`
				Bytes int64 `json:"bytes"`
			}
			if json.Unmarshal(body, &p) != nil || p.Done < 0 || p.Total < 0 || p.Bytes < 0 {
				finish(string(brokerclient.CodeFilesWriteFailed), end{})
				return
			}
			c.mu.Lock()
			c.st.Done, c.st.Total, c.st.Bytes = p.Done, p.Total, p.Bytes
			c.mu.Unlock()
		case frameData:
			var items []TrashItem
			c.mu.Lock()
			if c.st.Op != string(brokerclient.FilesTrashList) || json.Unmarshal(body, &items) != nil || len(c.st.Items)+len(items) > maxTrashItems {
				c.mu.Unlock()
				finish(string(brokerclient.CodeFilesWriteFailed), end{})
				return
			}
			c.st.Items = append(c.st.Items, items...)
			c.mu.Unlock()
		case frameEnd:
			var e end
			if json.Unmarshal(body, &e) != nil || e.Entries < 0 || e.Skipped < 0 || e.Bytes < 0 {
				finish(string(brokerclient.CodeFilesWriteFailed), end{})
				return
			}
			code := e.Code
			if code != string(brokerclient.CodeSuccess) && !writeRefusal(brokerclient.Code(code)) {
				code = string(brokerclient.CodeFilesWriteFailed)
			}
			finish(code, e)
			return
		default:
			finish(string(brokerclient.CodeFilesWriteFailed), end{})
			return
		}
	}
}

// changeFrameWait: a copy of a large file may be silent between two progress
// frames, which come at least every 64 MiB and at most every quarter second.
const changeFrameWait = 5 * time.Minute

func writeRefusal(c brokerclient.Code) bool {
	return slices.Contains([]brokerclient.Code{brokerclient.CodeFilesRootUnknown, brokerclient.CodeFilesRootMissing, brokerclient.CodeFilesPathInvalid,
		brokerclient.CodeFilesBlocked, brokerclient.CodeFilesNotFound, brokerclient.CodeFilesNotADirectory, brokerclient.CodeFilesWriteNotAllowed,
		brokerclient.CodeFilesExists, brokerclient.CodeFilesIsDirectory, brokerclient.CodeFilesOwnerDiffers, brokerclient.CodeFilesIsMount,
		brokerclient.CodeFilesInvalidTarget, brokerclient.CodeFilesTooMany, brokerclient.CodeFilesChanged, brokerclient.CodeFilesNoSpace,
		brokerclient.CodeFilesNeedsPermanent, brokerclient.CodeFilesWouldLose, brokerclient.CodeFilesCancelled, brokerclient.CodeFilesWriteFailed,
		brokerclient.CodeFilesArchiveBomb, brokerclient.CodeFilesArchiveInvalid}, c)
}

// CurrentChange is the change that runs or ran last, when asked by its owner.
func (s *Service) CurrentChange(owner any, id string) (*Change, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.change
	if c == nil || c.st.ID != id || c.owner != owner {
		return nil, false
	}
	return c, true
}

// CancelChange asks for the end of a running change: the stream is closed and
// the worker stops at its next step.
func (s *Service) CancelChange(owner any, id string) bool {
	c, ok := s.CurrentChange(owner, id)
	if !ok {
		return false
	}
	c.mu.Lock()
	running := c.st.State == StateRunning
	if running {
		c.cancel = true
	}
	c.mu.Unlock()
	if running {
		c.conn.Close()
	}
	return running
}
