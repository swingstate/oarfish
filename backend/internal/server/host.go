package server

import (
	"context"
	"net/http"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/host"
)

// HostSource is what GET /api/v1/host needs: the inventory of
// internal/host. *host.Reader implements it.
type HostSource interface {
	Inventory(ctx context.Context) host.Inventory
}

// WithHost enables GET /api/v1/host (ADR 0015 P10 H1, G8.2). Without it the
// route answers 503 host_unavailable.
func WithHost(h HostSource) Option { return func(c *config) { c.host = h } }

// hostDeadline bounds one answer. The reads are bounded themselves; a kind
// that is not ready in time is unknown in this answer, and its read goes on.
const hostDeadline = 8 * time.Second

// handleHost answers the inventory: read-only, GET only, at most
// host.MaxFacts facts per kind, no host name, user name or address.
func handleHost(cfg config) func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
		if cfg.host == nil {
			writeError(w, r, http.StatusServiceUnavailable, apiError{
				Code:     "host_unavailable",
				Message:  "The host inventory is not available in this build.",
				Recovery: "Restart Oarfish.",
			})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), hostDeadline)
		defer cancel()
		writeJSON(w, http.StatusOK, cfg.host.Inventory(ctx))
	}
}
