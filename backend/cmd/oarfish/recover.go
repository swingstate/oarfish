package main

import (
	"context"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// recoverWaits: the engine's user may not be up yet right after a start of the
// hardware, so the root side is asked again as long as something is open.
var recoverWaits = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// recoverApps asks the root side to finish an app update that was stopped by a
// power cut (ADR 0019 A22). It answers success when nothing is open; accepted
// and busy are asked about again; any other answer ends it, such as an
// extension that is not active.
func recoverApps(ctx context.Context, recover func(context.Context, string) brokerclient.Code, waits []time.Duration, newID func() string) {
	for _, wait := range waits {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		switch recover(ctx, newID()) {
		case brokerclient.CodeAccepted, brokerclient.CodeBusy, brokerclient.CodeOSBusy:
		default:
			return
		}
	}
}
