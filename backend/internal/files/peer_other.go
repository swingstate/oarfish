//go:build !linux

package files

import "net"

// There is no worker on another system.
func peerCredentials(net.Conn) (uid, pid int, err error) { return 0, 0, errPeer }
