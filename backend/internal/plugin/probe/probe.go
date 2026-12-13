// Package probe is the example plugin of ORB-PLG-010 and ADR 0015 (open
// question 08): a small diagnostic plugin that reads nothing and changes
// nothing. It contributes a page (view start) and a dashboard card (view
// card). In G8.1 it is exercised by tests only; the entry "oarfish plugin
// <id>" that runs it as its own process comes with G8.3.
package probe

import (
	"context"
	"embed"
	"io/fs"
	"strconv"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
)

// ID is the plugin id; Version is the manifest's version.
const (
	ID      = "probe"
	Version = "0.1.0"
)

//go:embed files/manifest.json files/de.json files/en.json
var files embed.FS

// Manifest returns the manifest file.
func Manifest() []byte {
	b, _ := files.ReadFile("files/manifest.json")
	return b
}

// Texts returns the locale files, de.json and en.json.
func Texts() fs.FS {
	sub, _ := fs.Sub(files, "files")
	return sub
}

// Plugin returns the handlers.
func Plugin() sdk.Plugin {
	return sdk.Plugin{
		ID: ID,
		Views: map[string]sdk.ViewHandler{
			contract.PointPage + "/start":         start,
			contract.PointDashboardCard + "/card": card,
		},
	}
}

func facts() sdk.Element {
	return sdk.KeyValue(
		sdk.Row{LabelKey: "plg.probe.row.version", Value: Version, Mono: true},
		sdk.Row{LabelKey: "plg.probe.row.protocol", Value: strconv.Itoa(sdk.ProtocolVersion), Mono: true},
		sdk.Row{LabelKey: "plg.probe.row.contract", Value: strconv.Itoa(contract.Version) + "." + strconv.Itoa(contract.Revision), Mono: true},
	)
}

func start(context.Context, *sdk.Exchange) ([]sdk.Element, error) {
	return []sdk.Element{
		sdk.Status("information", "plg.probe.status.ready"),
		sdk.Text("plg.probe.start.intro"),
		facts(),
	}, nil
}

func card(context.Context, *sdk.Exchange) ([]sdk.Element, error) {
	return []sdk.Element{
		sdk.Status("information", "plg.probe.status.ready"),
		facts(),
		sdk.LinkView("plg.probe.link.page", "start"),
	}, nil
}
