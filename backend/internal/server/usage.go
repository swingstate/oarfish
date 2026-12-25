package server

import (
	"net/http"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/usage"
)

// UsageSchemaVersion is the version of GET /api/v1/services/usage.
const UsageSchemaVersion = 1

// UsageReader measures the services. *usage.Reader implements it.
type UsageReader interface {
	Read() (usage.Report, error)
}

// WithUsage enables GET /api/v1/services/usage, the live values of the Activity
// page. Without it the route answers 503.
func WithUsage(u UsageReader) Option { return func(c *config) { c.usage = u } }

type usageUnit struct {
	Name        string   `json:"name"`
	CPUPercent  *float64 `json:"cpu_percent"`
	MemoryBytes *int64   `json:"memory_bytes"`
}

type usageContainer struct {
	ID               string   `json:"id"`
	CPUPercent       *float64 `json:"cpu_percent"`
	MemoryBytes      *int64   `json:"memory_bytes"`
	MemoryLimitBytes *int64   `json:"memory_limit_bytes"`
}

type usageResponse struct {
	SchemaVersion    int         `json:"schema_version"`
	CPUPercent       *float64    `json:"cpu_percent"`
	MemoryUsedBytes  *int64      `json:"memory_used_bytes"`
	MemoryTotalBytes *int64      `json:"memory_total_bytes"`
	MemoryEstimated  bool        `json:"memory_estimated"`
	Units            []usageUnit `json:"units"`
	// Containers: the running containers of Podman (ADR 0019 A16).
	Containers []usageContainer `json:"containers"`
}

func handleUsage(cfg config) func(http.ResponseWriter, *http.Request, *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
		unavailable := apiError{
			Code:     "usage_unavailable",
			Message:  "The load of the services cannot be measured on this system.",
			Recovery: "Oarfish measures services only where systemd runs.",
		}
		if cfg.usage == nil {
			writeError(w, r, http.StatusServiceUnavailable, unavailable)
			return
		}
		rep, err := cfg.usage.Read()
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, unavailable)
			return
		}
		units := make([]usageUnit, len(rep.Units))
		for i, u := range rep.Units {
			units[i] = usageUnit{Name: u.Name, CPUPercent: u.CPUPercent, MemoryBytes: u.MemoryBytes}
		}
		containers := make([]usageContainer, len(rep.Containers))
		for i, c := range rep.Containers {
			containers[i] = usageContainer{ID: c.ID, CPUPercent: c.CPUPercent, MemoryBytes: c.MemoryBytes, MemoryLimitBytes: c.MemoryLimit}
		}
		writeJSON(w, http.StatusOK, usageResponse{
			SchemaVersion: UsageSchemaVersion, CPUPercent: rep.CPUPercent,
			MemoryUsedBytes: rep.MemoryUsedBytes, MemoryTotalBytes: rep.MemoryTotalBytes,
			MemoryEstimated: rep.MemoryEstimated, Units: units, Containers: containers,
		})
	}
}
