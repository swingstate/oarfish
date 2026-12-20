package server

import (
	"context"
	"net/http"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
)

// connectivityContract is the provider contract of the card "Fernzugriff"
// on the page Netzwerk (contract section 11.1).
const connectivityContract = "network.connectivity"

// connectivityEntry is one provider of the card "Fernzugriff": what it
// answered to the request state, or Read "unavailable" when it gave no
// answer (failed, slow, or an answer that did not pass the decoder).
type connectivityEntry struct {
	ID string `json:"id"`
	// Read is ok or unavailable.
	Read        string   `json:"read"`
	State       string   `json:"state,omitempty"`
	ObjectState string   `json:"object_state,omitempty"`
	Addresses   []string `json:"addresses"`
	Interface   string   `json:"interface,omitempty"`
	Network     string   `json:"network,omitempty"`
	Stale       bool     `json:"stale"`
}

type connectivityResponse struct {
	SchemaVersion int                 `json:"schema_version"`
	Providers     []connectivityEntry `json:"providers"`
}

// providesConnectivity: the plugin's manifest names the provider
// network.connectivity.
func providesConnectivity(p pluginhost.Plugin) bool {
	if p.Manifest == nil {
		return false
	}
	for _, c := range p.Manifest.Contributions {
		if c.Point == contract.PointProvider && c.Contract == connectivityContract {
			return true
		}
	}
	return false
}

// connectivity answers GET /api/v1/plugins/connectivity: the state of each
// active or failed plugin that provides network.connectivity, in the order
// of the overview. The page Netzwerk asks once when it opens and again after
// a change of a plugin; nothing asks on a timer. The list comes from memory,
// like GET /api/v1/plugins without fresh, so the request starts no broker
// read; a state answer is kept by the host for its minimum age.
func (a *pluginsAPI) connectivity(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	if _, ok := query(w, r); !ok {
		return
	}
	resp := connectivityResponse{SchemaVersion: PluginsSchemaVersion, Providers: []connectivityEntry{}}
	for _, p := range a.h.Overview(r.Context(), false).Plugins {
		if (p.State != pluginhost.StateActive && p.State != pluginhost.StateFailed) || !providesConnectivity(p) {
			continue
		}
		e := connectivityEntry{ID: p.ID, Read: "unavailable", Addresses: []string{}}
		if p.State == pluginhost.StateActive {
			ctx, cancel := context.WithTimeout(r.Context(), contract.Limits.BudgetOther+time.Second)
			pa, err := a.h.Provider(ctx, p.ID, connectivityContract, "state")
			cancel()
			if s, ok := pa.Data.(pluginhost.ConnectivityState); err == nil && ok {
				e.Read, e.State, e.ObjectState, e.Interface, e.Network, e.Stale = "ok", s.State, s.ObjectState, s.Interface, s.Network, pa.Stale
				e.Addresses = append(e.Addresses, s.Addresses...)
			}
		}
		resp.Providers = append(resp.Providers, e)
	}
	writeJSON(w, http.StatusOK, resp)
}
