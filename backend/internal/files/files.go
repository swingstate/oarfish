// Package files is the service's side of Files (ADR 0017, F2): it asks the
// broker to start a worker for a fixed root and a relative path, and takes what
// the worker reads from a socket (F-6). The service itself cannot see the
// roots. Nothing here writes to them, keeps content in a file or logs a name.
//
// Two things run at most once at a time, device-wide: one of roots, listing and
// view, and one download. Nothing runs while no page asks.
package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// SocketDir holds the socket that systemd connects for a worker; the path is
// compiled into the broker (OpenFile= of the unit).
const (
	SocketDir  = "/run/oarfish/files"
	socketName = "stream.sock"
)

// The limits of F-7. The worker holds them; the service does not trust it.
const (
	MaxView     = 1 << 20
	MaxDownload = 1 << 30
	pageEntries = 200
	maxListing  = 512 << 10
)

// The times.
const (
	turnWait    = 10 * time.Second       // for the turn of a listing or a view
	busyTries   = 12                     // the worker before this one may still be ending
	busyPause   = 300 * time.Millisecond // between them
	connectWait = 15 * time.Second       // from the start of the worker to its first frame
	// The time a ticket is valid.
	TicketLife = 30 * time.Second
)

const (
	unitFiles    = "oarfish-op-files.service"
	unitTransfer = "oarfish-op-files-transfer.service"
	unitWrite    = "oarfish-op-files-write.service"
)

// Units are the units of the workers. The service checks that the peer of a
// stream is the main process of one of them, so it must be able to read each.
var Units = []string{unitFiles, unitTransfer, unitWrite}

// Roots are the ids of the fixed roots (F-1), in the order of the page.
var Roots = []string{"home", "media", "mnt", "srv"}

// Config is what the service needs.
type Config struct {
	Broker brokerclient.FilesAPI
	// MainPID reads the main process of a unit (services.Manager).
	MainPID func(unit string) (int, error)
	// Writer starts a write (F3); nil switches the writing side off.
	Writer brokerclient.FilesWriteAPI
	// Dir is the folder of the socket; empty is SocketDir.
	Dir string
	// Peer reads who connected; nil is the kernel's answer. Tests set it.
	Peer func(net.Conn) (uid, pid int, err error)
	// BusyPause is the pause between two tries; zero is the default.
	BusyPause time.Duration
}

// Service is Files.
type Service struct {
	cfg Config

	turn     chan struct{} // roots, listing, view
	download chan struct{} // one download
	write    chan struct{} // one change (F3)
	change   *Change       // the running or the last

	mu       sync.Mutex
	ln       *net.UnixListener
	closed   bool
	known    bool // the broker names the operations
	waiting  map[string]*waiter
	upload   *pendingUpload
	pending  *pending // a download whose ticket was not used yet
	admitted chan struct{}

	openMu sync.Mutex // below mu: a stream may be closed while mu is held
	open   map[*Stream]struct{}
}

// New returns the service. It opens nothing until the first request.
func New(cfg Config) *Service {
	if cfg.Dir == "" {
		cfg.Dir = SocketDir
	}
	if cfg.Peer == nil {
		cfg.Peer = peerCredentials
	}
	if cfg.BusyPause == 0 {
		cfg.BusyPause = busyPause
	}
	return &Service{cfg: cfg, turn: make(chan struct{}, 1), download: make(chan struct{}, 1), write: make(chan struct{}, 1),
		waiting: map[string]*waiter{}, open: map[*Stream]struct{}{}, admitted: make(chan struct{}, 4)}
}

// Available says whether the running broker knows the operations. The answer of
// a broker that does is kept: broker and service change in one update, which
// starts the service again.
func (s *Service) Available(ctx context.Context, cid string) bool {
	s.mu.Lock()
	known := s.known
	s.mu.Unlock()
	if known {
		return true
	}
	if !s.cfg.Broker.Available() {
		return false
	}
	st, code := s.cfg.Broker.Status(ctx, cid)
	if code != brokerclient.CodeSuccess {
		return false
	}
	for _, op := range []brokerclient.FilesOp{brokerclient.FilesRoots, brokerclient.FilesList, brokerclient.FilesView, brokerclient.FilesRead} {
		if !slices.Contains(st.Operations, string(op)) {
			return false
		}
	}
	s.mu.Lock()
	s.known = true
	s.mu.Unlock()
	return true
}

// Refusal is why something was not read. RetryAfterS is set with rate_limited.
type Refusal struct {
	Code        brokerclient.Code
	RetryAfterS int
}

func refuse(c brokerclient.Code) *Refusal { return &Refusal{Code: c} }

// Request names what is read.
type Request = brokerclient.FilesRequest

// ListRoots answers the ids of the roots the device has.
func (s *Service) ListRoots(ctx context.Context, cid string) ([]string, *Refusal) {
	if !take(ctx, s.turn, turnWait) {
		return nil, refuse(brokerclient.CodeBusy)
	}
	defer func() { <-s.turn }()
	if s.listen() != nil { // systemd connects it for this worker too
		return nil, refuse(brokerclient.CodeUnavailable)
	}
	a := s.ask(ctx, brokerclient.FilesRoots, Request{}, cid)
	if a.Code != brokerclient.CodeSuccess {
		return nil, &Refusal{a.Code, a.RetryAfterS}
	}
	for _, id := range a.Roots {
		if !slices.Contains(Roots, id) {
			return nil, refuse(brokerclient.CodeInternal)
		}
	}
	return a.Roots, nil
}

// Entry is one row of a listing.
type Entry struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"` // file, directory, link or other
	Size  int64  `json:"size"` // of a file, else 0
	MTime int64  `json:"mtime"`
	// Used: containers use it, so it is not deleted, renamed or moved. It names
	// the apps, possibly none, and is absent for any other entry. The broker says
	// so, never the worker.
	Used *[]string `json:"used,omitempty"`
}

// Listing is one page of a directory. Total counts the entries that can be
// shown, LeftOut the hidden and blocked ones; More: there are entries after the
// last one.
type Listing struct {
	Entries []Entry `json:"entries"`
	Total   int     `json:"total"`
	LeftOut int     `json:"left_out"`
	More    bool    `json:"more"`
}

// List reads one page of a directory.
func (s *Service) List(ctx context.Context, q Request, cid string) (Listing, *Refusal) {
	st, ref := s.short(ctx, brokerclient.FilesList, q, cid)
	if ref != nil {
		return Listing{}, ref
	}
	defer st.Close()
	var buf bytes.Buffer
	for {
		p, err := st.Next()
		if err != nil {
			return Listing{}, refuse(brokerclient.CodeFilesReadFailed)
		}
		if p == nil {
			break
		}
		buf.Write(p)
	}
	l, ok := decodeListing(buf.Bytes(), st.end)
	if !ok {
		return Listing{}, refuse(brokerclient.CodeInternal)
	}
	for i := range l.Entries {
		l.Entries[i].Used = nil
		for _, u := range st.used {
			if u.Name == "" || u.Name == l.Entries[i].Name {
				l.Entries[i].Used = &u.By
			}
		}
	}
	return l, nil
}

// decodeListing takes the worker's lines and checks each: a name that could not
// be asked for again, or that would mislead as text, does not reach the page.
func decodeListing(data []byte, e end) (Listing, bool) {
	l := Listing{Entries: []Entry{}, Total: e.Total, LeftOut: e.LeftOut, More: e.More}
	for len(data) > 0 {
		row, rest, ok := bytes.Cut(data, []byte("\n"))
		if !ok || len(l.Entries) == pageEntries {
			return Listing{}, false
		}
		data = rest
		var en Entry
		dec := json.NewDecoder(bytes.NewReader(row))
		dec.DisallowUnknownFields()
		if dec.Decode(&en) != nil || !validElement(en.Name) || en.Size < 0 || en.Kind != "file" && en.Size != 0 ||
			!slices.Contains([]string{"file", "directory", "link", "other"}, en.Kind) {
			return Listing{}, false
		}
		l.Entries = append(l.Entries, en)
	}
	return l, l.Total >= 0 && l.LeftOut >= 0
}

// View opens a text file. The caller reads the stream and closes it.
func (s *Service) View(ctx context.Context, q Request, cid string) (*Stream, *Refusal) {
	return s.short(ctx, brokerclient.FilesView, q, cid)
}

// short runs a listing or a view; the stream gives the turn back when it is
// closed.
func (s *Service) short(ctx context.Context, op brokerclient.FilesOp, q Request, cid string) (*Stream, *Refusal) {
	if !ValidRequest(q) {
		return nil, refuse(brokerclient.CodeFilesPathInvalid)
	}
	if !take(ctx, s.turn, turnWait) {
		return nil, refuse(brokerclient.CodeBusy)
	}
	st, ref := s.start(ctx, op, unitFiles, q, cid)
	if ref != nil {
		<-s.turn
		return nil, ref
	}
	st.release = func() { <-s.turn }
	return st, nil
}

// pending is a download that is open and waits for its ticket.
type pending struct {
	ticket string
	owner  any
	st     *Stream
	timer  *time.Timer
}

// Prepare opens a download and returns a ticket for it: random, valid for
// TicketLife, for its owner (the session) only and used once. A refusal of the
// worker is known here, so that the page can show it.
func (s *Service) Prepare(ctx context.Context, owner any, q Request, cid string) (ticket string, ref *Refusal) {
	if !ValidRequest(q) || q.Path == "" {
		return "", refuse(brokerclient.CodeFilesPathInvalid)
	}
	// A ticket of the same session that was never used gives way.
	s.mu.Lock()
	if p := s.pending; p != nil && p.owner == owner {
		s.dropLocked(p)
	}
	s.mu.Unlock()
	if !take(ctx, s.download, 0) {
		return "", refuse(brokerclient.CodeBusy)
	}
	st, ref := s.start(ctx, brokerclient.FilesRead, unitTransfer, q, cid)
	if ref != nil {
		<-s.download
		return "", ref
	}
	st.release = func() { <-s.download }
	st.Name = q.Path[strings.LastIndexByte(q.Path, '/')+1:]
	st.Root, st.CID = q.Root, cid
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		st.Close()
		return "", refuse(brokerclient.CodeInternal)
	}
	p := &pending{ticket: hex.EncodeToString(b[:]), owner: owner, st: st}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		st.Close()
		return "", refuse(brokerclient.CodeUnavailable)
	}
	p.timer = time.AfterFunc(TicketLife, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.dropLocked(p)
	})
	s.pending = p
	return p.ticket, nil
}

// dropLocked closes a download nobody fetched. Called with s.mu held.
func (s *Service) dropLocked(p *pending) {
	if s.pending == p {
		s.pending = nil
		p.timer.Stop()
		p.st.Close()
	}
}

// Claim gives the download of a ticket to its owner, once.
func (s *Service) Claim(owner any, ticket string) (*Stream, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pending
	if p == nil || p.ticket != ticket || p.owner != owner {
		return nil, false
	}
	s.pending = nil
	p.timer.Stop()
	return p.st, true
}

func (s *Service) track(st *Stream) {
	st.gone = func() {
		s.openMu.Lock()
		defer s.openMu.Unlock()
		delete(s.open, st)
	}
	s.openMu.Lock()
	defer s.openMu.Unlock()
	s.open[st] = struct{}{}
}

// stopWait is how long StopAll waits for each kind of worker to end.
const stopWait = 3 * time.Second

// StopAll ends everything that runs or waits: a listing, a view, a download, an
// upload and a change, which ends as cancelled at its next step. It is for the
// moment the plugin Files is switched off (ADR 0017 A4); what is asked for
// afterwards is the broker's to refuse.
func (s *Service) StopAll(ctx context.Context) {
	s.mu.Lock()
	if s.pending != nil {
		s.dropLocked(s.pending)
	}
	if s.upload != nil {
		s.dropUploadLocked(s.upload)
	}
	c := s.change
	s.mu.Unlock()
	if c != nil {
		c.mu.Lock()
		if c.st.State == StateRunning {
			c.cancel = true
		}
		c.mu.Unlock()
	}
	s.openMu.Lock()
	open := slices.Collect(maps.Keys(s.open))
	s.openMu.Unlock()
	for _, st := range open {
		st.Close()
	}
	for _, turn := range []chan struct{}{s.turn, s.download, s.write} {
		if take(ctx, turn, stopWait) {
			<-turn
		}
	}
}

// Close ends the socket and a download that waits.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.pending != nil {
		s.dropLocked(s.pending)
	}
	if s.upload != nil {
		s.dropUploadLocked(s.upload)
	}
	if s.ln != nil {
		_ = s.ln.Close()
		s.ln = nil
	}
}

// ---- the broker and the stream --------------------------------------------------

// ask sends the operation. busy is tried again for a moment: a worker that has
// answered needs some time until its unit is gone. All four only read, so a
// second try changes nothing.
func (s *Service) ask(ctx context.Context, op brokerclient.FilesOp, q Request, cid string) brokerclient.FilesAnswer {
	for i := 0; ; i++ {
		a := s.cfg.Broker.Files(ctx, op, q, cid)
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

// waiter is a request whose worker has not connected yet.
type waiter struct {
	op   brokerclient.FilesOp
	unit string
	ch   chan *Stream // one value: the stream, or nil for a peer that was refused
}

func (s *Service) start(ctx context.Context, op brokerclient.FilesOp, unit string, q Request, cid string) (*Stream, *Refusal) {
	return s.startWith(ctx, op, unit, cid, func() brokerclient.FilesAnswer { return s.ask(ctx, op, q, cid) })
}

// startWith starts the worker by the given request and waits for its stream.
func (s *Service) startWith(ctx context.Context, op brokerclient.FilesOp, unit, cid string, send func() brokerclient.FilesAnswer) (*Stream, *Refusal) {
	if s.listen() != nil {
		return nil, refuse(brokerclient.CodeUnavailable)
	}
	w := &waiter{op: op, unit: unit, ch: make(chan *Stream, 1)}
	s.mu.Lock()
	s.waiting[cid] = w
	s.mu.Unlock()
	st, ref := s.await(ctx, w, send)
	if ref == nil {
		s.track(st)
		return st, nil
	}
	s.mu.Lock()
	_, still := s.waiting[cid]
	delete(s.waiting, cid)
	s.mu.Unlock()
	if !still && st == nil {
		// A worker is being admitted, or was: its stream is not used.
		go func() {
			if late := <-w.ch; late != nil {
				late.Close()
			}
		}()
	}
	return nil, ref
}

// await returns the stream, or why there is none. After a refusal the value of
// w.ch may be outstanding only when it was not taken here, so a refused stream
// is closed and put back as nil.
func (s *Service) await(ctx context.Context, w *waiter, send func() brokerclient.FilesAnswer) (*Stream, *Refusal) {
	a := send()
	if a.Code != brokerclient.CodeAccepted {
		return nil, &Refusal{a.Code, a.RetryAfterS}
	}
	t := time.NewTimer(connectWait)
	defer t.Stop()
	select {
	case st := <-w.ch:
		if st == nil {
			w.ch <- nil
			return nil, refuse(brokerclient.CodeInternal)
		}
		if st.header.Code != string(brokerclient.CodeSuccess) {
			st.Close()
			w.ch <- nil
			return nil, refuse(brokerclient.Code(st.header.Code))
		}
		st.used = a.Used
		return st, nil
	case <-ctx.Done():
		return nil, refuse(brokerclient.CodeFilesClientGone)
	case <-t.C:
		return nil, refuse(brokerclient.CodeTimeout)
	}
}

var errClosed = errors.New("files: closed")

// listen opens the socket at the first use and keeps it.
func (s *Service) listen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errClosed
	}
	if s.ln != nil {
		return nil
	}
	ln, err := listenUnix(s.cfg.Dir)
	if err != nil {
		return err
	}
	s.ln = ln
	go s.accept(ln)
	return nil
}

func (s *Service) accept(ln *net.UnixListener) {
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			return
		}
		select {
		case s.admitted <- struct{}{}:
			go func() {
				defer func() { <-s.admitted }()
				s.admit(c)
			}()
		default:
			_ = c.Close()
		}
	}
}

// admit takes a connection for the request it names: the peer is root, its
// first frame carries the correlation id of a waiting request, and it is the
// main process of the unit that request started (F-6).
func (s *Service) admit(c net.Conn) {
	uid, pid, err := s.cfg.Peer(c)
	if err != nil || uid != 0 {
		_ = c.Close()
		return
	}
	h, err := readHeader(c)
	if err != nil {
		_ = c.Close() // files.roots sends nothing
		return
	}
	s.mu.Lock()
	w := s.waiting[h.CorrelationID]
	if w != nil && string(w.op) == h.Op {
		delete(s.waiting, h.CorrelationID)
	} else {
		w = nil
	}
	s.mu.Unlock()
	if w == nil {
		_ = c.Close()
		return
	}
	if main, err := s.cfg.MainPID(w.unit); err != nil || main != pid || !h.valid() {
		_ = c.Close()
		w.ch <- nil
		return
	}
	w.ch <- newStream(c, h)
}

// take gets a place, waiting at most d.
func take(ctx context.Context, c chan struct{}, d time.Duration) bool {
	select {
	case c <- struct{}{}:
		return true
	default:
	}
	if d == 0 {
		return false
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case c <- struct{}{}:
		return true
	case <-t.C:
	case <-ctx.Done():
	}
	return false
}

// ---- names (F-3) ------------------------------------------------------------------

const (
	maxPathBytes = 1024
	maxElements  = 32
	maxNameBytes = 255
)

// ValidRequest is the form of a request; the root side checks it again.
func ValidRequest(q Request) bool {
	return validPath(q.Path) && (q.After == "" || validElement(q.After))
}

func validPath(p string) bool {
	if p == "" {
		return true
	}
	if len(p) > maxPathBytes {
		return false
	}
	el := strings.Split(p, "/")
	return len(el) <= maxElements && !slices.ContainsFunc(el, func(e string) bool { return !validElement(e) })
}

func validElement(e string) bool {
	if e == "" || len(e) > maxNameBytes || e == "." || e == ".." || !utf8.ValidString(e) {
		return false
	}
	for _, r := range e {
		switch {
		case r == '/', r < 0x20, r >= 0x7f && r <= 0x9f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return false
		}
	}
	return true
}
