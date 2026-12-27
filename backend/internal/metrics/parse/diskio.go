package parse

import "strings"

// CoreTimes are the ticks of one logical processor in /proc/stat.
type CoreTimes struct {
	Total, Idle uint64
}

// ParseCoreTimes returns the per-core lines of /proc/stat in file order, at
// most maxCores. A line that cannot be read is left out.
func ParseCoreTimes(data []byte) []CoreTimes {
	var out []CoreTimes
	for _, line := range lines(data) {
		f := fields(line)
		if len(f) < 5 || !isCoreLabel(f[0]) || len(out) >= maxCores {
			continue
		}
		var v [8]uint64
		ok := true
		for i := 0; i < len(v) && i+1 < len(f); i++ {
			if v[i], ok = counter(f[i+1]); !ok {
				break
			}
		}
		if !ok {
			continue
		}
		t := CoreTimes{Idle: v[3] + v[4]}
		for _, n := range v {
			t.Total += n
		}
		out = append(out, t)
	}
	return out
}

// DiskStat are the counters of one block device in /proc/diskstats.
type DiskStat struct {
	Name                     string
	Reads, Writes            uint64 // completed requests
	ReadSectors, WriteSector uint64 // sectors of 512 bytes
	ReadMs, WriteMs, BusyMs  uint64
}

// ParseDiskstats reads /proc/diskstats. Lines it cannot read are left out.
func ParseDiskstats(data []byte) []DiskStat {
	var out []DiskStat
	for _, line := range lines(data) {
		f := fields(line)
		if len(f) < 14 || len(out) >= maxDiskLines || strings.ContainsAny(f[2], "/\\") {
			continue
		}
		d := DiskStat{Name: f[2]}
		ok := true
		for _, v := range []struct {
			field int
			dst   *uint64
		}{{3, &d.Reads}, {5, &d.ReadSectors}, {6, &d.ReadMs}, {7, &d.Writes}, {9, &d.WriteSector}, {10, &d.WriteMs}, {12, &d.BusyMs}} {
			if *v.dst, ok = counter(f[v.field]); !ok {
				break
			}
		}
		if ok {
			out = append(out, d)
		}
	}
	return out
}

const maxDiskLines = 256
