//go:build linux

package workersock

import (
	"net"
	"syscall"
)

// peerCredentials reads SO_PEERCRED of the connected worker.
func peerCredentials(c net.Conn) (uid, pid int, err error) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return 0, 0, errPeer
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, 0, errPeer
	}
	var cred *syscall.Ucred
	var serr error
	if err := raw.Control(func(fd uintptr) {
		cred, serr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || serr != nil || cred == nil {
		return 0, 0, errPeer
	}
	return int(cred.Uid), int(cred.Pid), nil
}
