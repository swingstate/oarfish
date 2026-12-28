// Package usage measures what each systemd service uses right now: processor
// time and memory. It reads only the control group tree, /proc/<pid>/status,
// /proc/stat and /proc/meminfo, needs no root and starts no program. It keeps
// one earlier reading in memory to turn processor time into a load.
package usage

import (
	"errors"
	"io/fs"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/platform/source"
)

const (
	root = "sys/fs/cgroup"
	// Limits for untrusted or unexpected input.
	maxDepth      = 6
	maxUnits      = 1000
	maxContainers = 128
	maxProcs      = 2000
	maxFile       = 64 << 10
	// A reading younger than minAge is answered again; one older than maxAge
	// is too old to compute a load from.
	minAge = time.Second
	maxAge = 30 * time.Second
)

// Unit is one service. A nil value means it could not be measured.
type Unit struct {
	Name string
	// CPUPercent is the share of all processors since the earlier reading.
	CPUPercent  *float64
	MemoryBytes *int64
}

// Container is one running container of Podman, by its id. A nil value means it
// could not be measured, a nil limit that there is none.
type Container struct {
	ID          string
	CPUPercent  *float64
	MemoryBytes *int64
	MemoryLimit *int64
}

// Report is one reading.
type Report struct {
	CPUPercent       *float64
	MemoryUsedBytes  *int64
	MemoryTotalBytes *int64
	// MemoryEstimated says that at least one service value is added up from
	// its processes alone, because the kernel does not count memory per group
	// (Raspberry Pi OS by default). Pages that forked processes share count
	// once per process then.
	MemoryEstimated bool
	Units           []Unit
	Containers      []Container
}

type sample struct {
	at          time.Time
	units       map[string]uint64 // processor time in microseconds
	busy, total uint64            // ticks of /proc/stat
}

// Reader measures the services. It is safe for concurrent use.
type Reader struct {
	fsys fs.FS
	now  func() time.Time
	cpus func() int

	mu   sync.Mutex
	prev *sample
	last Report
}

// New returns a Reader on fsys, rooted at "/". cpus is the number of processors.
func New(fsys fs.FS, cpus int, now func() time.Time) *Reader {
	return &Reader{fsys: fsys, now: now, cpus: func() int { return max(cpus, 1) }}
}

// ErrUnavailable is returned where there is no control group tree.
var ErrUnavailable = errors.New("usage cannot be measured on this system")

// Read returns the usage now. Loads are nil on the first reading.
func (r *Reader) Read() (Report, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if r.prev != nil && now.Sub(r.prev.at) < minAge {
		return r.last, nil
	}
	dirs := r.unitDirs()
	if len(dirs) == 0 {
		return Report{}, ErrUnavailable
	}
	cur := &sample{at: now, units: map[string]uint64{}}
	rep := Report{}
	var elapsed time.Duration
	if r.prev != nil && now.Sub(r.prev.at) <= maxAge {
		elapsed = now.Sub(r.prev.at)
	}
	load := func(name, dir string) *float64 {
		usec, ok := r.value(dir+"/cpu.stat", "usage_usec")
		if !ok {
			return nil
		}
		cur.units[name] = usec
		before, ok := r.earlier(name)
		if !ok || elapsed <= 0 || usec < before {
			return nil
		}
		p := percent(float64(usec-before), float64(elapsed.Microseconds())*float64(r.cpus()))
		return &p
	}
	for _, dir := range r.containerDirs() {
		id := reContainer.FindStringSubmatch(path.Base(dir))[1]
		c := Container{ID: id, CPUPercent: load(id, dir)}
		if b, _, ok := r.memory(dir); ok {
			c.MemoryBytes = &b
		}
		// "max", no limit, is no number.
		if b, ok := r.number(dir + "/memory.max"); ok && b > 0 {
			c.MemoryLimit = &b
		}
		rep.Containers = append(rep.Containers, c)
	}
	for _, dir := range dirs {
		u := Unit{Name: path.Base(dir)}
		u.CPUPercent = load(u.Name, dir)
		if b, estimated, ok := r.memory(dir); ok {
			u.MemoryBytes = &b
			rep.MemoryEstimated = rep.MemoryEstimated || estimated
		}
		rep.Units = append(rep.Units, u)
	}
	var ok bool
	if cur.busy, cur.total, ok = r.stat(); ok && elapsed > 0 && cur.total > r.prev.total && cur.busy >= r.prev.busy {
		p := percent(float64(cur.busy-r.prev.busy), float64(cur.total-r.prev.total))
		rep.CPUPercent = &p
	}
	if total, ok := r.kib("proc/meminfo", "MemTotal:"); ok {
		rep.MemoryTotalBytes = &total
		if avail, ok := r.kib("proc/meminfo", "MemAvailable:"); ok && avail <= total {
			used := total - avail
			rep.MemoryUsedBytes = &used
		}
	}
	r.prev, r.last = cur, rep
	return rep, nil
}

func (r *Reader) earlier(name string) (uint64, bool) {
	if r.prev == nil {
		return 0, false
	}
	v, ok := r.prev.units[name]
	return v, ok
}

func percent(part, whole float64) float64 {
	return min(max(100*part/whole, 0), 100)
}

// unitDirs returns the control groups of the services. It does not look inside
// one: what a service starts below itself belongs to it.
func (r *Reader) unitDirs() []string {
	var out []string
	_ = fs.WalkDir(r.fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if strings.HasSuffix(d.Name(), ".service") {
			if len(out) < maxUnits {
				out = append(out, p)
			}
			return fs.SkipDir
		}
		if strings.Count(p, "/")-strings.Count(root, "/") >= maxDepth {
			return fs.SkipDir
		}
		return nil
	})
	return out
}

// reContainer is the control group Podman makes for a container in the manager
// of the user it runs as.
var reContainer = regexp.MustCompile(`^libpod-([0-9a-f]{64})\.scope$`)

// containerDirs returns the control groups of the running containers of
// Podman: user.slice/user-<uid>.slice/user@<uid>.service/.../libpod-<id>.scope.
func (r *Reader) containerDirs() []string {
	var out []string
	top := root + "/user.slice"
	_ = fs.WalkDir(r.fsys, top, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if reContainer.MatchString(d.Name()) {
			if len(out) < maxContainers {
				out = append(out, p)
			}
			return fs.SkipDir
		}
		if strings.Count(p, "/")-strings.Count(top, "/") >= maxDepth || strings.HasSuffix(d.Name(), ".scope") {
			return fs.SkipDir
		}
		return nil
	})
	return out
}

func (r *Reader) lines(name string) []string {
	b, err := source.ReadFile(r.fsys, name, maxFile)
	if err != nil {
		return nil
	}
	return strings.Split(string(b), "\n")
}

func (r *Reader) value(name, key string) (uint64, bool) {
	for _, l := range r.lines(name) {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == key {
			v, err := strconv.ParseUint(f[1], 10, 64)
			return v, err == nil
		}
	}
	return 0, false
}

func (r *Reader) kib(name, key string) (int64, bool) {
	v, ok := r.value(name, key)
	if !ok || v > 1<<50 {
		return 0, false
	}
	return int64(v) * 1024, true
}

func (r *Reader) number(name string) (int64, bool) {
	l := r.lines(name)
	if len(l) == 0 {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(l[0]), 10, 64)
	return v, err == nil && v >= 0
}

// memory is what a group occupies: its data and what the kernel keeps for it,
// plus its program files in memory. The kernel charges those files to whichever
// group read them first, so the file part of memory.current is left out and
// they are taken from the processes instead: those of the largest one, so that
// code the processes share counts once. Where the kernel does not count per
// group, the data of the processes is added up (estimated).
func (r *Reader) memory(dir string) (b int64, estimated, ok bool) {
	data, programs, found := r.resident(dir)
	if b, ok = r.number(dir + "/memory.current"); !ok {
		return data + programs, true, found
	}
	for _, key := range []string{"inactive_file", "active_file"} {
		if cache, ok := r.value(dir+"/memory.stat", key); ok {
			b -= min(int64(min(cache, math.MaxInt64)), b)
		}
	}
	return b + programs, false, true
}

// resident reads the processes of the group and below: their anonymous and
// shared memory added up, and the program files of the largest of them.
func (r *Reader) resident(dir string) (data, programs int64, found bool) {
	seen := 0
	_ = fs.WalkDir(r.fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "cgroup.procs" {
			return nil
		}
		found = true
		for _, pid := range r.lines(p) {
			if _, err := strconv.ParseUint(pid, 10, 32); err != nil || seen >= maxProcs {
				continue
			}
			seen++
			status := "proc/" + pid + "/status"
			for _, key := range []string{"RssAnon:", "RssShmem:"} {
				if b, ok := r.kib(status, key); ok {
					data += b
				}
			}
			if b, ok := r.kib(status, "RssFile:"); ok {
				programs = max(programs, b)
			}
		}
		return nil
	})
	return data, programs, found
}

// stat returns the busy and the total ticks of all processors.
func (r *Reader) stat() (busy, total uint64, ok bool) {
	for _, l := range r.lines("proc/stat") {
		f := strings.Fields(l)
		if len(f) < 9 || f[0] != "cpu" {
			continue
		}
		// user nice system idle iowait irq softirq steal
		for i, s := range f[1:9] {
			v, err := strconv.ParseUint(s, 10, 64)
			if err != nil {
				return 0, 0, false
			}
			total += v
			if i != 3 && i != 4 {
				busy += v
			}
		}
		return busy, total, true
	}
	return 0, 0, false
}
