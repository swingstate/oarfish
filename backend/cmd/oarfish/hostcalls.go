package main

import (
	"context"
	"slices"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/hostobject"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// The core calls of G9.1 (ADR 0016 T2, T4): what a plugin may ask about an
// object of the host, and the state of Tailscale. Both only read.
const (
	callHostObject      = "host.object"
	callTailscaleStatus = "tailscale.status"
)

// hostCalls builds them; software answers the refs a plugin's manifest names.
func hostCalls(objects *hostobject.Source, software func(plugin string) []string) map[string]pluginhost.Call {
	return map[string]pluginhost.Call{
		callHostObject: {
			Capability: func(args map[string]string) (string, bool) {
				for _, s := range host.Product {
					if len(args) == 1 && args["ref"] == s.Ref {
						return "host.read:" + string(s.Domain), true
					}
				}
				return "", false
			},
			Family: "host.read",
			Run: func(ctx context.Context, env pluginhost.CallEnv, args map[string]string) (any, string) {
				if !slices.Contains(software(env.Plugin), args["ref"]) {
					return nil, pluginhost.CallBadRequest
				}
				o, ok := objects.Object(ctx, args["ref"])
				if !ok {
					return nil, pluginhost.CallBadRequest
				}
				answer := map[string]any{"state": o.State, "confirmable": o.Confirmable, "version": o.Version,
					"unit": o.Unit, "interface": o.Interface}
				if o.Memory != "" {
					answer["memory"] = o.Memory
				}
				return answer, ""
			},
		},
		callTailscaleStatus: {
			Capability: func(args map[string]string) (string, bool) { return "tailscale.read", len(args) == 0 },
			Family:     "tailscale.read",
			Privileged: true,
			Run: func(ctx context.Context, _ pluginhost.CallEnv, _ map[string]string) (any, string) {
				st, code := objects.Status(ctx)
				if code != brokerclient.CodeSuccess {
					return map[string]any{"code": string(code)}, ""
				}
				answer := map[string]any{"code": string(code), "state": st.State, "tailnet": st.Tailnet, "node": st.Node,
					"addresses": st.Addresses, "version": st.Version, "health": st.Health}
				if st.Offline {
					answer["offline"] = true
				}
				return answer, ""
			},
		},
	}
}
