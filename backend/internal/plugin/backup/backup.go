// Package backup is the plugin Backup (ADR 0022). Its page says what a backup
// holds and what it does not; the password dialog and the download are the
// core's own, beside this page. It reads nothing and keeps no state. The core
// runs it as "oarfish plugin backup".
package backup

import (
	"context"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
)

// ID is the plugin id.
const ID = "backup"

// Plugin returns the handlers.
func Plugin(string) sdk.Plugin {
	return sdk.Plugin{
		ID:    ID,
		Views: map[string]sdk.ViewHandler{contract.PointPage + "/save": page},
	}
}

// page names what is not saved, where the backup is made (ORB-BAK-009).
func page(context.Context, *sdk.Exchange) ([]sdk.Element, error) {
	return []sdk.Element{sdk.Notice("information", "plg.backup.apps.text")}, nil
}
