// What the listed containers use, for the card of the Dashboard (ADR 0019
// A14): memory and processor, read once together with the list. It is best
// effort: without it the list is the same, only without the two numbers.
package main

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	usageDeadline = 5 * time.Second
	maxMemoryKiB  = 1 << 40
	maxCPUPercent = 100 * 1024
)

type usage struct {
	memoryKiB  int64
	cpuPercent int
}

// addUsage puts the numbers on the running rows of Podman. An app with parts
// counts them all.
func (h packageHost) addUsage(ctx context.Context, rows []containerRow) {
	ctx, cancel := context.WithTimeout(ctx, usageDeadline)
	defer cancel()
	out, code, err := h.run(ctx, podmanTool, []string{"stats", "--no-stream", "--no-trunc", "--format", "json"})
	if err != nil || code != 0 {
		return
	}
	used := parseStats(out)
	for i := range rows {
		var sum usage
		for _, id := range rows[i].allIDs() {
			sum.memoryKiB += used[id].memoryKiB
			sum.cpuPercent += used[id].cpuPercent
		}
		rows[i].MemoryKiB = sum.memoryKiB
		rows[i].CPUPercent = min(sum.cpuPercent, maxCPUPercent)
	}
}

// parseStats reads "podman stats --format json": the memory as "1.2MB / 4GB"
// (decimal units) and the processor as "0.50%". What has another form counts
// as nothing.
func parseStats(out []byte) map[string]usage {
	var in []struct {
		ID  string `json:"id"`
		CPU string `json:"cpu_percent"`
		Mem string `json:"mem_usage"`
	}
	used := map[string]usage{}
	if len(out) > maxContainerOutput || json.Unmarshal(out, &in) != nil {
		return used
	}
	for _, c := range in {
		if !reContainerID.MatchString(c.ID) {
			continue
		}
		var u usage
		first, _, _ := strings.Cut(c.Mem, "/")
		u.memoryKiB = kib(strings.TrimSpace(first))
		if v, err := strconv.ParseFloat(strings.TrimSuffix(c.CPU, "%"), 64); err == nil && v > 0 && v <= maxCPUPercent {
			u.cpuPercent = int(math.Round(v))
		}
		used[c.ID] = u
	}
	return used
}

// kib is a size such as "950kB" or "1.234GB" in KiB, 0 when it is none.
func kib(s string) int64 {
	for _, unit := range []struct {
		suffix string
		bytes  float64
	}{{"kB", 1e3}, {"MB", 1e6}, {"GB", 1e9}, {"TB", 1e12}, {"B", 1}} {
		if number, ok := strings.CutSuffix(s, unit.suffix); ok {
			v, err := strconv.ParseFloat(number, 64)
			if err != nil || v < 0 || v*unit.bytes/1024 > maxMemoryKiB {
				return 0
			}
			return int64(v * unit.bytes / 1024)
		}
	}
	return 0
}
