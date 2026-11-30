package server

import (
	"context"
	"crypto/tls"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/tlscert"
)

func newRuntime(t *testing.T) (*LANRuntime, *lanRig, *tlscert.Manager) {
	t.Helper()
	r := newLANRig(t, nil)
	r.addrs.set(lanLabel, "192.168.0.7")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	rt := &LANRuntime{
		Context:  ctx,
		OpenKeys: func() (KeyManager, error) { return r.certs, nil },
		Open: func(k KeyManager) (*LAN, error) {
			return r.lan, nil
		},
	}
	return rt, r, r.certs
}

func peerSHA(t *testing.T, real string) (string, *tls.Conn) {
	t.Helper()
	c, err := tls.Dial("tcp", real, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	return tlscert.CertFingerprint(c.ConnectionState().PeerCertificates[0].Raw), c
}

func TestLANRuntimeEnableDisableAndKey(t *testing.T) {
	rt, r, certs := newRuntime(t)
	if got := rt.Status(); len(got.Addresses) != 0 {
		t.Fatalf("before Enable: %+v", got)
	}
	if err := rt.Enable(); err != nil {
		t.Fatal(err)
	}
	if err := rt.Enable(); err != nil { // idempotent
		t.Fatal(err)
	}
	if st := rt.Status(); len(st.Addresses) != 1 {
		t.Fatalf("after Enable: %+v", st)
	}
	oldFP, oldConn := peerSHA(t, r.bind.at("192.168.0.7:8484"))
	defer oldConn.Close()

	// A new key: the old connection is ended, a new one sees the new certificate.
	if err := rt.NewKey(); err != nil {
		t.Fatal(err)
	}
	_ = oldConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := oldConn.Read(make([]byte, 1)); err == nil {
		t.Fatal("a connection with the old certificate must be ended")
	}
	newFP, c2 := peerSHA(t, r.bind.at("192.168.0.7:8484"))
	c2.Close()
	if newFP == oldFP {
		t.Fatal("a new key must give a new certificate")
	}
	if st := rt.Status(); st.CertSHA256 != newFP {
		t.Fatalf("/healthz certificate %s, listener %s", st.CertSHA256, newFP)
	}
	if !tlscert.HasOldKey(certs.Dir()) {
		t.Fatal("the old pair must stay beside the new one")
	}
	// Not confirmed: the old certificate comes back.
	if err := rt.RestoreKey(); err != nil {
		t.Fatal(err)
	}
	backFP, c3 := peerSHA(t, r.bind.at("192.168.0.7:8484"))
	c3.Close()
	if backFP != oldFP {
		t.Fatal("the old certificate must be back")
	}
	if err := rt.NewKey(); err != nil {
		t.Fatal(err)
	}
	if err := rt.KeepKey(); err != nil || tlscert.HasOldKey(certs.Dir()) {
		t.Fatalf("KeepKey: %v, old key left: %v", err, tlscert.HasOldKey(certs.Dir()))
	}

	rt.Disable()
	if st := rt.Status(); len(st.Addresses) != 0 {
		t.Fatalf("after Disable: %+v", st)
	}
	if _, err := tls.Dial("tcp", r.bind.at("192.168.0.7:8484"), &tls.Config{InsecureSkipVerify: true}); err == nil {
		t.Fatal("no listener may answer after Disable")
	}
	if err := rt.NewKey(); err == nil {
		t.Fatal("a new key needs LAN access to be on")
	}
}
