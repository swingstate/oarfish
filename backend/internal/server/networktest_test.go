package server

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

func TestNetworkTestAsksTheServersOfTheChange(t *testing.T) {
	n := &brokerclient.Network{Links: []brokerclient.NetworkLink{
		{Name: "a", DNS: []string{"192.0.2.1"}},
		{Name: "b", DNS: []string{"192.0.2.2", "192.0.2.1"}},
	}}
	if got := testServers(n); !slices.Equal(got, []string{"192.0.2.1", "192.0.2.2"}) {
		t.Errorf("all: %v", got)
	}
	n.Pending = &brokerclient.NetworkPending{Kind: "dns", Interface: "a"}
	if got := testServers(n); !slices.Equal(got, []string{"192.0.2.1"}) {
		t.Errorf("waiting: %v", got)
	}
	n.Pending = &brokerclient.NetworkPending{Kind: "cable", Interface: "c"}
	n.Links = append(n.Links, brokerclient.NetworkLink{Name: "d", DNS: []string{"fe80::1"}})
	if got := testServers(n); !slices.Equal(got, []string{"192.0.2.1", "192.0.2.2", "fe80::1%d"}) {
		t.Errorf("cable: %v", got)
	}
}

func TestNetworkTestStages(t *testing.T) {
	p := NetworkProbe{
		Ask: func(_ context.Context, s string) error {
			if s == "192.0.2.2" {
				return errors.New("no answer")
			}
			return nil
		},
		Resolve: func(context.Context) error { return nil },
		Connect: func(context.Context) error { return errors.New("unreachable") },
	}
	out := p.run(context.Background(), []string{"192.0.2.1", "192.0.2.2"})
	if !out.Servers[0].OK || out.Servers[1].OK || out.Servers[1].Address != "192.0.2.2" || !out.Resolve.OK || out.Internet.OK {
		t.Errorf("%+v", out)
	}
}
