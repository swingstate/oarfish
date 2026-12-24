package usage

import (
	"errors"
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
		"sys/fs/cgroup/system.slice/a.service/memory.current": file("4096\n"),
		// No memory controller: the processes are added up, also below the unit.
		"sys/fs/cgroup/system.slice/b.service/cpu.stat":         file("usage_usec 0\n"),
		"sys/fs/cgroup/system.slice/b.service/cgroup.procs":     file("7\n"),
		"sys/fs/cgroup/system.slice/b.service/sub/cgroup.procs": file("8\n../x\n"),
		"proc/7/status": file("VmRSS:\t10 kB\n"),
		"proc/8/status": file("VmRSS:\t5 kB\n"),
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
	if *rep.Units[0].MemoryBytes != 4096 || *rep.Units[1].MemoryBytes != 15*1024 || !rep.MemoryEstimated {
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

func TestUnavailable(t *testing.T) {
	r := New(fstest.MapFS{}, 1, time.Now)
	if _, err := r.Read(); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
