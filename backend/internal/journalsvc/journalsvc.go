// Package journalsvc is the service's side of the journal view (ADR 0027): it
// has the broker start the worker of the class journal, takes the connection
// of that worker, hands it the search text and receives the masked entries.
// The service never sees a line as the journal holds it.
package journalsvc

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/workersock"
)

const (
	// Unit is the unit of the worker, whose MainPID names the one peer of the
	// socket.
	Unit = "oarfish-op-journal.service"
	// SocketDir holds the socket the worker is given (OpenFile=).
	SocketDir = "/run/oarfish/journal"

	workWait = 20 * time.Second
	// maxAnswer holds 200 entries of 2 KiB, written as JSON.
	maxAnswer = 4 << 20
	// The unit of the read before may still be ending.
	busyTries = 5
	busyWait  = 200 * time.Millisecond
)

// Query is one read.
type Query struct {
	brokerclient.JournalQuery
	Search string
}

// Entry is one line of the journal, masked by the worker.
type Entry struct {
	Time     int64  `json:"time"`
	Priority int    `json:"priority"`
	Unit     string `json:"unit"`
	PID      int    `json:"pid,omitempty"`
	Message  string `json:"message"`
	Masked   bool   `json:"masked,omitempty"`
}

// Result is the entries, newest first, and where to go on.
type Result struct {
	Entries []Entry `json:"entries"`
	Next    string  `json:"next,omitempty"`
}

// Config is what the package needs. Dir and Peer are replaced by tests.
type Config struct {
	Broker  brokerclient.JournalAPI
	MainPID func(unit string) (int, error)
	Dir     string
	Peer    func(net.Conn) (uid, pid int, err error)
}

// Service reads the journal, one read at a time.
type Service struct {
	cfg  Config
	turn chan struct{}
}

// New returns the service.
func New(cfg Config) *Service {
	if cfg.Dir == "" {
		cfg.Dir = SocketDir
	}
	return &Service{cfg: cfg, turn: make(chan struct{}, 1)}
}

// Read makes one read.
func (s *Service) Read(ctx context.Context, q Query, cid string) (Result, brokerclient.Code) {
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return Result{}, brokerclient.CodeBusy
	}
	input, err := json.Marshal(struct {
		Search string `json:"search"`
	}{q.Search})
	if err != nil {
		return Result{}, brokerclient.CodeInternal
	}
	sock := workersock.Socket{Dir: s.cfg.Dir, Unit: Unit, MainPID: s.cfg.MainPID, Peer: s.cfg.Peer}
	start := func() brokerclient.Code {
		for i := 1; ; i++ {
			code := s.cfg.Broker.JournalRead(ctx, q.JournalQuery, cid)
			if code != brokerclient.CodeBusy || i == busyTries {
				return code
			}
			time.Sleep(busyWait)
		}
	}
	conn, code := sock.Send(start, input, workWait)
	if code != brokerclient.CodeSuccess {
		return Result{}, code
	}
	defer conn.Close()
	var answer struct {
		Code string `json:"code"`
		Result
	}
	if json.NewDecoder(io.LimitReader(conn, maxAnswer)).Decode(&answer) != nil || answer.Code != "success" {
		return Result{}, brokerclient.CodeInternal
	}
	if answer.Entries == nil {
		answer.Entries = []Entry{}
	}
	return answer.Result, brokerclient.CodeSuccess
}
