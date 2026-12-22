package files

import (
	"errors"
	"net"
	"os"
	"path/filepath"
)

var errSocketDir = errors.New("files: the socket directory is not usable")

// listenUnix makes the folder (0700, below the service's runtime directory) and
// the socket (0600). The file of a service that was killed is removed first.
func listenUnix(dir string) (*net.UnixListener, error) {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, errSocketDir
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		return nil, errSocketDir
	}
	path := filepath.Join(dir, socketName)
	_ = os.Remove(path)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, errSocketDir
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, errSocketDir
	}
	return ln, nil
}

var errPeer = errors.New("files: no peer credentials")
