package server

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// The test of the network settings, in three stages: does each DNS server
// answer, does the hardware resolve a name, is the internet reachable. It
// changes nothing and decides nothing; the person keeps or takes back a change
// after reading it. The service does it itself, without privileges, and asks
// only for the host that updates come from. No address is logged or recorded.

const (
	networkTestName    = "github.com"
	networkTestPort    = "443"
	networkTestTimeout = 4 * time.Second
	networkTestServers = 4
)

// NetworkProbe reaches out. A nil field is the real thing.
type NetworkProbe struct {
	// Ask sends one query for the test name to a DNS server.
	Ask func(ctx context.Context, server string) error
	// Resolve asks the resolver of the system.
	Resolve func(ctx context.Context) error
	// Connect opens a connection to the test name.
	Connect func(ctx context.Context) error
}

// The trailing dot keeps search domains out.
func askServer(ctx context.Context, server string) error {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, net.JoinHostPort(server, "53"))
	}}
	_, err := r.LookupIP(ctx, "ip4", networkTestName+".")
	return err
}

func resolveName(ctx context.Context) error {
	_, err := (&net.Resolver{PreferGo: true}).LookupHost(ctx, networkTestName+".")
	return err
}

func connectOut(ctx context.Context) error {
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(networkTestName, networkTestPort))
	if err == nil {
		c.Close()
	}
	return err
}

type networkTestStep struct {
	OK bool  `json:"ok"`
	MS int64 `json:"ms"`
}

type networkTestServer struct {
	Address string `json:"address"`
	networkTestStep
}

type networkTestResponse struct {
	SchemaVersion int                 `json:"schema_version"`
	Name          string              `json:"name"`
	Servers       []networkTestServer `json:"servers"`
	Resolve       networkTestStep     `json:"resolve"`
	Internet      networkTestStep     `json:"internet"`
}

func timed(ctx context.Context, f func(context.Context) error) networkTestStep {
	ctx, cancel := context.WithTimeout(ctx, networkTestTimeout)
	defer cancel()
	start := time.Now()
	err := f(ctx)
	return networkTestStep{OK: err == nil, MS: time.Since(start).Milliseconds()}
}

// run tests the stages at the same time, so that the answer takes no longer
// than the slowest of them.
func (p NetworkProbe) run(ctx context.Context, servers []string) networkTestResponse {
	if p.Ask == nil {
		p.Ask = askServer
	}
	if p.Resolve == nil {
		p.Resolve = resolveName
	}
	if p.Connect == nil {
		p.Connect = connectOut
	}
	out := networkTestResponse{SchemaVersion: 1, Name: networkTestName, Servers: make([]networkTestServer, len(servers))}
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Go(func() {
			out.Servers[i] = networkTestServer{Address: s, networkTestStep: timed(ctx, func(ctx context.Context) error { return p.Ask(ctx, s) })}
		})
	}
	wg.Go(func() { out.Resolve = timed(ctx, p.Resolve) })
	wg.Go(func() { out.Internet = timed(ctx, p.Connect) })
	wg.Wait()
	return out
}

// testServers are the DNS servers to ask: those of the interface whose change
// waits, else those of every interface.
func testServers(n *brokerclient.Network) []string {
	only := ""
	// A waiting cable rule changes no server: ask them all.
	if n.Pending != nil && (n.Pending.Kind == "dns" || n.Pending.Kind == "ipv4") {
		only = n.Pending.Interface
	}
	out := []string{}
	for _, l := range n.Links {
		for _, s := range l.DNS {
			// A link-local server is only reachable with its interface.
			if a, err := netip.ParseAddr(s); err == nil && a.IsLinkLocalUnicast() && a.Is6() {
				s = a.WithZone(l.Name).String()
			}
			if (only == "" || l.Name == only) && !slices.Contains(out, s) && len(out) < networkTestServers {
				out = append(out, s)
			}
		}
	}
	return out
}

// test answers POST /api/v1/network/test. The servers come from the hardware,
// never from the request.
func (a *networkConfigAPI) test(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	var body struct{}
	if !decodePluginBody(w, r, &body, hardwareUserMaxBody) {
		return
	}
	if a.m.why(r.Context()) != "" {
		writeError(w, r, http.StatusServiceUnavailable, errNetworkUnavailable)
		return
	}
	// One test at a time.
	if !a.m.testing.TryLock() {
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "Too many requests.", Recovery: "Wait a moment and try again.", RetryAfterSeconds: 5})
		return
	}
	defer a.m.testing.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), brokerclient.StorageDeadline)
	defer cancel()
	state, code, retry := a.m.Broker.Network(ctx, brokerclient.NetworkRequest{Action: brokerclient.NetworkState}, "", correlationID(r))
	if code != brokerclient.CodeSuccess {
		a.refuse(w, r, code, retry)
		return
	}
	writeJSON(w, http.StatusOK, a.m.Probe.run(ctx, testServers(state)))
}
