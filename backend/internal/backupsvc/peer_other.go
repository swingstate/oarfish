//go:build !linux

package backupsvc

import "net"

func peerCredentials(net.Conn) (int, int, error) { return 0, 0, errPeer }
