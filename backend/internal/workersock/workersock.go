// Package workersock is the service's end of the socket a worker is given
// (OpenFile= of its unit): the service makes the socket for one request, has the
// broker start the worker, and talks only to root and to the main process of
// that unit. What passes on it is in no file and no request of the broker.
package workersock

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

const (
	socketName  = "stream.sock"
	connectWait = 15 * time.Second
)

var errPeer = errors.New("workersock: no peer credentials")

// Socket names the folder of the socket and the unit of its one peer. Peer is
// replaced by tests.
type Socket struct {
	Dir     string
	Unit    string
	MainPID func(unit string) (int, error)
	Peer    func(net.Conn) (uid, pid int, err error)
}

// Send starts the worker with start, sends it the input and answers the
// connection, from which the caller reads the answer until the time is up.
func (s Socket) Send(start func() brokerclient.Code, input []byte, wait time.Duration) (*net.UnixConn, brokerclient.Code) {
	ln, err := s.listen()
	if err != nil {
		return nil, brokerclient.CodeUnavailable
	}
	defer ln.Close()
	if code := start(); code != brokerclient.CodeAccepted {
		return nil, code
	}
	conn, err := s.accept(ln)
	if err != nil {
		return nil, brokerclient.CodeInternal
	}
	_ = conn.SetDeadline(time.Now().Add(wait))
	if _, err := conn.Write(input); err == nil {
		if conn.CloseWrite() == nil {
			return conn, brokerclient.CodeSuccess
		}
	}
	_ = conn.Close()
	return nil, brokerclient.CodeInternal
}

// listen makes the folder (0700) and the socket (0600) anew for one request.
func (s Socket) listen() (*net.UnixListener, error) {
	if err := os.Mkdir(s.Dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	fi, err := os.Lstat(s.Dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		return nil, errors.New("workersock: the socket folder is not usable")
	}
	path := filepath.Join(s.Dir, socketName)
	_ = os.Remove(path)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// accept takes the one connection: root, and the main process of the unit.
func (s Socket) accept(ln *net.UnixListener) (*net.UnixConn, error) {
	_ = ln.SetDeadline(time.Now().Add(connectWait))
	conn, err := ln.AcceptUnix()
	if err != nil {
		return nil, err
	}
	peer := s.Peer
	if peer == nil {
		peer = peerCredentials
	}
	uid, pid, err := peer(conn)
	if err == nil && uid == 0 {
		var main int
		if main, err = s.MainPID(s.Unit); err == nil && main == pid {
			return conn, nil
		}
	}
	_ = conn.Close()
	return nil, errPeer
}
