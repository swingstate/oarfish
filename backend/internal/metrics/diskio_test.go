package metrics

import (
	"testing"
	"testing/fstest"
	"time"
)

func TestCoresCacheAndDiskIOFromDeltas(t *testing.T) {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	fsys := fstest.MapFS{
		"proc/stat":    file("cpu 0 0 0 200 0\ncpu0 0 0 0 100 0\ncpu1 0 0 0 100 0\n"),
		"proc/meminfo": file("MemTotal: 1000 kB\nMemAvailable: 500 kB\nCached: 200 kB\n"),
		// Reads, sectors and time of the whole drive; its partition and a memory device do not count.
		"proc/diskstats": file("179 0 mmcblk0 10 0 100 20 5 0 50 10 0 100 30\n" +
			"179 1 mmcblk0p1 10 0 100 20 5 0 50 10 0 100 30\n" +
			"254 0 zram0 99 0 999 9 9 0 99 9 0 9 9\n"),
		"sys/block/mmcblk0/removable": file("0\n"),
		"sys/block/zram0/removable":   file("0\n"),
	}
	c := NewCollector(fsys, fakeStatfs(nil))
	now := time.Unix(1000, 0)
	first := c.Collect(now)
	if len(first.CPU.CoreUsage) != 0 || first.DiskIO == nil || first.DiskIO.ReadBytesPerSecond != nil || first.DiskIO.Requests != 15 {
		t.Fatalf("first = %+v, %+v", first.CPU.CoreUsage, first.DiskIO)
	}
	if first.Memory.CachedBytes == nil || *first.Memory.CachedBytes != 200*1024 {
		t.Fatalf("cached = %v", first.Memory.CachedBytes)
	}

	fsys["proc/stat"] = file("cpu 50 0 0 350 0\ncpu0 50 0 0 150 0\ncpu1 0 0 0 200 0\n")
	fsys["proc/diskstats"] = file("179 0 mmcblk0 14 0 4196 30 7 0 2098 14 0 300 44\n")
	s := c.Collect(now.Add(2 * time.Second))
	if u := s.CPU.CoreUsage; len(u) != 2 || u[0] != 50 || u[1] != 0 {
		t.Errorf("cores = %v", u)
	}
	d := s.DiskIO
	if d == nil || d.ReadBytesPerSecond == nil {
		t.Fatalf("disk = %+v", d)
	}
	// 4096 and 2048 sectors in 2 s; 200 ms busy; 14 ms for 6 requests.
	if *d.ReadBytesPerSecond != 1048576 || *d.WriteBytesPerSecond != 524288 || *d.BusyPercent != 10 || *d.LatencyMs != 2.3 || d.Requests != 21 {
		t.Errorf("disk = %v %v %v %v %d", *d.ReadBytesPerSecond, *d.WriteBytesPerSecond, *d.BusyPercent, *d.LatencyMs, d.Requests)
	}
}
