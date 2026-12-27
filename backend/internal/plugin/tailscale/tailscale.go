// Package tailscale is the plugin Tailscale (G9.1, ADR 0016): a section on the
// page Netzwerk, a dashboard card and the provider network.connectivity. It
// reads and shows; it changes nothing. It never talks to the daemon, never
// runs a program and never reaches the privilege broker: it asks the core for
// two things, host.object (what the host inventory and the ledger say) and
// tailscale.status (the daemon's state, read by a worker of the root side
// only after the person confirmed the use). The core runs it as "oarfish
// plugin tailscale".
package tailscale

import (
	"context"
	"errors"
	"net/netip"
	"regexp"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// ID is the plugin id and the ref of the software.
const ID = "tailscale"

// The names of the core calls.
const (
	CallObject = "host.object"
	CallStatus = "tailscale.status"
)

// Plugin returns the handlers. The plugin keeps no state, so the state
// directory every plugin gets is not used.
func Plugin(string) sdk.Plugin {
	return sdk.Plugin{
		ID: ID,
		Views: map[string]sdk.ViewHandler{
			contract.PointSection + "/network":    section,
			contract.PointDashboardCard + "/card": card,
		},
		Providers: map[string]sdk.ProviderHandler{
			"network.connectivity/state":  providerState,
			"network.connectivity/claims": providerClaims,
		},
	}
}

// object is the answer of host.object.
type object struct {
	State, Version, Unit, Interface string
	Confirmable                     bool
}

var errCore = errors.New("tailscale: the core did not answer")

var objectStates = map[string]bool{"absent": true, "foreign": true, "in_use": true, "managed": true, "drifted": true, "unknown": true}

func text(f map[string]*strictjson.Value, name string) string {
	v, ok := f[name]
	if !ok {
		return ""
	}
	s, err := v.Text("")
	if err != nil {
		return ""
	}
	return s
}

func askObject(ctx context.Context, x *sdk.Exchange) (object, error) {
	v, err := x.Call(ctx, CallObject, map[string]string{"ref": ID})
	if err != nil {
		return object{}, errCore
	}
	f, err := v.Fields("", []string{"state", "confirmable", "version", "unit", "interface"}, []string{"state", "confirmable"})
	if err != nil {
		return object{}, errCore
	}
	o := object{State: text(f, "state"), Version: text(f, "version"), Unit: text(f, "unit"), Interface: text(f, "interface")}
	o.Confirmable, err = f["confirmable"].Flag("")
	if err != nil || !objectStates[o.State] {
		return object{}, errCore
	}
	return o, nil
}

// readable: the daemon is read only for an object the ledger holds (a gone
// program answers tailscale_not_installed).
func (o object) readable() bool {
	return o.State == "in_use" || o.State == "managed" || o.State == "drifted"
}

// status is the answer of tailscale.status.
type status struct {
	Code, State, Tailnet, Node, Version string
	Addresses, Health                   []string
	Offline                             bool
}

func list(v *strictjson.Value) []string {
	if v == nil || v.Kind != strictjson.Array {
		return nil
	}
	var out []string
	for _, item := range v.Items {
		if s, err := item.Text(""); err == nil && s != "" && len(out) < 4 {
			out = append(out, s)
		}
	}
	return out
}

func askStatus(ctx context.Context, x *sdk.Exchange) status {
	v, err := x.Call(ctx, CallStatus, nil)
	if err != nil {
		return status{Code: "unreadable"}
	}
	names := []string{"code", "state", "tailnet", "node", "addresses", "version", "health", "offline"}
	f, err := v.Fields("", names, []string{"code"})
	if err != nil {
		return status{Code: "unreadable"}
	}
	s := status{Code: text(f, "code"), State: text(f, "state"), Tailnet: text(f, "tailnet"), Node: text(f, "node"),
		Version: text(f, "version"), Addresses: list(f["addresses"]), Health: list(f["health"])}
	if v := f["offline"]; v != nil {
		if s.Offline, err = v.Flag(""); err != nil {
			return status{Code: "unreadable"}
		}
	}
	for _, a := range s.Addresses {
		if _, err := netip.ParseAddr(a); err != nil {
			return status{Code: "unreadable"}
		}
	}
	return s
}

// connection maps the daemon's word to the state of contract 11.1.
func connection(word string) string {
	switch word {
	case "Stopped":
		return "stopped"
	case "NeedsLogin":
		return "needs_login"
	case "Starting", "NeedsMachineAuth":
		return "connecting"
	case "Running":
		return "connected"
	}
	return "error" // NoState, InUseOtherUser and anything else
}

var tones = map[string]string{"connected": "success", "connecting": "information", "stopped": "information", "needs_login": "warning", "error": "critical"}

func stateBadge(state string) sdk.Element {
	return sdk.Status(tones[state], "plg.tailscale.state."+state)
}

func objectBadge(state string) sdk.Element {
	tone := "information"
	switch state {
	case "drifted", "unknown":
		tone = "warning"
	}
	return sdk.Status(tone, "plg.tailscale.object."+state)
}

var errorTexts = map[string]string{
	"tailscale_daemon_unreachable": "plg.tailscale.error.daemon_unreachable",
	"tailscale_output_invalid":     "plg.tailscale.error.output_invalid",
	"tailscale_cli_failed":         "plg.tailscale.error.cli_failed",
	"tailscale_not_installed":      "plg.tailscale.error.not_installed",
	"busy":                         "plg.tailscale.error.busy",
	"rate_limited":                 "plg.tailscale.error.busy",
}

func failed(code string) []sdk.Element {
	key, ok := errorTexts[code]
	if !ok {
		key = "plg.tailscale.unreadable.text"
	}
	if code == "busy" || code == "rate_limited" {
		return []sdk.Element{sdk.Notice("information", key)}
	}
	return []sdk.Element{stateBadge("error"), sdk.Notice("warning", key)}
}

func row(label, value string) sdk.Row {
	return sdk.Row{LabelKey: "plg.tailscale.row." + label, Value: value, Mono: true}
}

var reUnitWord = regexp.MustCompile(`^(active|inactive|failed)$`)

// inventoryRows are the facts of the host inventory: nothing of them was read
// from the daemon.
func inventoryRows(o object) []sdk.Row {
	var rows []sdk.Row
	if o.Version != "" {
		rows = append(rows, row("version", o.Version))
	}
	if reUnitWord.MatchString(o.Unit) {
		rows = append(rows, sdk.Row{LabelKey: "plg.tailscale.row.service", ValueKey: "plg.tailscale.service." + o.Unit})
	}
	if o.Interface != "" {
		rows = append(rows, row("interface", o.Interface))
	}
	return rows
}

func unreadable() []sdk.Element {
	return []sdk.Element{sdk.Empty("plg.tailscale.unreadable.title", "plg.tailscale.unreadable.text")}
}

// section is the section of the page Netzwerk.
func section(ctx context.Context, x *sdk.Exchange) ([]sdk.Element, error) {
	o, err := askObject(ctx, x)
	if err != nil {
		return unreadable(), nil
	}
	out := []sdk.Element{objectBadge(o.State)}
	switch {
	case o.State == "absent":
		return append(out, sdk.Text("plg.tailscale.absent.text")), nil
	case o.State == "unknown":
		return append(out, sdk.Notice("warning", "plg.tailscale.unknown.text")), nil
	case o.readable():
		s := askStatus(ctx, x)
		if s.Code != "success" {
			out = append(out, failed(s.Code)...)
		} else {
			out = append(out, live(s)...)
		}
	default: // foreign, or drifted without a program
		if rows := inventoryRows(o); len(rows) > 0 {
			out = append(out, sdk.KeyValue(rows...))
		}
	}
	switch {
	case o.State == "foreign" && o.Confirmable:
		out = append(out, sdk.Text("plg.tailscale.foreign.text"))
	case o.State == "foreign":
		out = append(out, sdk.Notice("information", "plg.tailscale.foreign.unusable"))
	case o.State == "in_use":
		out = append(out, sdk.Text("plg.tailscale.in_use.text"))
	case o.State == "drifted":
		out = append(out, sdk.Notice("warning", "plg.tailscale.drifted.text"))
	}
	return out, nil
}

// stateOf is the connection state of an answer: a daemon that runs without the
// tailnet seeing it is not connected.
func stateOf(s status) string {
	if s.Offline {
		return "error"
	}
	return connection(s.State)
}

// live is what the daemon answered, without the addresses and the name of the
// interface: the page shows them in the same tab (D-C156).
func live(s status) []sdk.Element {
	state := stateOf(s)
	out := []sdk.Element{stateBadge(state)}
	if s.Offline {
		out = append(out, sdk.Notice("warning", "plg.tailscale.offline.text"))
	}
	if s.State == "NeedsMachineAuth" {
		out = append(out, sdk.Notice("information", "plg.tailscale.approval.text"))
	}
	var rows []sdk.Row
	for _, f := range []struct{ label, value string }{{"network", s.Tailnet}, {"node", s.Node}} {
		if f.value != "" {
			rows = append(rows, row(f.label, f.value))
		}
	}
	if s.Version != "" {
		rows = append(rows, row("version", s.Version))
	}
	if len(rows) > 0 {
		out = append(out, sdk.KeyValue(rows...))
	}
	if notes := healthNotes(s); len(notes) > 0 {
		out = append(out, sdk.Group("plg.tailscale.health.title", notes...))
	}
	return out
}

// The notes of Tailscale that have a German sentence of their own, by their
// exact words. Any other note is shown as Tailscale wrote it.
var healthTexts = map[string]string{
	"Some peers are advertising routes but --accept-routes is false": "plg.tailscale.health.routes",
}

// healthNotes leaves out the note that only repeats the state "Gestoppt".
func healthNotes(s status) []sdk.Element {
	notes := make([]sdk.Element, 0, len(s.Health))
	for _, h := range s.Health {
		switch key, known := healthTexts[h]; {
		case h == "Tailscale is stopped." && stateOf(s) == "stopped":
		case known:
			notes = append(notes, sdk.Text(key))
		default:
			notes = append(notes, sdk.TextData(h))
		}
	}
	return notes
}

// card is the dashboard card: state, first address and version. No name of
// the network and no action (ORB-DASH-007).
func card(ctx context.Context, x *sdk.Exchange) ([]sdk.Element, error) {
	link := sdk.LinkPage("plg.tailscale.link.network", "network")
	o, err := askObject(ctx, x)
	if err != nil {
		return append(unreadable(), link), nil
	}
	if !o.readable() {
		return []sdk.Element{objectBadge(o.State), link}, nil
	}
	s := askStatus(ctx, x)
	if s.Code != "success" {
		return []sdk.Element{stateBadge("error"), link}, nil
	}
	out := []sdk.Element{stateBadge(stateOf(s))}
	var rows []sdk.Row
	if len(s.Addresses) > 0 {
		rows = append(rows, row("address", s.Addresses[0]))
	}
	if s.Version != "" {
		rows = append(rows, row("version", s.Version))
	}
	if len(rows) > 0 {
		out = append(out, sdk.KeyValue(rows...))
	}
	return append(out, link), nil
}

// reading is what both requests of the provider need. An object that is not
// read has no connection state: its word is error, its object state says why.
func reading(ctx context.Context, x *sdk.Exchange) (object, status, string, error) {
	o, err := askObject(ctx, x)
	if err != nil || o.State == "unknown" {
		return object{}, status{}, "", errCore
	}
	if o.State == "absent" {
		return o, status{}, "not_installed", nil
	}
	if !o.readable() {
		return o, status{}, "error", nil
	}
	s := askStatus(ctx, x)
	if s.Code != "success" {
		return o, status{}, "error", nil
	}
	return o, s, stateOf(s), nil
}

func providerState(ctx context.Context, x *sdk.Exchange) (map[string]any, error) {
	o, s, state, err := reading(ctx, x)
	if err != nil {
		return nil, err
	}
	addresses := s.Addresses
	if addresses == nil {
		addresses = []string{}
	}
	return map[string]any{"state": state, "object_state": o.State, "addresses": addresses, "interface": o.Interface, "network": s.Tailnet}, nil
}

// providerClaims: the node's own addresses, no default route, no name
// resolution, no firewall rule (ADR 0016 T4, T8).
func providerClaims(ctx context.Context, x *sdk.Exchange) (map[string]any, error) {
	o, s, _, err := reading(ctx, x)
	if err != nil {
		return nil, err
	}
	prefixes := []string{}
	for _, a := range s.Addresses {
		ip, err := netip.ParseAddr(a)
		if err != nil {
			return nil, errCore
		}
		prefixes = append(prefixes, netip.PrefixFrom(ip, ip.BitLen()).String())
	}
	return map[string]any{"interface": o.Interface, "prefixes": prefixes, "default_route": "no", "dns": "no", "firewall": "no"}, nil
}
