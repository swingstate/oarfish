package usage

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

func TestRead(t *testing.T) {
	m := fstest.MapFS{
		"proc/stat":    file("cpu  100 0 100 800 0 0 0 0 0 0\n"),
		"proc/meminfo": file("MemTotal: 1000 kB\nMemAvailable: 400 kB\n"),
		"sys/fs/cgroup/system.slice/a.service/cpu.stat":       file("usage_usec 1000000\n"),
		"sys/fs/cgroup/system.slice/a.service/memory.current": file("9216\n"),
		// Program files and cache are not counted, whoever read them first.
		"sys/fs/cgroup/system.slice/a.service/memory.stat":  file("anon 4096\ninactive_file 4000\nactive_file 1120\n"),
		"sys/fs/cgroup/system.slice/a.service/cgroup.procs": file("5\n6\n"),
		// Code the two processes share counts once: the larger of the two.
		"proc/5/status": file("RssAnon:\t1 kB\nRssFile:\t3 kB\n"),
		"proc/6/status": file("RssAnon:\t1 kB\nRssFile:\t2 kB\n"),
		// No memory controller: the processes are added up, also below the unit.
		"sys/fs/cgroup/system.slice/b.service/cpu.stat":         file("usage_usec 0\n"),
		"sys/fs/cgroup/system.slice/b.service/cgroup.procs":     file("7\n"),
		"sys/fs/cgroup/system.slice/b.service/sub/cgroup.procs": file("8\n../x\n"),
		"proc/7/status": file("VmRSS:\t90 kB\nRssAnon:\t8 kB\nRssFile:\t80 kB\nRssShmem:\t2 kB\n"),
		"proc/8/status": file("VmRSS:\t50 kB\nRssAnon:\t5 kB\nRssFile:\t45 kB\n"),
	}
	now := time.Unix(100, 0)
	r := New(m, 4, func() time.Time { return now })

	rep, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Units) != 2 || rep.Units[0].CPUPercent != nil || rep.CPUPercent != nil {
		t.Fatalf("first reading must have no loads: %+v", rep)
	}
	if *rep.Units[0].MemoryBytes != 4096+3*1024 || *rep.Units[1].MemoryBytes != (15+80)*1024 || !rep.MemoryEstimated {
		t.Fatalf("memory: %+v", rep)
	}
	if *rep.MemoryUsedBytes != 600*1024 || *rep.MemoryTotalBytes != 1000*1024 {
		t.Fatalf("totals: %+v", rep)
	}

	// Two seconds later a used 2 s of one of four processors: 25 percent.
	now = now.Add(2 * time.Second)
	m["sys/fs/cgroup/system.slice/a.service/cpu.stat"] = file("usage_usec 3000000\n")
	m["proc/stat"] = file("cpu  200 0 100 1100 0 0 0 0 0 0\n")
	rep, _ = r.Read()
	if *rep.Units[0].CPUPercent != 25 || *rep.CPUPercent != 25 {
		t.Fatalf("loads: %v %v", *rep.Units[0].CPUPercent, *rep.CPUPercent)
	}

	// Long after, the earlier reading is too old.
	now = now.Add(time.Hour)
	rep, _ = r.Read()
	if rep.Units[0].CPUPercent != nil {
		t.Fatal("a load over an hour must not be shown")
	}
}

// The containers of Podman are found in the manager of their user; one without
// a limit has none.
func TestContainers(t *testing.T) {
	id, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	const base = "sys/fs/cgroup/user.slice/user-997.slice/user@997.service/user.slice/libpod-"
	m := fstest.MapFS{
		"sys/fs/cgroup/system.slice/a.service/cpu.stat": file("usage_usec 0\n"),
		base + id + ".scope/cpu.stat":                   file("usage_usec 0\n"),
		base + id + ".scope/memory.current":             file("5120\n"),
		// The file cache is not counted: the system gives it back.
		base + id + ".scope/memory.stat":                file("anon 4000\ninactive_file 600\nactive_file 424\n"),
		base + id + ".scope/memory.max":                 file("8192\n"),
		base + other + ".scope/memory.current":          file("1\n"),
		base + other + ".scope/memory.max":              file("max\n"),
		base + "conmon-" + id + ".scope/memory.current": file("1\n"),
	}
	now := time.Unix(100, 0)
	r := New(m, 2, func() time.Time { return now })
	if _, err := r.Read(); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	m[base+id+".scope/cpu.stat"] = file("usage_usec 1000000\n")
	rep, _ := r.Read()
	if len(rep.Containers) != 2 {
		t.Fatalf("%+v", rep.Containers)
	}
	c := rep.Containers[0]
	if c.ID != id || *c.CPUPercent != 25 || *c.MemoryBytes != 4096 || *c.MemoryLimit != 8192 || rep.Containers[1].MemoryLimit != nil {
		t.Fatalf("%+v", rep.Containers)
	}
}

func TestUnavailable(t *testing.T) {
	r := New(fstest.MapFS{}, 1, time.Now)
	if _, err := r.Read(); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
