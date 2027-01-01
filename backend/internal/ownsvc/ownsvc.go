// Package ownsvc is the service's side of the class containers-own (ADR 0023 D,
// E): the description of an own container and the token of a registry go to the
// worker on a socket, and its one line of answer comes back.
package ownsvc

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"regexp"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
	"github.com/swingstate/oarfish/backend/internal/workersock"
)

const (
	// Unit is the unit of the worker, whose MainPID names the one peer.
	Unit = "oarfish-op-containers-own.service"
	// SocketDir holds the socket the worker is given.
	SocketDir = "/run/oarfish/containers"

	workWait  = 110 * time.Second
	maxAnswer = 256 << 10
)

// Broker starts the worker of an operation.
type Broker interface {
	OwnStart(ctx context.Context, op, grant, cid string) brokerclient.Code
}

// Config is what the package needs. Dir and Peer are replaced by tests.
type Config struct {
	Broker  Broker
	MainPID func(unit string) (int, error)
	Dir     string
	Peer    func(net.Conn) (uid, pid int, err error)
}

// Service asks one thing at a time.
type Service struct {
	broker Broker
	sock   workersock.Socket
	turn   chan struct{}
}

// New returns the service.
func New(cfg Config) *Service {
	if cfg.Dir == "" {
		cfg.Dir = SocketDir
	}
	return &Service{broker: cfg.Broker, turn: make(chan struct{}, 1),
		sock: workersock.Socket{Dir: cfg.Dir, Unit: Unit, MainPID: cfg.MainPID, Peer: cfg.Peer}}
}

// Plan is what the worker will create, once, by its id.
type Plan struct {
	ID       string `json:"id"`
	Registry string `json:"registry"`
	Image    string `json:"image"`
	Digest   string `json:"digest,omitempty"`
	Arch     string `json:"arch"`
	Folder   string `json:"folder,omitempty"`
}

// Answer is the line of the worker.
type Answer struct {
	Code brokerclient.Code `json:"code"`
	Plan *Plan             `json:"plan,omitempty"`
	// Spec is a container without the values of its variables.
	Spec  *owncontainer.Spec `json:"spec,omitempty"`
	Names []string           `json:"names,omitempty"`
	More  bool               `json:"more,omitempty"`
}

var rePlanID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Ask sends input to the worker of op and reads its answer. A code that is not
// of the closed set is internal.
func (s *Service) Ask(ctx context.Context, op string, input []byte, grant, cid string) Answer {
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	default:
		return Answer{Code: brokerclient.CodeBusy}
	}
	conn, code := s.sock.Send(func() brokerclient.Code { return s.broker.OwnStart(ctx, op, grant, cid) }, input, workWait)
	if code != brokerclient.CodeSuccess {
		return Answer{Code: code}
	}
	defer conn.Close()
	line, err := bufio.NewReader(io.LimitReader(conn, maxAnswer)).ReadBytes('\n')
	var a Answer
	if err != nil || json.Unmarshal(line, &a) != nil || a.Code != brokerclient.CodeSuccess && !slices.Contains(brokerclient.OwnCodes, a.Code) ||
		a.Spec != nil && (op != brokerclient.OwnSettings || slices.ContainsFunc(a.Spec.Env, func(v owncontainer.Var) bool { return v.Value != "" })) ||
		(a.Spec != nil) != (op == brokerclient.OwnSettings && a.Code == brokerclient.CodeSuccess) ||
		a.Plan != nil && !rePlanID.MatchString(a.Plan.ID) || (a.Plan != nil) != (op == brokerclient.OwnPlan && a.Code == brokerclient.CodeSuccess) {
		return Answer{Code: brokerclient.CodeInternal}
	}
	return a
}
