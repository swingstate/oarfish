package metrics

import (
	"testing"
	"testing/fstest"
	"time"
)

func TestDiscoverArrays(t *testing.T) {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s + "\n")} }
	fsys := fstest.MapFS{
		"sys/block/sda/size":                file("1"),
		"sys/block/md0/md/array_state":      file("clear"),
		"sys/block/md126/md/array_state":    file("clean"),
		"sys/block/md126/md/degraded":       file("0"),
		"sys/block/md126/md/sync_action":    file("idle"),
		"sys/block/md127/md/array_state":    file("active"),
		"sys/block/md127/md/degraded":       file("1"),
		"sys/block/md127/md/sync_action":    file("recover"),
		"sys/block/md127/md/sync_completed": file("25 / 100"),
	}
	got := discoverArrays(fsys, []Storage{{MountPoint: "/mnt/daten", Disk: "md127"}})
	if len(got) != 2 || got[0] != (Array{Name: "md126", State: "clean"}) {
		t.Fatalf("%+v", got)
	}
	a := got[1]
	if a.Volume != "daten" || a.Degraded != 1 || a.Sync != "recover" || a.SyncPercent == nil || *a.SyncPercent != 25 {
		t.Errorf("%+v", a)
	}
	c := cloneArrays(got)
	if *c[1].SyncPercent = 1; *a.SyncPercent != 25 {
		t.Error("the copy shares its percent")
	}

	alerts := Evaluate(Snapshot{Arrays: got}, AlertContext{Drives: []string{"nvme0n1"}, DrivesAt: time.Unix(0, 0)})
	seen := map[string]Alert{}
	for _, al := range alerts {
		seen[al.ID] = al
	}
	if r := seen["raid_degraded:md127"]; r.Level != LevelCritical || r.Cause.Params["name"] != "daten" {
		t.Errorf("raid_degraded: %+v", alerts)
	}
	if r := seen["drive_health:nvme0n1"]; r.Level != LevelRelevant || r.Cause.Params["read_at"] != "1970-01-01T00:00:00Z" {
		t.Errorf("drive_health: %+v", alerts)
	}
	broken := Evaluate(Snapshot{Arrays: []Array{{Name: "md127", Volume: "daten", State: "broken", Degraded: 1}}}, AlertContext{})
	if len(broken) != 1 || broken[0].ID != "raid_failed:md127" || broken[0].Level != LevelCritical {
		t.Errorf("broken: %+v", broken)
	}
	if len(seen) != len(alerts) {
		t.Error("two alerts share an id")
	}
}
