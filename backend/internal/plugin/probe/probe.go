// Package probe is the example plugin of ORB-PLG-010 and ADR 0015 (open
// question 08): a small diagnostic plugin that changes nothing on the
// system. It exercises every extension point of contract version 1 (a page,
// a section on the page Gerät, a dashboard card, a settings section, the
// diagnostic provider contract and actions on a service and on a network
// interface) and shows 14 of
// the 16 elements of table C-4; link_external and progress are exercised by
// tests only (D-C124 item 2a). Its page has two views (start, elements). Its
// settings form stores one harmless name (at most 33 bytes, far below
// state.max_bytes) in its own state directory, written only on a change. The core runs it as "oarfish plugin probe"
// (cmd/oarfish, G8.3).
package probe

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// ID is the plugin id; Version is the manifest's version.
const (
	ID      = "probe"
	Version = "0.2.0"
)

// Manifest returns the manifest file (embedded in the manifest package, so
// that the core reads it without importing this package).
func Manifest() []byte {
	b, _ := manifest.BuiltinFiles(ID)
	return b.Manifest
}

// Texts returns the locale files, de.json and en.json.
func Texts() fs.FS {
	b, _ := manifest.BuiltinFiles(ID)
	return b.Texts
}

// labelFile is the one file of the state directory.
const labelFile = "label"

// Plugin returns the handlers. stateDir is the plugin's state directory
// (systemd's STATE_DIRECTORY); "" makes the settings form fail.
func Plugin(stateDir string) sdk.Plugin {
	p := &plugin{stateDir: stateDir}
	return sdk.Plugin{
		ID: ID,
		Views: map[string]sdk.ViewHandler{
			contract.PointPage + "/start":               p.start,
			contract.PointSection + "/device":           p.device,
			contract.PointDashboardCard + "/card":       p.card,
			contract.PointSettingsSection + "/settings": p.settings,
			contract.PointPage + "/elements":            p.elements,
			contract.PointPage + "/service":             p.service, // the view of an object action
			contract.PointPage + "/interface":           p.iface,   // the view of an object action
		},
		Actions: map[string]sdk.ActionHandler{
			"ping":       p.ping,
			"save_label": p.saveLabel,
		},
		Providers: map[string]sdk.ProviderHandler{
			"diagnostic.probe/state": p.state,
		},
	}
}

type plugin struct{ stateDir string }

func facts() sdk.Element {
	return sdk.KeyValue(
		sdk.Row{LabelKey: "plg.probe.row.version", Value: Version, Mono: true},
		sdk.Row{LabelKey: "plg.probe.row.protocol", Value: strconv.Itoa(sdk.ProtocolVersion), Mono: true},
		sdk.Row{LabelKey: "plg.probe.row.contract", Value: strconv.Itoa(contract.Version) + "." + strconv.Itoa(contract.Revision), Mono: true},
	)
}

// memory asks the core for the system summary (one call, capability
// system.read) and turns it into a meter; a refused call becomes a notice.
func memory(ctx context.Context, x *sdk.Exchange) sdk.Element {
	v, err := x.Call(ctx, "system.summary", nil)
	if err != nil {
		return sdk.Notice("warning", "plg.probe.notice.no_summary")
	}
	f, err := v.Fields("", []string{"memory_used_ratio"}, []string{"memory_used_ratio"})
	if err != nil || f["memory_used_ratio"].Kind != strictjson.Number {
		return sdk.Notice("warning", "plg.probe.notice.no_summary")
	}
	r, err := strconv.ParseFloat(f["memory_used_ratio"].Num, 64)
	if err != nil || math.IsNaN(r) || r < 0 || r > 1 {
		return sdk.Notice("warning", "plg.probe.notice.no_summary")
	}
	level := "ok"
	switch {
	case r >= 0.95:
		level = "critical"
	case r >= 0.8:
		level = "relevant"
	}
	return sdk.Meter(r, "plg.probe.meter.memory", level, strconv.Itoa(int(math.Round(r*100)))+" %")
}

var shown = []string{"text", "status", "key_value", "table", "meter", "notice", "empty", "group", "action", "form", "plan", "output", "value_copy", "link_internal"}

func (p *plugin) start(ctx context.Context, x *sdk.Exchange) ([]sdk.Element, error) {
	return []sdk.Element{
		sdk.Status("information", "plg.probe.status.ready"),
		sdk.Text("plg.probe.start.intro"),
		facts(),
		memory(ctx, x),
		sdk.LinkView("plg.probe.link.elements", "elements"),
		sdk.Action("ping", "plg.probe.action.ping", "default", nil),
	}, nil
}

// elements is the second view of the page: the element table and the
// elements the first view does not show.
func (p *plugin) elements(_ context.Context, x *sdk.Exchange) ([]sdk.Element, error) {
	rows := []sdk.TableRow{}
	for _, e := range shown {
		rows = append(rows, sdk.TableRow{Cells: []sdk.Cell{{Data: e}, {Key: "plg.probe.cell.shown"}}})
	}
	for _, e := range []string{"link_external", "progress"} {
		rows = append(rows, sdk.TableRow{Cells: []sdk.Cell{{Data: e}, {Key: "plg.probe.cell.tests"}}})
	}
	return []sdk.Element{
		sdk.Group("plg.probe.group.elements",
			sdk.Table([]string{"plg.probe.col.element", "plg.probe.col.state"}, rows...),
			sdk.ValueCopy("plg.probe.row.request", x.Request.CID),
			sdk.Output("probe "+Version+"\nprotocol "+strconv.Itoa(sdk.ProtocolVersion)),
			sdk.Plan(sdk.PlanLine{Kind: "data", TextKey: "plg.probe.plan.ping", Data: "probe"}),
			sdk.Empty("plg.probe.empty.title", "plg.probe.empty.description"),
		),
		sdk.LinkView("plg.probe.link.start", "start"),
	}, nil
}

func (p *plugin) device(context.Context, *sdk.Exchange) ([]sdk.Element, error) {
	return []sdk.Element{
		sdk.Status("information", "plg.probe.status.ready"),
		facts(),
		sdk.LinkView("plg.probe.link.page", "start"),
	}, nil
}

func (p *plugin) card(context.Context, *sdk.Exchange) ([]sdk.Element, error) {
	return []sdk.Element{
		sdk.Status("information", "plg.probe.status.ready"),
		facts(),
		sdk.LinkView("plg.probe.link.page", "start"),
	}, nil
}

func (p *plugin) settings(context.Context, *sdk.Exchange) ([]sdk.Element, error) {
	row := sdk.Row{LabelKey: "plg.probe.row.label", ValueKey: "plg.probe.value.none"}
	if l, ok := p.label(); ok {
		row = sdk.Row{LabelKey: "plg.probe.row.label", Value: l, Mono: true}
	}
	return []sdk.Element{
		sdk.Text("plg.probe.settings.intro"),
		sdk.KeyValue(row),
		sdk.Form("save_label", "plg.probe.form.save", sdk.Field{
			Name: "label", Kind: "text", LabelKey: "plg.probe.field.label", HelpKey: "plg.probe.field.label_help",
			Required: true, MaxLength: 32, PatternID: "simple_name",
		}),
		sdk.Notice("information", "plg.probe.notice.harmless"),
	}, nil
}

// service and iface are the views of the object actions: they show the
// reference the core handed over, as data.
func (p *plugin) service(_ context.Context, x *sdk.Exchange) ([]sdk.Element, error) {
	return objectView(x, "service", "plg.probe.service.intro", "plg.probe.row.unit")
}

func (p *plugin) iface(_ context.Context, x *sdk.Exchange) ([]sdk.Element, error) {
	return objectView(x, "network.interface", "plg.probe.interface.intro", "plg.probe.row.interface")
}

func objectView(x *sdk.Exchange, object, intro, row string) ([]sdk.Element, error) {
	ref := x.Request.Args["ref"]
	if x.Request.Args["object"] != object || ref == "" {
		return nil, errors.New("probe: no object")
	}
	return []sdk.Element{
		sdk.Text(intro),
		sdk.KeyValue(sdk.Row{LabelKey: row, Value: ref, Mono: true}),
	}, nil
}

func (p *plugin) ping(context.Context, *sdk.Exchange, map[string]string) ([]sdk.Element, error) {
	return []sdk.Element{
		sdk.Notice("success", "plg.probe.notice.pong"),
		sdk.Output("pong " + Version),
	}, nil
}

// saveLabel stores the name in the state directory. The plugin checks the
// value itself as well: the core's check of the form is not its only one.
func (p *plugin) saveLabel(_ context.Context, _ *sdk.Exchange, args map[string]string) ([]sdk.Element, error) {
	l := args["label"]
	if len(args) != 1 || !contract.Patterns["simple_name"].MatchString(l) || len(l) > 32 || p.stateDir == "" {
		return nil, errors.New("probe: label refused")
	}
	if old, ok := p.label(); ok && old == l {
		return []sdk.Element{sdk.Notice("success", "plg.probe.notice.saved")}, nil // written only on a change
	}
	tmp := filepath.Join(p.stateDir, labelFile+".new")
	if err := os.WriteFile(tmp, []byte(l+"\n"), 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, filepath.Join(p.stateDir, labelFile)); err != nil {
		return nil, err
	}
	return []sdk.Element{sdk.Notice("success", "plg.probe.notice.saved")}, nil
}

func (p *plugin) label() (string, bool) {
	if p.stateDir == "" {
		return "", false
	}
	b, err := os.ReadFile(filepath.Join(p.stateDir, labelFile))
	if err != nil || len(b) > 64 {
		return "", false
	}
	l := strings.TrimSuffix(string(b), "\n")
	return l, contract.Patterns["simple_name"].MatchString(l)
}

func (p *plugin) state(context.Context, *sdk.Exchange) (map[string]any, error) {
	return map[string]any{"state": "ready", "version": Version}, nil
}
