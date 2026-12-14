//go:build linux

package pluginhost

import (
	"net"
	"syscall"
)

// peerCredentials reads SO_PEERCRED of the stream: the uid and pid of the
// process that connected (with K1 that is systemd's child for the unit, which
// becomes the plugin: the pid equals the unit's MainPID, ADR 0015 A2).
func peerCredentials(c conn) (uid, pid int, err error) {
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
