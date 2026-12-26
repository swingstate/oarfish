// Package procs lists the programs that use the most processor time and memory
// right now, for the page Hardware and the tab Prozesse of the page Aktivität
// (ORB-PRC-001, D-C153, D-C163). It reads /proc/stat and /proc/<pid>/stat; for
// the tab also the user id and the control group of the processes it answers,
// and the user names of /etc/passwd. Never a command line or an environment.
// It needs no root, starts no program and stores nothing on disk; one earlier
// reading stays in memory to turn processor time into a load.
package procs

import (
	"cmp"
	"errors"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/metrics/parse"
	"github.com/swingstate/oarfish/backend/internal/platform/source"
	"github.com/swingstate/oarfish/backend/internal/unitname"
)

const (
	// Top is how many programs are answered.
	Top = 5
	// MostBusy is how many processes Busiest takes by each of the two
	// measures, so that the list can be sorted by either.
	MostBusy = 15
	// Limits for untrusted or unexpected input.
	maxPIDs = 4000
	maxFile = 4 << 10
	maxName = 32
	// A reading younger than minAge is answered again; one older than maxAge
	// is too old to compute a load from.
	minAge = time.Second
	maxAge = 30 * time.Second
)

// Process is one program. CPUPercent is its share of all processors since the
// earlier reading, nil without one.
type Process struct {
	PID         int
	Name        string
	CPUPercent  *float64
	MemoryBytes int64
}

// Detail is a process with its user and what it belongs to.
type Detail struct {
	Process
	// User is the name of /etc/passwd, the number when there is none, or ""
	// when the process ended meanwhile.
	User string
	// Kind is "service", "container", "session" or "" (anything else); Unit is
	// the service, for Kind "service" only.
	Kind, Unit string
}

type id struct {
	pid   int
	start uint64
}

// Reader measures the processes. It is safe for concurrent use.
type Reader struct {
	fsys     fs.FS
	pageSize int64
	now      func() time.Time

	mu    sync.Mutex
	at    time.Time
	ticks map[id]uint64
	total uint64
	last  []Process
}

// New returns a Reader on fsys (source.Host() in production).
func New(fsys fs.FS, pageSize int, now func() time.Time) *Reader {
	return &Reader{fsys: fsys, pageSize: int64(pageSize), now: now}
}

var errUnreadable = errors.New("procs: /proc cannot be read")

// Read returns the Top processes, the busiest first.
func (r *Reader) Read() ([]Process, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.measure()
	if err != nil {
		return nil, err
	}
	return all[:min(Top, len(all))], nil
}

// Busiest returns the MostBusy processes by processor and by memory, each of
// them once and the busiest first, and how many processes there are.
func (r *Reader) Busiest() ([]Detail, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.measure()
	if err != nil {
		return nil, 0, err
	}
	byMemory := slices.Clone(all)
	slices.SortStableFunc(byMemory, func(a, b Process) int { return cmp.Compare(b.MemoryBytes, a.MemoryBytes) })
	wanted := map[int]bool{}
	for i := range min(MostBusy, len(all)) {
		wanted[all[i].PID], wanted[byMemory[i].PID] = true, true
	}
	users := r.users()
	out := []Detail{}
	for _, p := range all {
		if !wanted[p.PID] {
			continue
		}
		d := Detail{Process: p, User: r.userOf(p.PID, users)}
		d.Kind, d.Unit = r.ownerOf(p.PID)
		out = append(out, d)
	}
	return out, len(all), nil
}

// users reads /etc/passwd: user id to name.
func (r *Reader) users() map[string]string {
	names := map[string]string{}
	data, err := source.ReadFile(r.fsys, "etc/passwd", 256<<10)
	if err != nil {
		return names
	}
	for line := range strings.Lines(string(data)) {
		f := strings.SplitN(line, ":", 4)
		if len(f) == 4 {
			if _, seen := names[f[2]]; !seen {
				names[f[2]] = source.Clean(f[0], maxName)
			}
		}
	}
	return names
}

// userOf is the user a process runs as (the effective user id).
func (r *Reader) userOf(pid int, names map[string]string) string {
	data, err := source.ReadFile(r.fsys, path.Join("proc", strconv.Itoa(pid), "status"), 16<<10)
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) >= 3 && f[0] == "Uid:" {
			if _, err := strconv.ParseUint(f[2], 10, 32); err != nil {
				return ""
			}
			if n := names[f[2]]; n != "" {
				return n
			}
			return f[2]
		}
	}
	return ""
}

// ownerOf says what a process belongs to, from its control group.
func (r *Reader) ownerOf(pid int) (kind, unit string) {
	data, err := source.ReadFile(r.fsys, path.Join("proc", strconv.Itoa(pid), "cgroup"), maxFile)
	if err != nil {
		return "", ""
	}
	for line := range strings.Lines(string(data)) {
		group, ok := strings.CutPrefix(strings.TrimSpace(line), "0::")
		if !ok {
			continue
		}
		switch {
		case strings.Contains(group, "libpod-") || strings.Contains(group, "/docker-"):
			return "container", ""
		case strings.HasPrefix(group, "/user.slice/"):
			return "session", ""
		}
		parts := strings.Split(group, "/")
		for i := len(parts) - 1; i >= 0; i-- {
			if strings.HasSuffix(parts[i], ".service") && unitname.Valid(parts[i]) {
				return "service", parts[i]
			}
		}
	}
	return "", ""
}

// measure returns every process, the busiest first. The caller holds r.mu.
func (r *Reader) measure() ([]Process, error) {
	now := r.now()
	if r.last != nil && now.Sub(r.at) >= 0 && now.Sub(r.at) < minAge {
		return r.last, nil
	}
	stat, err := source.ReadFile(r.fsys, "proc/stat", 64<<10)
	if err != nil {
		return nil, errUnreadable
	}
	st, ok := parse.ParseStat(stat)
	if !ok {
		return nil, errUnreadable
	}
	entries, err := fs.ReadDir(r.fsys, "proc")
	if err != nil {
		return nil, errUnreadable
	}
	comparable := r.ticks != nil && now.Sub(r.at) >= 0 && now.Sub(r.at) <= maxAge && st.Total > r.total
	ticks := map[id]uint64{}
	all := []Process{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 || len(ticks) >= maxPIDs {
			continue
		}
		data, err := source.ReadFile(r.fsys, path.Join("proc", e.Name(), "stat"), maxFile)
		if err != nil {
			continue // it ended meanwhile
		}
		name, used, start, pages, ok := parseStat(string(data))
		// Kernel threads have no memory of their own and are left out.
		if !ok || pages <= 0 {
			continue
		}
		key := id{pid, start}
		ticks[key] = used
		p := Process{PID: pid, Name: name, MemoryBytes: pages * r.pageSize}
		if comparable {
			share := 0.0
			if before, seen := r.ticks[key]; seen && used >= before {
				share = min(float64(used-before)/float64(st.Total-r.total)*100, 100)
			}
			share = float64(int(share*10+0.5)) / 10
			p.CPUPercent = &share
		}
		all = append(all, p)
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.CPUPercent != nil && b.CPUPercent != nil && *a.CPUPercent != *b.CPUPercent {
			return *a.CPUPercent > *b.CPUPercent
		}
		return a.MemoryBytes > b.MemoryBytes
	})
	r.at, r.ticks, r.total, r.last = now, ticks, st.Total, all
	if !comparable {
		r.last = nil // the next call measures again at once
	}
	return all, nil
}

// parseStat reads the name, the processor ticks (user and system), the start
// time and the resident pages of /proc/<pid>/stat. The name stands in
// brackets and may itself hold spaces and brackets.
func parseStat(s string) (name string, used, start uint64, pages int64, ok bool) {
	open, shut := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || shut < open {
		return
	}
	name = source.Clean(s[open+1:shut], maxName)
	f := strings.Fields(s[shut+1:])
	// f[0] is field 3 of proc(5).
	if name == "" || len(f) < 22 {
		return
	}
	user, e1 := strconv.ParseUint(f[11], 10, 64)
	system, e2 := strconv.ParseUint(f[12], 10, 64)
	start, e3 := strconv.ParseUint(f[19], 10, 64)
	pages, e4 := strconv.ParseInt(f[21], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || pages > 1<<32 {
		return
	}
	return name, user + system, start, pages, true
}
