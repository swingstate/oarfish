// Package publish is the plugin Veröffentlichen (ADR 0030; PUB2): the page
// reached from Erweiterungen and the compact view of the state of publishing.
// The page itself is the core's own, like the page Apps (D-C193); this process
// answers the compact view. It reads and shows; it changes nothing. It never
// talks to the proxy or the login, never runs a program and never reaches the
// privilege broker: it asks the core for one thing, publish.status (the state
// the root side reads). The core runs it as "oarfish plugin publish".
package publish

import (
	"context"
	"errors"
	"strconv"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// ID is the plugin id.
const ID = "publish"

// CallStatus is the core call that answers the state of publishing.
const CallStatus = "publish.status"

// Plugin returns the handlers. The plugin keeps no state.
func Plugin(string) sdk.Plugin {
	return sdk.Plugin{
		ID: ID,
		Views: map[string]sdk.ViewHandler{
			contract.PointPage + "/start": page,
		},
	}
}

var errCore = errors.New("publish: the core did not answer")

// state is the answer of publish.status, as far as the view shows it.
type state struct {
	Setup, Second, Off, Pending bool
	Base, User                  string
	ProxyRunning, ProxyPinned   bool
	LoginRunning, LoginPinned   bool
	Apps                        int
	Code                        string
}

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

func flag(f map[string]*strictjson.Value, name string) bool {
	v, ok := f[name]
	if !ok {
		return false
	}
	b, err := v.Flag("")
	return err == nil && b
}

// component reads one of the two hidden containers.
func component(v *strictjson.Value) (running, pinned bool, ok bool) {
	if v == nil {
		return false, false, false
	}
	f, err := v.Fields("", []string{"running", "pinned"}, []string{"running", "pinned"})
	if err != nil {
		return false, false, false
	}
	r, err1 := f["running"].Flag("")
	p, err2 := f["pinned"].Flag("")
	return err1 == nil && r, err2 == nil && p, err1 == nil && err2 == nil
}

func askStatus(ctx context.Context, x *sdk.Exchange) (state, error) {
	v, err := x.Call(ctx, CallStatus, nil)
	if err != nil {
		return state{}, errCore
	}
	names := []string{"code", "setup", "base", "user", "second", "off", "pending", "proxy", "login", "apps"}
	f, err := v.Fields("", names, []string{"setup", "second", "off", "pending", "proxy", "login", "apps"})
	if err != nil {
		return state{}, errCore
	}
	s := state{Code: text(f, "code"), Setup: flag(f, "setup"), Second: flag(f, "second"), Off: flag(f, "off"),
		Pending: flag(f, "pending"), Base: text(f, "base"), User: text(f, "user")}
	if s.Code != "" {
		return s, nil // a refusal of the read: nothing is guessed
	}
	var ok bool
	if s.ProxyRunning, s.ProxyPinned, ok = component(f["proxy"]); !ok {
		return state{}, errCore
	}
	if s.LoginRunning, s.LoginPinned, ok = component(f["login"]); !ok {
		return state{}, errCore
	}
	apps, err := f["apps"].List("", 64)
	if err != nil {
		return state{}, errCore
	}
	s.Apps = len(apps)
	if s.Setup && (s.Base == "" || s.User == "") {
		return state{}, errCore
	}
	return s, nil
}

func componentRow(label string, running, pinned bool) sdk.Row {
	word := "plg.publish.component.stopped"
	if running {
		word = "plg.publish.component.running"
	}
	if running && !pinned {
		word = "plg.publish.component.update"
	}
	return sdk.Row{LabelKey: label, ValueKey: word}
}

// page is the compact view of the plugin: the state of publishing as the root
// side read it. The page of V8 with every action is the core's own beside it.
func page(ctx context.Context, x *sdk.Exchange) ([]sdk.Element, error) {
	s, err := askStatus(ctx, x)
	if err != nil {
		return []sdk.Element{sdk.Empty("plg.publish.unreadable.title", "plg.publish.unreadable.text")}, nil
	}
	if s.Code != "" {
		return []sdk.Element{sdk.Empty("plg.publish.unreadable.title", "plg.publish.unreadable.text")}, nil
	}
	if !s.Setup {
		return []sdk.Element{sdk.Status("neutral", "plg.publish.state.not_setup")}, nil
	}
	badge := sdk.Status("success", "plg.publish.state.on")
	out := []sdk.Element{badge}
	if s.Off {
		out[0] = sdk.Status("warning", "plg.publish.state.off")
		out = append(out, sdk.Notice("warning", "plg.publish.notice.off"))
	}
	second := "plg.publish.second.off"
	if s.Second {
		second = "plg.publish.second.on"
	} else if s.Pending {
		second = "plg.publish.second.pending"
	}
	rows := []sdk.Row{
		{LabelKey: "plg.publish.row.base", Value: s.Base, Mono: true},
		{LabelKey: "plg.publish.row.user", Value: s.User, Mono: true},
		{LabelKey: "plg.publish.row.second", ValueKey: second},
		componentRow("plg.publish.row.proxy", s.ProxyRunning, s.ProxyPinned),
		componentRow("plg.publish.row.login", s.LoginRunning, s.LoginPinned),
	}
	out = append(out, sdk.KeyValue(rows...))
	if s.Apps > 0 {
		out = append(out, sdk.KeyValue(sdk.Row{LabelKey: "plg.publish.row.apps", Value: strconv.Itoa(s.Apps)}))
	}
	if s.Setup && !s.Off && (!s.ProxyPinned || !s.LoginPinned) && (s.ProxyRunning || s.LoginRunning) {
		out = append(out, sdk.Notice("warning", "plg.publish.notice.update"))
	}
	return out, nil
}
