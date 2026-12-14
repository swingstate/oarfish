package pluginhost

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"time"
)

// conn is the one stream of a plugin.
type conn interface {
	net.Conn
}

// listener is the socket of one start.
type listener interface {
	Accept(deadline time.Time) (conn, error)
	Close() error
}

type unixListener struct{ l *net.UnixListener }

func (u unixListener) Accept(deadline time.Time) (conn, error) {
	_ = u.l.SetDeadline(deadline)
	return u.l.AcceptUnix()
}

func (u unixListener) Close() error { return u.l.Close() }

// listenUnix makes the socket at path, mode 0600 (the directory is 0700 and
// the core's, ADR 0015 P1). A stale file of a former start is removed first.
func listenUnix(path string) (listener, error) {
	_ = os.Remove(path)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	l.SetUnlinkOnClose(true)
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return unixListener{l}, nil
}

// ensureDir makes the socket directory, 0700, owned by the service user: a
// plain directory below the core's runtime directory, not one of systemd's
// RuntimeDirectory= (ADR 0015 A2 finding 3). An existing directory with
// another mode or a link is refused.
func ensureDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		return errSocketDir
	}
	return nil
}

var errSocketDir = errors.New("pluginhost: the socket directory is not usable")

// errPeer: the peer of the stream is not the plugin's main process.
var errPeer = errors.New("pluginhost: peer refused")

func randomCID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
