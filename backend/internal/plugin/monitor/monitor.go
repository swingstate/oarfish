// Package monitor is the plugin Überwachung (ADR 0031). It is the switch for
// the scheduler of the core and the page under Erweiterungen: the page, its
// dialogs and every check are the core's own, and the scheduler runs only
// while this plugin is on. The core shows its own page in the place of the
// view below, so this process normally never starts. It reads nothing and
// keeps no state; the state of the checks lies in the core (monitor.json).
package monitor

import (
	"context"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
)

// ID is the plugin id.
const ID = "monitor"

// Plugin returns the handlers.
func Plugin(string) sdk.Plugin {
	return sdk.Plugin{
		ID:    ID,
		Views: map[string]sdk.ViewHandler{contract.PointPage + "/overview": page},
	}
}

func page(context.Context, *sdk.Exchange) ([]sdk.Element, error) {
	return []sdk.Element{sdk.Notice("information", "plg.monitor.page.text")}, nil
}
