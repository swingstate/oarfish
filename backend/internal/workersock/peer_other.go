//go:build !linux

package workersock

import "net"

func peerCredentials(net.Conn) (int, int, error) { return 0, 0, errPeer }
