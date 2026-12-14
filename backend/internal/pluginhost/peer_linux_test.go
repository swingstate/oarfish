//go:build linux

package pluginhost

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// SO_PEERCRED of a real stream names the connecting process.
func TestPeerCredentials(t *testing.T) {
	dir := t.TempDir()
	l, err := listenUnix(filepath.Join(dir, "x.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fi, err := os.Stat(filepath.Join(dir, "x.sock"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v %v", fi.Mode(), err)
	}
	go func() {
		c, err := net.Dial("unix", filepath.Join(dir, "x.sock"))
		if err == nil {
			time.Sleep(200 * time.Millisecond)
			c.Close()
		}
	}()
	c, err := l.Accept(time.Now().Add(2 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	uid, pid, err := peerCredentials(c)
	if err != nil || uid != os.Getuid() || pid != os.Getpid() {
		t.Fatalf("uid %d pid %d err %v", uid, pid, err)
	}
}
