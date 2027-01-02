// containers.inspect and containers.logs (ADR 0019 C4, A21; ORB-CNT-003,
// -004): what one container is set up with, and the end of what it wrote. Both
// name a container by an id of a list made a moment before. Of an inspection
// only the members below are read: no environment, command, entry point or
// label. A bind mount names its folder of the hardware (A31). A log is masked before it leaves this program and
// is shown to a person in the administration mode only, because it may hold a
// secret that no rule knows.

package main

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/containerview"
)

const (
	opContainersInspect = "containers.inspect"
	opContainersLogs    = "containers.logs"
	// containers.recover finishes an update a power cut left open (A22).
	opContainersRecover = "containers.recover"

	maxExitCode = 255
	maxRestarts = 1 << 20

	// What is read of the end of a log.
	maxLogRead = 128 << 10
)

// reANSI are the control sequences a terminal would act on.
var reANSI = regexp.MustCompile("\x1b(\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(\x07|\x1b\\\\))")

// listed says whether an engine still has the container.
func (h packageHost) listed(ctx context.Context, engine, id string) string {
	rows, _, refusal := h.listContainers(ctx, engine)
	switch {
	case refusal != refusalNone:
		return refusal
	case !slices.ContainsFunc(rows, func(r containerRow) bool { return r.ID == id }):
		return refusalContainerGone
	}
	return refusalNone
}

func word(s string, of []string) string {
	if slices.Contains(of, s) {
		return s
	}
	return ""
}

// parseInspect reads "inspect --type container", the same form from both
// engines in the members that are read here.
func parseInspect(out []byte) (*containerview.Details, error) {
	var in []struct {
		RestartCount int `json:"RestartCount"`
		State        struct {
			Running   bool   `json:"Running"`
			ExitCode  int    `json:"ExitCode"`
			StartedAt string `json:"StartedAt"`
			Health    *struct {
				Status string `json:"Status"`
			} `json:"Health"`
		} `json:"State"`
		HostConfig struct {
			Memory        int64  `json:"Memory"`
			NetworkMode   string `json:"NetworkMode"`
			RestartPolicy struct {
				Name string `json:"Name"`
			} `json:"RestartPolicy"`
		} `json:"HostConfig"`
		NetworkSettings struct {
			Networks map[string]json.RawMessage `json:"Networks"`
			Ports    map[string][]struct {
				HostPort string `json:"HostPort"`
			} `json:"Ports"`
		} `json:"NetworkSettings"`
		Mounts []struct {
			Type        string `json:"Type"`
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
	}
	if len(out) > maxContainerOutput || json.Unmarshal(out, &in) != nil || len(in) != 1 {
		return nil, errEngineOutput
	}
	c := in[0]
	d := &containerview.Details{
		Restart:  word(c.HostConfig.RestartPolicy.Name, containerview.RestartWords),
		Restarts: min(max(c.RestartCount, 0), maxRestarts),
	}
	if c.State.Health != nil {
		d.Health = word(c.State.Health.Status, containerview.HealthWords)
	}
	if c.State.Running {
		if t, err := time.Parse(time.RFC3339Nano, c.State.StartedAt); err == nil && t.Year() > 2000 {
			d.Started = t.UTC().Format(time.RFC3339)
		}
	} else {
		d.ExitCode = min(max(c.State.ExitCode, 0), maxExitCode)
	}
	// "container:<id>" names another container, which the page does not need.
	mode, _, _ := strings.Cut(c.HostConfig.NetworkMode, ":")
	d.Network = engineText(mode, containerview.MaxWord)
	for name := range c.NetworkSettings.Networks {
		d.Networks = append(d.Networks, engineText(name, containerview.MaxWord))
	}
	slices.Sort(d.Networks)
	d.Networks = d.Networks[:min(len(d.Networks), containerview.MaxNetworks)]
	for key, hosts := range c.NetworkSettings.Ports {
		number, proto, _ := strings.Cut(key, "/")
		p, err := strconv.Atoi(number)
		if err != nil || p < 1 || p > 65535 || proto != "tcp" && proto != "udp" && proto != "sctp" {
			continue
		}
		port := containerview.Port{Port: p, Proto: proto}
		for _, h := range hosts {
			if n, err := strconv.Atoi(h.HostPort); err == nil && n > 0 && n <= 65535 {
				port.Host = n
				break
			}
		}
		d.Ports = append(d.Ports, port)
	}
	slices.SortFunc(d.Ports, func(a, b containerview.Port) int {
		if a.Port != b.Port {
			return a.Port - b.Port
		}
		return strings.Compare(a.Proto, b.Proto)
	})
	d.Ports = d.Ports[:min(len(d.Ports), containerview.MaxPorts)]
	for _, m := range c.Mounts[:min(len(c.Mounts), containerview.MaxMounts)] {
		kind := word(m.Type, containerview.MountKinds)
		if kind == "" {
			continue
		}
		mount := containerview.Mount{Kind: kind, Path: engineText(m.Destination, containerview.MaxPath), Write: m.RW}
		// A volume lies in the engine's own folders, which help nobody.
		if kind == "bind" {
			mount.Source = engineText(m.Source, containerview.MaxPath)
		}
		d.Mounts = append(d.Mounts, mount)
	}
	if c.HostConfig.Memory > 0 {
		d.MemoryLimitKiB = min(c.HostConfig.Memory/1024, maxSizeKiB)
	}
	return d, nil
}

// inspectContainer answers the settings of one container.
func (h packageHost) inspectContainer(ctx context.Context, engine, id string) (*containerview.Details, string) {
	if refusal := h.listed(ctx, engine, id); refusal != refusalNone {
		return nil, refusal
	}
	tool, _ := engineTool(engine)
	out, code, err := h.run(ctx, tool, []string{"inspect", "--type", "container", id})
	if err != nil || code != 0 {
		return nil, refusalEngineFailed
	}
	d, err := parseInspect(out)
	if err != nil {
		return nil, refusalEngineOutput
	}
	if engine == engineDocker {
		h.dockerUsage(ctx, id, d)
	}
	return d, refusalNone
}

// dockerUsage adds what a running container of Docker uses now, as far as
// Docker says it.
func (h packageHost) dockerUsage(ctx context.Context, id string, d *containerview.Details) {
	out, code, err := h.run(ctx, dockerTool, []string{"stats", "--no-stream", "--format", "{{.CPUPerc}};{{.MemUsage}}", id})
	if err != nil || code != 0 || len(out) > maxContainerOutput || d.Started == "" {
		return
	}
	cpu, memory, _ := strings.Cut(strings.TrimSpace(string(out)), ";")
	used, _, _ := strings.Cut(memory, "/")
	if p, err := strconv.ParseFloat(strings.TrimSuffix(cpu, "%"), 64); err == nil && p >= 0 {
		n := int(min(p+0.5, maxCPUPercent))
		d.CPUPercent = &n
	}
	d.MemoryKiB = binaryKiB(strings.TrimSpace(used))
}

// binaryKiB reads a size such as "12.3MiB"; another form is 0.
func binaryKiB(s string) int64 {
	for _, u := range []struct {
		name string
		kib  float64
	}{{"GiB", 1 << 20}, {"MiB", 1 << 10}, {"KiB", 1}, {"B", 1.0 / 1024}} {
		if v, ok := strings.CutSuffix(s, u.name); ok {
			n, err := strconv.ParseFloat(v, 64)
			if err != nil || n < 0 || n*u.kib > maxSizeKiB {
				return 0
			}
			return int64(n * u.kib)
		}
	}
	return 0
}

// containerEnd answers the last lines a container wrote, masked.
func (h packageHost) containerEnd(ctx context.Context, engine, id string, lines int) (*containerview.Log, string) {
	if refusal := h.listed(ctx, engine, id); refusal != refusalNone {
		return nil, refusal
	}
	tool, _ := engineTool(engine)
	if h.logs == nil {
		return nil, refusalEngineFailed
	}
	out, cut, code, err := h.logs(ctx, tool, []string{"logs", "--timestamps", "--tail", strconv.Itoa(lines), id})
	if err != nil || code != 0 {
		return nil, refusalEngineFailed
	}
	return logEnd(out, cut), refusalNone
}

// logEnd masks the text as a whole, so that a key block over several lines is
// seen, and keeps the newest lines that fit.
func logEnd(out []byte, cut bool) *containerview.Log {
	text := strings.ToValidUTF8(string(out), "�")
	// The first line of a cut output is half a line: a value in it could have
	// lost the name that masks it.
	if cut {
		_, text, _ = strings.Cut(text, "\n")
	}
	text = reANSI.ReplaceAllString(text, "")
	text, hidden := maskMessage(text)
	l := &containerview.Log{Lines: []string{}, Cut: cut, Masked: hidden}
	all := strings.Split(strings.TrimRight(text, "\n"), "\n")
	room := containerview.MaxEncoded
	first := len(all)
	for i := len(all) - 1; i >= 0; i-- {
		all[i] = engineText(strings.ReplaceAll(all[i], "\t", "    "), containerview.MaxLine)
		encoded, err := json.Marshal(all[i])
		if err != nil || room < len(encoded)+1 {
			l.Cut = true
			break
		}
		room -= len(encoded) + 1
		first = i
	}
	if kept := all[first:]; len(kept) > 1 || len(kept) == 1 && kept[0] != "" {
		l.Lines = kept
	}
	return l
}
