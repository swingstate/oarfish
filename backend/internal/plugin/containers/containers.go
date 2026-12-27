// Package containers is the plugin Containers (G10.1, ADR 0019): a page with
// the state of the engine Podman. It reads and shows; it changes nothing. It
// never talks to an engine, never runs a program and never reaches the
// privilege broker: it asks the core for one thing, host.object (what the host
// inventory and the ledger say). The installation and the removal of the
// engine are the core's own dialogs beside this page. The core runs it as
// "oarfish plugin containers".
package containers

import (
	"context"
	"errors"
	"regexp"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// ID is the plugin id; the software it is about is the engine Podman.
const ID = "containers"

// Engine is the ref of the engine in the software table.
const Engine = "podman"

// CallObject is the core call that answers what the host holds of the engine.
const CallObject = "host.object"

// Plugin returns the handlers. The plugin keeps no state.
func Plugin(string) sdk.Plugin {
	return sdk.Plugin{
		ID:    ID,
		Views: map[string]sdk.ViewHandler{contract.PointPage + "/engine": page},
	}
}

type object struct {
	State, Version, Unit, Memory string
}

var (
	errCore      = errors.New("containers: the core did not answer")
	objectStates = map[string]bool{"absent": true, "foreign": true, "in_use": true, "managed": true, "drifted": true, "unknown": true}
	reUnitWord   = regexp.MustCompile(`^(active|inactive|failed)$`)
)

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
	v, err := x.Call(ctx, CallObject, map[string]string{"ref": Engine})
	if err != nil {
		return object{}, errCore
	}
	f, err := v.Fields("", []string{"state", "confirmable", "version", "unit", "interface", "memory"}, []string{"state", "confirmable"})
	if err != nil {
		return object{}, errCore
	}
	o := object{State: text(f, "state"), Version: text(f, "version"), Unit: text(f, "unit"), Memory: text(f, "memory")}
	if !objectStates[o.State] {
		return object{}, errCore
	}
	return o, nil
}

func stateBadge(state string) sdk.Element {
	tone := "information"
	switch state {
	case "managed", "in_use":
		tone = "success"
	case "drifted", "unknown":
		tone = "warning"
	}
	return sdk.Status(tone, "plg.containers.object."+state)
}

// page is the page of the plugin: the state of the engine and one sentence
// that says what can be done with it.
func page(ctx context.Context, x *sdk.Exchange) ([]sdk.Element, error) {
	o, err := askObject(ctx, x)
	if err != nil {
		return []sdk.Element{sdk.Empty("plg.containers.unreadable.title", "plg.containers.unreadable.text")}, nil
	}
	out := []sdk.Element{stateBadge(o.State)}
	var rows []sdk.Row
	if o.Version != "" {
		rows = append(rows, sdk.Row{LabelKey: "plg.containers.row.version", Value: o.Version, Mono: true})
	}
	// Podman of Oarfish has no service that runs all the time: "inactive" is its
	// normal state and is not shown as a fault (ADR 0019 A16).
	if reUnitWord.MatchString(o.Unit) && (o.State != "managed" || o.Unit == "failed") {
		rows = append(rows, sdk.Row{LabelKey: "plg.containers.row.service", ValueKey: "plg.containers.service." + o.Unit})
	}
	if o.State == "managed" && (o.Memory == "on" || o.Memory == "off" || o.Memory == "restart") {
		rows = append(rows, sdk.Row{LabelKey: "plg.containers.row.memory", ValueKey: "plg.containers.memory." + o.Memory})
	}
	if len(rows) > 0 {
		out = append(out, sdk.KeyValue(rows...))
	}
	switch o.State {
	case "absent":
		out = append(out, sdk.Text("plg.containers.absent.text"))
	case "managed":
		out = append(out, sdk.Text("plg.containers.managed.text"))
	case "drifted":
		out = append(out, sdk.Notice("warning", "plg.containers.drifted.text"))
	case "unknown":
		out = append(out, sdk.Notice("warning", "plg.containers.unknown.text"))
	default: // foreign, in use
		out = append(out, sdk.Text("plg.containers.foreign.text"))
	}
	return out, nil
}
