package server

import (
	"net/http"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/procs"
)

// ProcessesSchemaVersion is the version of GET /api/v1/processes.
const ProcessesSchemaVersion = 1

// ProcessReader lists the busiest processes. *procs.Reader implements it.
type ProcessReader interface {
	Read() ([]procs.Process, error)
}

// WithProcesses enables GET /api/v1/processes, the card of the page Hardware.
// Without it the route answers 503.
func WithProcesses(p ProcessReader) Option { return func(c *config) { c.processes = p } }

type processRow struct {
	Name        string   `json:"name"`
	CPUPercent  *float64 `json:"cpu_percent"`
	MemoryBytes int64    `json:"memory_bytes"`
}

type processesResponse struct {
	SchemaVersion int          `json:"schema_version"`
	Processes     []processRow `json:"processes"`
}

func handleProcesses(cfg config) func(http.ResponseWriter, *http.Request, *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
		unavailable := apiError{
			Code:     "processes_unavailable",
			Message:  "The processes cannot be read on this system.",
			Recovery: "Try again in a few seconds.",
		}
		if cfg.processes == nil {
			writeError(w, r, http.StatusServiceUnavailable, unavailable)
			return
		}
		list, err := cfg.processes.Read()
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, unavailable)
			return
		}
		rows := make([]processRow, len(list))
		for i, p := range list {
			rows[i] = processRow{Name: p.Name, CPUPercent: p.CPUPercent, MemoryBytes: p.MemoryBytes}
		}
		writeJSON(w, http.StatusOK, processesResponse{SchemaVersion: ProcessesSchemaVersion, Processes: rows})
	}
}
