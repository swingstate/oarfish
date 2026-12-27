package server

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// WifiReader reads the names of the connected wireless networks.
type WifiReader interface {
	Wifi(ctx context.Context, cid string) ([]brokerclient.WifiNetwork, brokerclient.Code)
}

// wifiKept is how long an answer is used again: each read starts a root worker.
const wifiKept = 30 * time.Second

// WithWifi adds the name of the network on the network page (ORB-NET-002).
func WithWifi(r WifiReader, newID func() string) Option {
	return func(c *config) { c.wifi = &wifiCache{reader: r, newID: newID, now: time.Now} }
}

type wifiCache struct {
	reader WifiReader
	newID  func() string
	now    func() time.Time

	mu   sync.Mutex
	list []brokerclient.WifiNetwork
	at   time.Time
}

// read answers the list, empty when it cannot be read: the page then shows no
// name, which is all it can do.
func (c *wifiCache) read(ctx context.Context) []brokerclient.WifiNetwork {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && c.now().Sub(c.at) < wifiKept {
		return c.list
	}
	list, code := c.reader.Wifi(ctx, c.newID())
	if code != brokerclient.CodeSuccess || list == nil {
		return []brokerclient.WifiNetwork{}
	}
	c.list, c.at = list, c.now()
	return list
}

type wifiResponse struct {
	SchemaVersion int                        `json:"schema_version"`
	Networks      []brokerclient.WifiNetwork `json:"networks"`
}

// wifiHandler answers GET /api/v1/network/wifi.
func wifiHandler(cfg config) func(http.ResponseWriter, *http.Request, *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
		out := wifiResponse{SchemaVersion: 1, Networks: []brokerclient.WifiNetwork{}}
		if cfg.wifi != nil {
			out.Networks = cfg.wifi.read(r.Context())
		}
		writeJSON(w, http.StatusOK, out)
	}
}
