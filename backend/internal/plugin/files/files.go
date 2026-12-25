// Package files is the plugin Files (ADR 0017 A4). It is the switch for the page
// Dateien: the page, its dialogs and every access are the core's own, and the
// root side refuses them while this plugin is off. The core shows its own page
// in the place of the view below, so this process normally never starts. It
// reads nothing and keeps no state.
package files

import (
	"context"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
)

// ID is the plugin id.
const ID = "files"

// Plugin returns the handlers.
func Plugin(string) sdk.Plugin {
	return sdk.Plugin{
		ID:    ID,
		Views: map[string]sdk.ViewHandler{contract.PointPage + "/manager": page},
	}
}

func page(context.Context, *sdk.Exchange) ([]sdk.Element, error) {
	return []sdk.Element{sdk.Notice("information", "plg.files.page.text")}, nil
}
