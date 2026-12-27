package server

import (
	"errors"
	"net/http"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/procs"
)

// ProcessesSchemaVersion is the version of GET /api/v1/processes.
const ProcessesSchemaVersion = 1

// ProcessReader lists the busiest processes. *procs.Reader implements it.
type ProcessReader interface {
	Read() ([]procs.Process, error)
	Busiest() ([]procs.Detail, int, error)
}

// WithProcesses enables GET /api/v1/processes, the card of the page Hardware,
// and GET /api/v1/processes/all, the tab of the page Aktivität. Without it they
// answer 503.
func WithProcesses(p ProcessReader) Option { return func(c *config) { c.processes = p } }

var errNoProcesses = errors.New("no process reader")

var errProcessesUnavailable = apiError{
	Code:     "processes_unavailable",
	Message:  "The processes cannot be read on this system.",
	Recovery: "Try again in a few seconds.",
}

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
		if cfg.processes == nil {
			writeError(w, r, http.StatusServiceUnavailable, errProcessesUnavailable)
			return
		}
		list, err := cfg.processes.Read()
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, errProcessesUnavailable)
			return
		}
		rows := make([]processRow, len(list))
		for i, p := range list {
			rows[i] = processRow{Name: p.Name, CPUPercent: p.CPUPercent, MemoryBytes: p.MemoryBytes}
		}
		writeJSON(w, http.StatusOK, processesResponse{SchemaVersion: ProcessesSchemaVersion, Processes: rows})
	}
}

type processDetailRow struct {
	PID         int      `json:"pid"`
	Name        string   `json:"name"`
	User        string   `json:"user"`
	Kind        string   `json:"kind"`
	Unit        string   `json:"unit"`
	CPUPercent  *float64 `json:"cpu_percent"`
	MemoryBytes int64    `json:"memory_bytes"`
}

type processListResponse struct {
	SchemaVersion int                `json:"schema_version"`
	Total         int                `json:"total"`
	Processes     []processDetailRow `json:"processes"`
}

func handleProcessList(cfg config) func(http.ResponseWriter, *http.Request, *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
		var list []procs.Detail
		var total int
		err := errNoProcesses
		if cfg.processes != nil {
			list, total, err = cfg.processes.Busiest()
		}
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, errProcessesUnavailable)
			return
		}
		rows := make([]processDetailRow, len(list))
		for i, p := range list {
			rows[i] = processDetailRow{PID: p.PID, Name: p.Name, User: p.User, Kind: p.Kind, Unit: p.Unit, CPUPercent: p.CPUPercent, MemoryBytes: p.MemoryBytes}
		}
		writeJSON(w, http.StatusOK, processListResponse{SchemaVersion: ProcessesSchemaVersion, Total: total, Processes: rows})
	}
}
