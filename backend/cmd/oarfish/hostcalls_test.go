package main

import (
	"context"
	"slices"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/hostobject"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/tailscale"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

type emptyInventory struct{}

func (emptyInventory) Inventory(context.Context) host.Inventory { return host.Inventory{} }

type callBroker struct{ code brokerclient.Code }

func (callBroker) Available() bool { return true }
func (callBroker) HostLedger(context.Context, string) ([]brokerclient.LedgerRow, brokerclient.Code) {
	return nil, brokerclient.CodeSuccess
}
func (b callBroker) TailscaleStatus(context.Context, string) (brokerclient.TailscaleStatus, brokerclient.Code) {
	return brokerclient.TailscaleStatus{State: "Running", Addresses: []string{}, Health: []string{}}, b.code
}
func (callBroker) TailscaleUse(context.Context, string, string, string) brokerclient.Answer {
	return brokerclient.Answer{Code: brokerclient.CodeInternal}
}

// The plugin's two calls are the core's, both read only, and host.object
// answers only for software the asking plugin's manifest names.
func TestHostCalls(t *testing.T) {
	if callHostObject != tailscale.CallObject || callTailscaleStatus != tailscale.CallStatus {
		t.Fatal("the names of the calls differ")
	}
	objects := hostobject.New(hostobject.Config{Broker: callBroker{code: brokerclient.CodeSuccess}, Inventory: emptyInventory{},
		Table: host.Product, NewCID: newCorrelationID})
	calls := hostCalls(objects, func(id string) []string {
		if id == tailscale.ID {
			return []string{host.RefTailscale}
		}
		return nil
	})
	b, ok := manifest.BuiltinFiles(tailscale.ID)
	if !ok || len(b.Manifest) == 0 {
		t.Fatal("no manifest")
	}
	// Sign-in and control are the core's: the plugin has no call for them.
	if len(calls) != 2 {
		t.Errorf("%d calls", len(calls))
	}
	for name, c := range calls {
		if c.Changing {
			t.Errorf("%s changes something", name)
		}
	}
	for _, c := range []struct {
		call string
		args map[string]string
		want string
	}{
		{callHostObject, map[string]string{"ref": "tailscale"}, "host.read:network"},
		{callHostObject, map[string]string{"ref": "demo-fake"}, ""},
		{callHostObject, map[string]string{"ref": "tailscale", "x": "y"}, ""},
		{callHostObject, map[string]string{}, ""},
		{callTailscaleStatus, map[string]string{}, "tailscale.read"},
		{callTailscaleStatus, map[string]string{"ref": "x"}, ""},
	} {
		capability, ok := calls[c.call].Capability(c.args)
		if ok != (c.want != "") || ok && capability != c.want {
			t.Errorf("%s %v: %q %v", c.call, c.args, capability, ok)
		}
	}
	if !calls[callTailscaleStatus].Privileged || calls[callHostObject].Privileged {
		t.Error("privileged")
	}
	ctx := context.Background()
	args := map[string]string{"ref": "tailscale"}
	if _, code := calls[callHostObject].Run(ctx, pluginhost.CallEnv{Plugin: "probe"}, args); code != pluginhost.CallBadRequest {
		t.Errorf("another plugin: %q", code)
	}
	data, code := calls[callHostObject].Run(ctx, pluginhost.CallEnv{Plugin: "tailscale"}, args)
	m, _ := data.(map[string]any)
	if code != "" || len(m) != 5 || m["confirmable"] != false {
		t.Fatalf("%q %v", code, data)
	}
	data, code = calls[callTailscaleStatus].Run(ctx, pluginhost.CallEnv{Plugin: "tailscale"}, nil)
	m, _ = data.(map[string]any)
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if code != "" || !slices.Equal(keys, []string{"addresses", "code", "health", "node", "state", "tailnet", "version"}) {
		t.Fatalf("%q %v", code, data)
	}
	refused := hostCalls(hostobject.New(hostobject.Config{Broker: callBroker{code: brokerclient.CodeTailscaleCLIFailed},
		Inventory: emptyInventory{}, Table: host.Product, NewCID: newCorrelationID}), nil)
	data, code = refused[callTailscaleStatus].Run(ctx, pluginhost.CallEnv{}, nil)
	if m, _ = data.(map[string]any); code != "" || len(m) != 1 || m["code"] != "tailscale_cli_failed" {
		t.Fatalf("%q %v", code, data)
	}
}

func (callBroker) TailscaleAdopt(context.Context, string, string, string) brokerclient.Answer {
	return brokerclient.Answer{Code: brokerclient.CodeInternal}
}
