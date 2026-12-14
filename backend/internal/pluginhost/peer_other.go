//go:build !linux

package pluginhost

// peerCredentials is not available outside Linux: every peer is refused, so
// no plugin runs (fail closed).
func peerCredentials(c conn) (uid, pid int, err error) { return 0, 0, errPeer }
