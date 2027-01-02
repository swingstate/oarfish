// Package containerview holds what containers.inspect and containers.logs
// answer (ADR 0019 A21), with the bounds that the worker keeps and that the
// broker and the service check again. Every text in it is an engine's or a
// container's and untrusted.
package containerview

import (
	"encoding/json"
	"slices"
	"time"
	"unicode"
)

const (
	MaxPorts    = 16
	MaxMounts   = 16
	MaxNetworks = 8
	MaxPath     = 200
	MaxWord     = 32

	// MaxLines of a log, MaxLine runes of one, MaxEncoded bytes of all of
	// them as JSON.
	MaxLines   = 500
	MaxLine    = 500
	MaxEncoded = 64 << 10
)

// LineCounts are the closed choices of the number of lines of a log.
var LineCounts = []int{100, 500}

// The words that are shown; another word of an engine is left out.
var (
	HealthWords  = []string{"healthy", "unhealthy", "starting"}
	RestartWords = []string{"no", "always", "unless-stopped", "on-failure"}
	MountKinds   = []string{"bind", "volume", "tmpfs"}
	protocols    = []string{"tcp", "udp", "sctp"}
)

// Details is one container as its settings say.
type Details struct {
	// Health: healthy, unhealthy, starting, or "" without a health check.
	Health   string `json:"health,omitempty"`
	Restart  string `json:"restart,omitempty"`
	Restarts int    `json:"restarts,omitempty"`
	ExitCode int    `json:"exit_code,omitempty"`
	Started  string `json:"started,omitempty"`
	// Network is the kind of network, Networks the named ones.
	Network  string   `json:"network,omitempty"`
	Networks []string `json:"networks,omitempty"`
	Ports    []Port   `json:"ports,omitempty"`
	Mounts   []Mount  `json:"mounts,omitempty"`
	// MemoryLimitKiB is 0 without a limit.
	MemoryLimitKiB int64 `json:"memory_limit_kib,omitempty"`
	// What Docker's container uses now; Podman's is in the list.
	MemoryKiB  int64 `json:"memory_kib,omitempty"`
	CPUPercent *int  `json:"cpu_percent,omitempty"`
}

// Port is a port inside the container; Host is 0 when it is not published.
type Port struct {
	Port  int    `json:"port"`
	Proto string `json:"proto"`
	Host  int    `json:"host,omitempty"`
}

// Mount is a folder as the container sees it. Source is the folder of the
// hardware behind a bind mount (A31); an engine's own volume has none.
type Mount struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Source string `json:"source,omitempty"`
	Write  bool   `json:"write"`
}

// Log is the end of what a container wrote.
type Log struct {
	Lines []string `json:"lines"`
	// Cut: older lines did not fit.
	Cut bool `json:"cut,omitempty"`
	// Masked: at least one value was taken out.
	Masked bool `json:"masked,omitempty"`
}

// text says whether s is printable and at most max runes long.
func text(s string, max int) bool {
	n := 0
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
		n++
	}
	return n <= max
}

func optional(s string, of []string) bool { return s == "" || slices.Contains(of, s) }

// Valid says whether d keeps the bounds. A nil is not valid.
func (d *Details) Valid() bool {
	if d == nil || !optional(d.Health, HealthWords) || !optional(d.Restart, RestartWords) || d.Restarts < 0 || d.ExitCode < 0 ||
		!text(d.Network, MaxWord) || len(d.Networks) > MaxNetworks || len(d.Ports) > MaxPorts || len(d.Mounts) > MaxMounts ||
		d.MemoryLimitKiB < 0 || d.MemoryKiB < 0 || d.CPUPercent != nil && *d.CPUPercent < 0 {
		return false
	}
	if _, err := time.Parse(time.RFC3339, d.Started); d.Started != "" && err != nil {
		return false
	}
	port := func(n int) bool { return n > 0 && n <= 65535 }
	return !slices.ContainsFunc(d.Networks, func(n string) bool { return !text(n, MaxWord) }) &&
		!slices.ContainsFunc(d.Ports, func(p Port) bool {
			return !port(p.Port) || !slices.Contains(protocols, p.Proto) || p.Host != 0 && !port(p.Host)
		}) &&
		!slices.ContainsFunc(d.Mounts, func(m Mount) bool {
			return !slices.Contains(MountKinds, m.Kind) || !text(m.Path, MaxPath) || !text(m.Source, MaxPath) || m.Source != "" && m.Kind != "bind"
		})
}

// Valid says whether l keeps the bounds. A nil is not valid.
func (l *Log) Valid() bool {
	if l == nil || l.Lines == nil || len(l.Lines) > MaxLines {
		return false
	}
	size := 0
	for _, line := range l.Lines {
		b, err := json.Marshal(line)
		if err != nil || !text(line, MaxLine) {
			return false
		}
		size += len(b) + 1
	}
	return size <= MaxEncoded
}
