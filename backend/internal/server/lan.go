package server

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/swingstate/oarfish/backend/internal/lanaddr"
	"github.com/swingstate/oarfish/backend/internal/tlscert"
)

// LANPort is the port of every LAN listener (ADR 0012 N1).
const LANPort = "8484"

// LANInterval is how often the addresses are read (ADR 0012 N1). The
// certificate check of N3 runs with every read, so at least once a minute.
const LANInterval = 30 * time.Second

// AddressSource gives the LAN addresses and the host name.
type AddressSource interface{ Read() lanaddr.Snapshot }

// CertSource is the certificate of the LAN listeners (*tlscert.Manager).
type CertSource interface {
	Check(tlscert.Names) (bool, error)
	Loaded() bool
	TLSConfig() *tls.Config
	Fingerprints() (cert, key string)
}

// LANConfig configures a LAN supervisor.
type LANConfig struct {
	Addrs AddressSource
	Certs CertSource
	// Handler is the one handler of the service; each listener gets it wrapped
	// with OnLAN.
	Handler  http.Handler
	Gate     *Gate
	Port     string        // default LANPort
	Interval time.Duration // default LANInterval
	Timeouts Timeouts      // default DefaultTimeouts
	// Listen opens a socket; default net.Listen. Tests replace it.
	Listen func(network, address string) (net.Listener, error)
	// AllowBind is the last check before a socket is bound: the address must be
	// one of the private ranges. Tests replace it to bind on loopback.
	AllowBind func(netip.Addr) bool
	// Log receives short messages without addresses of other devices.
	Log func(msg string, args ...any)
}

// LAN opens one HTTPS listener per LAN address, follows the addresses, and
// closes the listener of an address that is gone (ADR 0012 N1).
//
// The only way to a listener is bind -> TLSListener with the configuration of a
// loaded certificate. There is no wildcard address and no plain listener here
// (ORB-SEC-011).
type LAN struct {
	cfg  LANConfig
	host atomic.Value // string: the label of the host name

	mu   sync.Mutex
	open map[netip.Addr]*lanSocket
	last lanaddr.Snapshot
}

type lanSocket struct {
	srv *http.Server
	ln  net.Listener
}

// NewLAN returns a supervisor; Run or Sync starts it.
func NewLAN(cfg LANConfig) *LAN {
	if cfg.Port == "" {
		cfg.Port = LANPort
	}
	if cfg.Interval <= 0 {
		cfg.Interval = LANInterval
	}
	if cfg.Timeouts == (Timeouts{}) {
		cfg.Timeouts = DefaultTimeouts
	}
	if cfg.Listen == nil {
		cfg.Listen = net.Listen
	}
	if cfg.AllowBind == nil {
		cfg.AllowBind = func(a netip.Addr) bool { return lanaddr.IsPrivate(a) }
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	l := &LAN{cfg: cfg, open: map[netip.Addr]*lanSocket{}}
	l.host.Store("")
	return l
}

// Hostname is the label of the host name read last.
func (l *LAN) Hostname() string { return l.host.Load().(string) }

// Run follows the addresses until ctx ends, then closes every listener.
func (l *LAN) Run(ctx context.Context) {
	l.Sync()
	t := time.NewTicker(l.cfg.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.Sync()
		}
	}
}

// Sync reads the addresses once, checks the certificate, and opens and closes
// listeners to match.
func (l *LAN) Sync() {
	snap := l.cfg.Addrs.Read()
	l.host.Store(snap.Hostname)
	l.cfg.Gate.SetOwn(snap.Own)

	// The certificate first: a listener exists only with a loaded certificate.
	if _, err := l.cfg.Certs.Check(tlscert.Names{Host: snap.Hostname, Addrs: snap.LAN}); err != nil {
		l.cfg.Log("the certificate could not be made or written", "error", err.Error())
	}
	want := map[netip.Addr]bool{}
	if l.cfg.Certs.Loaded() {
		for _, a := range snap.LAN {
			if l.cfg.AllowBind(a) {
				want[a] = true
			}
		}
	} else {
		l.cfg.Log("no certificate; the LAN listeners stay closed")
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.last = snap
	for a, s := range l.open {
		if !want[a] {
			_ = s.srv.Close()
			delete(l.open, a)
			l.cfg.Log("LAN listener closed: the address is gone")
		}
	}
	for a := range want {
		if _, ok := l.open[a]; ok {
			continue
		}
		s, err := l.bind(a)
		if err != nil {
			l.cfg.Log("LAN listener could not be opened", "error", err.Error())
			continue
		}
		l.open[a] = s
		l.cfg.Log("LAN listener opened")
	}
}

// bind opens the HTTPS listener of one address. It is the only place that
// creates a LAN socket, and it needs a loaded certificate.
func (l *LAN) bind(a netip.Addr) (*lanSocket, error) {
	if !a.IsValid() || a.IsUnspecified() || a.Zone() != "" || !l.cfg.AllowBind(a) {
		return nil, errors.New("address refused")
	}
	if !l.cfg.Certs.Loaded() {
		return nil, errors.New("no certificate")
	}
	network := "tcp4"
	if a.Is6() {
		network = "tcp6"
	}
	raw, err := l.cfg.Listen(network, net.JoinHostPort(a.String(), l.cfg.Port))
	if err != nil {
		return nil, err
	}
	h := OnLAN(l.cfg.Handler, LANListener{Addr: a, Port: l.cfg.Port, Hostname: l.Hostname})
	srv := NewWithTimeouts(net.JoinHostPort(a.String(), l.cfg.Port), h, l.cfg.Timeouts)
	srv.TLSNextProto = map[string]func(*http.Server, *tls.Conn, http.Handler){} // HTTP/1.1 only
	ln := TLSListener(raw, l.cfg.Certs.TLSConfig(), l.cfg.Gate)
	go func() { _ = srv.Serve(ln) }()
	return &lanSocket{srv: srv, ln: ln}, nil
}

// Status is the `lan` member of /healthz on loopback (ADR 0012 N9): the
// addresses with an open listener and the certificate in use.
func (l *LAN) Status() LANStatus {
	l.mu.Lock()
	addrs := make([]netip.Addr, 0, len(l.open))
	for a := range l.open {
		addrs = append(addrs, a)
	}
	l.mu.Unlock()
	sort.Slice(addrs, func(i, j int) bool { return addrs[i].Less(addrs[j]) })
	st := LANStatus{Addresses: []string{}}
	for _, a := range addrs {
		st.Addresses = append(st.Addresses, a.String())
	}
	st.CertSHA256, _ = l.cfg.Certs.Fingerprints()
	return st
}

// Names are the names the certificate has to carry now: the host name and the
// LAN addresses of the last read.
func (l *LAN) Names() tlscert.Names {
	l.mu.Lock()
	defer l.mu.Unlock()
	return tlscert.Names{Host: l.last.Hostname, Addrs: append([]netip.Addr(nil), l.last.LAN...)}
}

// Close closes every listener and the connections they hold at once. The
// supervisor opens them again at its next Sync.
func (l *LAN) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for a, s := range l.open {
		_ = s.srv.Close()
		delete(l.open, a)
	}
}

// Shutdown closes every listener and waits for open requests until ctx ends.
func (l *LAN) Shutdown(ctx context.Context) error {
	l.mu.Lock()
	socks := make([]*lanSocket, 0, len(l.open))
	for a, s := range l.open {
		socks = append(socks, s)
		delete(l.open, a)
	}
	l.mu.Unlock()
	var first error
	for _, s := range socks {
		if err := s.srv.Shutdown(ctx); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// NoLAN is the Status of a service with LAN off.
func NoLAN() LANStatus { return LANStatus{Addresses: []string{}} }
