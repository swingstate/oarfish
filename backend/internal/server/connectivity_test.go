package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// connectivityHost answers the provider network.connectivity with a fixed
// state, or with err.
type connectivityHost struct {
	*fakePluginHost
	answer pluginhost.ProviderAnswer
	err    error
	asked  []string
}

func (c *connectivityHost) Provider(_ context.Context, id, contractID, request string) (pluginhost.ProviderAnswer, error) {
	c.asked = append(c.asked, id+" "+contractID+" "+request)
	return c.answer, c.err
}

func tailscaleManifest(t *testing.T) *manifest.Manifest {
	t.Helper()
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := manifest.BuiltinFiles("tailscale")
	m, err := manifest.Decode(b.Manifest, b.Texts, v, manifest.Product)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func getConnectivity(t *testing.T, h PluginHost) connectivityResponse {
	t.Helper()
	f, s := pluginsFixture(t, h)
	rec := f.do(req{method: http.MethodGet, path: "/api/v1/plugins/connectivity", session: &s})
	expect(t, rec, http.StatusOK, "")
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("no-store")
	}
	var resp connectivityResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.SchemaVersion != 1 || resp.Providers == nil {
		t.Fatalf("%+v", resp)
	}
	return resp
}

// An active provider: its state is asked once, from memory, and passed on.
func TestConnectivityActiveProvider(t *testing.T) {
	fake := newFakePlugins(t)
	fake.m = tailscaleManifest(t)
	h := &connectivityHost{fakePluginHost: fake, answer: pluginhost.ProviderAnswer{Data: pluginhost.ConnectivityState{
		State: "connected", ObjectState: "managed", Addresses: []string{"100.64.0.7", "fd7a:115c:a1e0::7"}, Interface: "tailscale0", Network: "example.net"}}}
	resp := getConnectivity(t, h)
	if len(resp.Providers) != 1 || len(h.asked) != 1 || h.asked[0] != "probe network.connectivity state" || fake.refreshed != 0 {
		t.Fatalf("%+v %v", resp, h.asked)
	}
	p := resp.Providers[0]
	if p.Read != "ok" || p.State != "connected" || p.ObjectState != "managed" || len(p.Addresses) != 2 || p.Interface != "tailscale0" || p.Network != "example.net" || p.Stale {
		t.Fatalf("%+v", p)
	}
}

// No answer, a failed plugin or a wrong answer type: the provider is listed
// as unavailable, with no state and no address.
func TestConnectivityUnavailable(t *testing.T) {
	for name, set := range map[string]func(*connectivityHost){
		"error":  func(h *connectivityHost) { h.err = errors.New("slow") },
		"failed": func(h *connectivityHost) { h.fakePluginHost.state = pluginhost.StateFailed },
		"type": func(h *connectivityHost) {
			h.answer = pluginhost.ProviderAnswer{Data: pluginhost.DiagnosticState{State: "ready"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newFakePlugins(t)
			fake.m = tailscaleManifest(t)
			h := &connectivityHost{fakePluginHost: fake}
			set(h)
			resp := getConnectivity(t, h)
			if len(resp.Providers) != 1 {
				t.Fatalf("%+v", resp)
			}
			p := resp.Providers[0]
			if p.Read != "unavailable" || p.State != "" || len(p.Addresses) != 0 {
				t.Fatalf("%+v", p)
			}
			if name == "failed" && len(h.asked) != 0 {
				t.Fatal("a failed plugin was asked")
			}
		})
	}
}

// A plugin without the provider, or one that is not active: not listed and
// not asked.
func TestConnectivityNoProvider(t *testing.T) {
	h := &connectivityHost{fakePluginHost: newFakePlugins(t)}
	if resp := getConnectivity(t, h); len(resp.Providers) != 0 || len(h.asked) != 0 {
		t.Fatalf("%+v", resp)
	}
	fake := newFakePlugins(t)
	fake.m = tailscaleManifest(t)
	fake.state = pluginhost.StateInstalled
	h = &connectivityHost{fakePluginHost: fake}
	if resp := getConnectivity(t, h); len(resp.Providers) != 0 || len(h.asked) != 0 {
		t.Fatalf("%+v", resp)
	}
}

// Without a session the route answers 401; without the plugin host 503.
func TestConnectivityAccess(t *testing.T) {
	f, _ := pluginsFixture(t, newFakePlugins(t))
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/connectivity"}), http.StatusUnauthorized, "unauthenticated")
	f, s := pluginsFixture(t, nil)
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/connectivity", session: &s}), http.StatusServiceUnavailable, "plugins_unavailable")
	f, s = pluginsFixture(t, newFakePlugins(t))
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/plugins/connectivity?x=1", session: &s}), http.StatusBadRequest, "")
}
