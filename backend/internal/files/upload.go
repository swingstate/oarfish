package files

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// An upload (ADR 0017 A3.6) has two steps, like a download. The first opens the
// worker, which checks folder, name and free space, and answers a ticket. The
// second brings the content, which goes to the worker piece by piece; the
// service holds no file.

type pendingUpload struct {
	ticket string
	owner  any
	change *Change
	size   int64
	timer  *time.Timer
}

// PrepareUpload starts the worker for one file and returns the ticket, valid
// for TicketLife, for its owner only and used once.
func (s *Service) PrepareUpload(ctx context.Context, owner any, q ChangeRequest, grant, cid string) (string, *Refusal) {
	if !ValidChange(q) || q.Size < 0 || q.Size > brokerclient.MaxUploadBytes {
		return "", refuse(brokerclient.CodeBadRequest)
	}
	s.mu.Lock()
	if p := s.upload; p != nil && p.owner == owner {
		s.dropUploadLocked(p)
	}
	s.mu.Unlock()
	if !take(ctx, s.write, 0) {
		return "", refuse(brokerclient.CodeBusy)
	}
	op := brokerclient.FilesUpload
	if q.BaseMTime != 0 {
		op = brokerclient.FilesSave
	}
	st, ref := s.startWith(ctx, op, unitWrite, cid, func() brokerclient.FilesAnswer {
		return s.askWrite(ctx, op, q, grant, cid)
	})
	var b [16]byte
	if ref == nil {
		if _, err := rand.Read(b[:]); err != nil {
			st.Close()
			ref = refuse(brokerclient.CodeInternal)
		}
	}
	if ref != nil {
		<-s.write
		return "", ref
	}
	c := &Change{st: ChangeState{ID: cid, Op: string(op), State: StateRunning}, root: q.Root, conn: st, ended: make(chan struct{}), owner: owner}
	p := &pendingUpload{ticket: hex.EncodeToString(b[:]), owner: owner, change: c, size: q.Size}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		st.Close()
		<-s.write
		return "", refuse(brokerclient.CodeUnavailable)
	}
	p.timer = time.AfterFunc(TicketLife, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.dropUploadLocked(p)
	})
	s.upload = p
	return p.ticket, nil
}

// dropUploadLocked ends an upload nobody sent. Called with s.mu held.
func (s *Service) dropUploadLocked(p *pendingUpload) {
	if s.upload == p {
		s.upload = nil
		p.timer.Stop()
		p.change.conn.Close()
		<-s.write
	}
}

// Upload is a claimed ticket.
type Upload struct {
	Change *Change
	Size   int64
}

// ClaimUpload hands out the upload of a ticket, once, to its owner, and starts
// to follow the worker.
func (s *Service) ClaimUpload(owner any, ticket string) (*Upload, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.upload
	if p == nil || p.ticket != ticket || p.owner != owner {
		return nil, false
	}
	s.upload = nil
	p.timer.Stop()
	s.change = p.change
	go s.follow(p.change)
	return &Upload{Change: p.change, Size: p.size}, true
}

// uploadWriteWait: the worker takes each piece within this time.
const uploadWriteWait = 2 * time.Minute

// Send copies the content to the worker and returns when the worker has ended.
// A content that breaks off, or is shorter or longer than announced, leaves no
// file: the worker counts. before is called ahead of each read, so that the
// caller can bound the time a browser may be silent. The error is that of body.
func (u *Upload) Send(body io.Reader, before func()) error {
	conn := u.Change.conn.conn
	buf := make([]byte, maxPiece)
	var readErr error
	var sent int64
	for sent <= u.Size {
		before()
		n, err := body.Read(buf)
		if n > 0 {
			_ = conn.SetWriteDeadline(time.Now().Add(uploadWriteWait))
			if _, werr := conn.Write(buf[:n]); werr != nil {
				break // the worker has ended; its end frame says why
			}
			sent += int64(n)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			break
		}
	}
	if readErr != nil || sent != u.Size {
		u.Change.mu.Lock()
		u.Change.cancel = true
		u.Change.mu.Unlock()
	}
	// The end of the input; the answer of the worker is still read.
	if c, ok := conn.(*net.UnixConn); ok {
		_ = c.CloseWrite()
	} else {
		u.Change.conn.Close()
	}
	<-u.Change.Ended()
	return readErr
}
