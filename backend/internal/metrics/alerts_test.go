package metrics

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// healthy is a snapshot that raises no alert (with a link up and a known tier of "").
func healthy() Snapshot {
	total, avail, used := uint64(1000<<20), uint64(600<<20), uint64(400<<20)
	swapTotal, swapUsed := uint64(100<<20), uint64(0)
	cores := 4
	temp := 50.0
	return Snapshot{
		SchemaVersion: SchemaVersion,
		CPU:           CPU{Cores: &cores, Load: &Load{One: 0.5}},
		Memory:        Memory{TotalBytes: &total, AvailableBytes: &avail, UsedBytes: &used, SwapTotalBytes: &swapTotal, SwapUsedBytes: &swapUsed},
		Temperatures:  []Temperature{{ID: "thermal_zone0", Name: "cpu-thermal", CPU: true, Celsius: &temp}},
		Storage:       []Storage{{MountPoint: "/", FSType: "ext4", UsedPercent: 40}},
		Network:       []NetworkInterface{{Name: "wlan0", State: "up", LinkUp: true}},
	}
}

func ids(as []Alert) string {
	var out []string
	for _, a := range as {
		out = append(out, a.ID+"@"+a.Level)
	}
	return strings.Join(out, " ")
}

func TestHealthySystemRaisesNoAlert(t *testing.T) {
	got := Evaluate(healthy(), AlertContext{SupportTier: "verified"})
	if got == nil || len(got) != 0 {
		t.Errorf("alerts = %s (nil: %v)", ids(got), got == nil)
	}
}

// ORB-DASH-005: every rule and every threshold edge. "From" is >=, "below" is <,
// "above" is >; the edge value belongs to the side the table says.
func TestAlertThresholds(t *testing.T) {
	setTemp := func(c float64) func(*Snapshot) { return func(s *Snapshot) { s.Temperatures[0].Celsius = &c } }
	setAvail := func(percent float64) func(*Snapshot) {
		return func(s *Snapshot) {
			a := uint64(percent * float64(*s.Memory.TotalBytes) / 100)
			s.Memory.AvailableBytes = &a
		}
	}
	setSwap := func(used, total uint64) func(*Snapshot) {
		return func(s *Snapshot) { s.Memory.SwapUsedBytes, s.Memory.SwapTotalBytes = &used, &total }
	}
	const mib = uint64(1 << 20)
	setStorage := func(p float64) func(*Snapshot) { return func(s *Snapshot) { s.Storage[0].UsedPercent = p } }
	setLoad := func(l float64) func(*Snapshot) { return func(s *Snapshot) { s.CPU.Load.One = l } }

	tests := []struct {
		name   string
		change func(*Snapshot)
		want   string
	}{
		{"temperature 69.9", setTemp(69.9), ""},
		{"temperature 70 is relevant", setTemp(70), "cpu_temperature@relevant"},
		{"temperature 79.9", setTemp(79.9), "cpu_temperature@relevant"},
		{"temperature 80 is critical", setTemp(80), "cpu_temperature@critical"},
		{"temperature 110", setTemp(110), "cpu_temperature@critical"},
		{"temperature unknown", func(s *Snapshot) { s.Temperatures[0].Celsius = nil }, ""},
		{"no sensors", func(s *Snapshot) { s.Temperatures = []Temperature{} }, ""},

		{"memory 15.5% available", setAvail(15.5), ""},
		{"memory exactly 15% is not below", setAvail(15), ""},
		{"memory 14.9% is relevant", setAvail(14.9), "memory_available@relevant"},
		{"memory exactly 8% is not below", setAvail(8), "memory_available@relevant"},
		{"memory 7.9% is critical", setAvail(7.9), "memory_available@critical"},
		{"memory 0% is critical", setAvail(0), "memory_available@critical"},
		{"memory unknown", func(s *Snapshot) { s.Memory = Memory{} }, ""},
		{"memory total zero", func(s *Snapshot) { z := uint64(0); s.Memory.TotalBytes = &z }, ""},

		{"swap unused", setSwap(0, 400*mib), ""},
		{"swap just below 25%", setSwap(100*mib-1, 400*mib), ""},
		{"swap exactly 25% is relevant", setSwap(100*mib, 400*mib), "swap_in_use@relevant"},
		{"swap above 25%", setSwap(100*mib+1, 400*mib), "swap_in_use@relevant"},
		{"swap full", setSwap(400*mib, 400*mib), "swap_in_use@relevant"},
		{"swap total zero", setSwap(0, 0), ""},
		{"swap total zero with a used value", setSwap(5*mib, 0), ""},
		{"swap total unknown", func(s *Snapshot) { s.Memory.SwapTotalBytes = nil; u := 400 * mib; s.Memory.SwapUsedBytes = &u }, ""},
		{"swap used unknown", func(s *Snapshot) { s.Memory.SwapUsedBytes = nil }, ""},
		{"swap 1.5 MiB of 415 MiB, as parked on the real device", setSwap(mib+mib/2, 415*mib), ""},

		{"storage 85%", setStorage(85), ""},
		{"storage 85.1% is relevant", setStorage(85.1), "storage_usage:/@relevant"},
		{"storage 95%", setStorage(95), "storage_usage:/@relevant"},
		{"storage 95.1% is critical", setStorage(95.1), "storage_usage:/@critical"},
		{"storage 100% is critical", setStorage(100), "storage_usage:/@critical"},
		{"no storage", func(s *Snapshot) { s.Storage = []Storage{} }, ""},

		{"link up", func(s *Snapshot) {}, ""},
		{"all interfaces down", func(s *Snapshot) { s.Network[0].LinkUp = false; s.Network[0].State = "down" }, "network_no_link@relevant"},
		{"no interface at all is unknown, not an alert", func(s *Snapshot) { s.Network = []NetworkInterface{} }, ""},
		{"one of two is up", func(s *Snapshot) { s.Network = append(s.Network, NetworkInterface{Name: "eth0", State: "down"}) }, ""},

		{"load equals cores", setLoad(4), ""},
		{"load above cores", setLoad(4.01), "cpu_load@relevant"},
		{"load unknown", func(s *Snapshot) { s.CPU.Load = nil }, ""},
		{"cores unknown", func(s *Snapshot) { s.CPU.Cores = nil; s.CPU.Load.One = 99 }, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := healthy()
			tc.change(&s)
			if got := ids(Evaluate(s, AlertContext{SupportTier: "verified"})); got != tc.want {
				t.Errorf("alerts = %q, want %q", got, tc.want)
			}
		})
	}
}

// Only Generic Mode raises an informational alert; the tier itself is shown in
// the header and on the Device page (D-C44).
func TestInformationalAlertsFollowTheSupportTier(t *testing.T) {
	for tier, want := range map[string]string{
		"generic":    "support_generic@informational",
		"compatible": "", "verified": "", "community": "", "experimental": "", "unsupported": "", "": "",
	} {
		if got := ids(Evaluate(healthy(), AlertContext{SupportTier: tier})); got != want {
			t.Errorf("tier %q: alerts = %q, want %q", tier, got, want)
		}
	}
}

// The CPU temperature rule uses the sensors that stand for the processor, and
// the hottest of them; other sensors (storage, GPU) never raise it.
func TestCPUTemperatureRuleUsesTheCPUSensors(t *testing.T) {
	hot, warm := 85.0, 72.0
	s := healthy()
	s.Temperatures = []Temperature{
		{ID: "hwmon0_temp1", Name: "nvme", Celsius: &hot},
		{ID: "hwmon1_temp1", Name: "cpu", CPU: true, Celsius: &warm},
	}
	if got := ids(Evaluate(s, AlertContext{})); got != "cpu_temperature@relevant" {
		t.Errorf("alerts = %q", got)
	}
	s.Temperatures[0].CPU = true
	if got := ids(Evaluate(s, AlertContext{})); got != "cpu_temperature@critical" {
		t.Errorf("alerts = %q", got)
	}
}

// Alerts are sorted by level, then in the fixed rule order; storage alerts are
// per file system with an ID that names the mount.
func TestAlertOrderIsByLevelThenRule(t *testing.T) {
	s := healthy()
	t90, load, swap := 90.0, 9.0, uint64(30<<20) // 30% of the 100 MiB swap
	avail := uint64(10 << 20)                    // 1%
	s.Temperatures[0].Celsius = &t90
	s.CPU.Load.One = load
	s.Memory.SwapUsedBytes = &swap
	s.Memory.AvailableBytes = &avail
	s.Storage = []Storage{
		{MountPoint: "/", UsedPercent: 90},
		{MountPoint: "/data", UsedPercent: 99},
		{MountPoint: "/boot", UsedPercent: 10},
	}
	s.Network[0].LinkUp = false
	got := ids(Evaluate(s, AlertContext{SupportTier: "generic"}))
	want := "cpu_temperature@critical memory_available@critical storage_usage:/data@critical " +
		"swap_in_use@relevant storage_usage:/@relevant network_no_link@relevant cpu_load@relevant " +
		"support_generic@informational"
	if got != want {
		t.Errorf("order\n got: %s\nwant: %s", got, want)
	}
}

// ORB-DASH-005: every alert names a cause, an impact and a next step as
// translation keys with parameters; Go builds no free text.
func TestEveryAlertHasCauseImpactAndNextStepAsKeys(t *testing.T) {
	s := healthy()
	hot, swap := 90.0, uint64(30<<20)
	avail := uint64(10 << 20)
	s.Temperatures[0].Celsius = &hot
	s.Memory.SwapUsedBytes = &swap
	s.Memory.AvailableBytes = &avail
	s.Storage[0].UsedPercent = 99.5
	s.CPU.Load.One = 8
	s.Network[0].LinkUp = false
	alerts := Evaluate(s, AlertContext{SupportTier: "generic"})
	if len(alerts) != 7 {
		t.Fatalf("expected 7 alerts, got %s", ids(alerts))
	}
	known := map[string]bool{}
	for _, k := range AlertKeys() {
		known[k] = true
	}
	for _, a := range alerts {
		if a.ID == "" || a.Level == "" {
			t.Errorf("incomplete alert %+v", a)
		}
		for part, m := range map[string]Message{"cause": a.Cause, "impact": a.Impact, "next": a.NextStep} {
			if !strings.HasPrefix(m.Key, "alert.") || !strings.HasSuffix(m.Key, "."+part) || !known[m.Key] {
				t.Errorf("%s: %s key %q is not a known translation key", a.ID, part, m.Key)
			}
			for k, v := range m.Params {
				switch v.(type) {
				case float64, int, string:
				default:
					t.Errorf("%s: parameter %s has type %T", a.ID, k, v)
				}
			}
		}
	}
	// The parameters carry the numbers the text needs.
	temp := alerts[0]
	if temp.ID != "cpu_temperature" || temp.Cause.Params["celsius"] != 90.0 || temp.Cause.Params["threshold"] != CPUTemperatureCriticalC {
		t.Errorf("temperature alert = %+v", temp)
	}
}

func TestAlertKeysAreUniqueAndComplete(t *testing.T) {
	keys := AlertKeys()
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] {
			t.Errorf("duplicate key %s", k)
		}
		seen[k] = true
	}
	// 3 leveled rules x 2 levels x 3 parts + 9 simple rules x 3 parts
	// + the 5 rules of the plugin monitor (ADR 0031 M4) x 3 parts.
	if want := 3*2*3 + 9*3 + 5*3; len(keys) != want {
		t.Errorf("%d keys, want %d", len(keys), want)
	}
}

func TestSameAlertsComparesParameters(t *testing.T) {
	a := Evaluate(withTemp(75), AlertContext{})
	b := Evaluate(withTemp(75), AlertContext{})
	c := Evaluate(withTemp(76), AlertContext{})
	if !sameAlerts(a, b) || sameAlerts(a, c) || sameAlerts(a, nil) || !sameAlerts(nil, []Alert{}) {
		t.Error("sameAlerts is wrong")
	}
	if !reflect.DeepEqual(a, b) {
		t.Error("equal inputs gave different alerts")
	}
}

func withTemp(c float64) Snapshot {
	s := healthy()
	s.Temperatures[0].Celsius = &c
	return s
}

// Thresholds are the documented values (docs/DASHBOARD.md).
func TestThresholdConstants(t *testing.T) {
	got := fmt.Sprint(CPUTemperatureRelevantC, CPUTemperatureCriticalC, MemoryAvailableRelevantPercent, MemoryAvailableCriticalPercent, StorageRelevantPercent, StorageCriticalPercent, SwapUsedRelevantPercent)
	if got != "70 80 15 8 85 95 25" {
		t.Errorf("thresholds changed: %s", got)
	}
}

func TestWriteLoadAlert(t *testing.T) {
	snap := func(uptime float64, gib uint64) Snapshot {
		return Snapshot{UptimeSeconds: &uptime, DiskIO: &DiskIO{Flash: []FlashWritten{{Drive: "mmcblk0", Bytes: gib << 30}}}}
	}
	has := func(s Snapshot) bool {
		for _, a := range Evaluate(s, AlertContext{}) {
			if a.ID == "write_load:mmcblk0" {
				return true
			}
		}
		return false
	}
	if !has(snap(2*86400, 30)) {
		t.Error("15 GiB a day raised nothing")
	}
	if has(snap(2*86400, 20)) {
		t.Error("10 GiB a day is the threshold, not above it")
	}
	if has(snap(3600, 30)) {
		t.Error("the first day is judged")
	}
}

// TestScheduledFindingsMerge: the findings of the scheduled checks of the
// plugin monitor replace the live alert with the same id (while the plugin is
// active its checks are the readings of the rules they cover) and are added
// otherwise (ORB-MON-007).
func TestScheduledFindingsMerge(t *testing.T) {
	// The live reading wins (ADR 0031 M4, ORB-MON-007, corrected 2027-01-01):
	// a stored finding of a rule the live sampler measures itself never
	// replaces or adds to the live list. Only what the sampler cannot know
	// reaches the dashboard from the store: a newer release, the drive
	// health, the quiet hint of a job that failed three times.
	live := Evaluate(withTemp(95), AlertContext{})
	if len(live) != 1 || live[0].ID != "cpu_temperature" || live[0].Level != LevelCritical {
		t.Fatalf("live alerts: %+v", live)
	}
	stored := Alert{
		ID:       "cpu_temperature",
		Level:    LevelRelevant,
		Cause:    Message{Key: "alert.cpu_temperature.relevant.cause", Params: map[string]any{"celsius": 74.0, "read_at": "2027-01-01T12:00:00Z"}},
		Impact:   Message{Key: "alert.cpu_temperature.relevant.impact", Params: map[string]any{"read_at": "2027-01-01T12:00:00Z"}},
		NextStep: Message{Key: "alert.cpu_temperature.relevant.next", Params: map[string]any{"read_at": "2027-01-01T12:00:00Z"}},
	}
	// With a live alert of the same id the live one stays, untouched.
	got := Evaluate(withTemp(95), AlertContext{Scheduled: []Alert{stored}})
	if len(got) != 1 || got[0].Level != LevelCritical || got[0].Cause.Params["read_at"] != nil {
		t.Errorf("the stored finding replaced the live alert: %+v", got)
	}
	// Without a live alert the stored sampler finding is not added either.
	if got := Evaluate(healthy(), AlertContext{Scheduled: []Alert{stored}}); len(got) != 0 {
		t.Errorf("a stored sampler finding was added to a healthy list: %+v", got)
	}
	// The same holds for the other rules the sampler measures itself.
	disk := Alert{ID: "storage_usage:/", Level: LevelRelevant,
		Cause: Message{Key: "alert.storage_usage.relevant.cause"}, Impact: Message{Key: "alert.storage_usage.relevant.impact"}, NextStep: Message{Key: "alert.storage_usage.relevant.next"}}
	raid := Alert{ID: "raid_degraded:md0", Level: LevelCritical,
		Cause: Message{Key: "alert.raid_degraded.cause"}, Impact: Message{Key: "alert.raid_degraded.impact"}, NextStep: Message{Key: "alert.raid_degraded.next"}}
	volt := Alert{ID: "undervoltage", Level: LevelCritical,
		Cause: Message{Key: "alert.undervoltage.cause"}, Impact: Message{Key: "alert.undervoltage.impact"}, NextStep: Message{Key: "alert.undervoltage.next"}}
	if got := Evaluate(healthy(), AlertContext{Scheduled: []Alert{disk, raid, volt}}); len(got) != 0 {
		t.Errorf("stored sampler findings reached the list: %+v", got)
	}
	// What the sampler cannot know is added: a newer release and the quiet
	// hint of a job that failed three times.
	release := Alert{ID: "update_available", Level: LevelInformational,
		Cause:  Message{Key: "alert.update_available.cause", Params: map[string]any{"version": "0.2.0"}},
		Impact: Message{Key: "alert.update_available.impact"}, NextStep: Message{Key: "alert.update_available.next"}}
	hint := Alert{ID: "monitor_check_failed:sensors", Level: LevelInformational,
		Cause:  Message{Key: "alert.monitor_check_failed.sensors.cause"},
		Impact: Message{Key: "alert.monitor_check_failed.sensors.impact"}, NextStep: Message{Key: "alert.monitor_check_failed.sensors.next"}}
	got = Evaluate(healthy(), AlertContext{Scheduled: []Alert{release, hint}})
	if len(got) != 2 {
		t.Fatalf("the findings the sampler cannot know were not added: %+v", got)
	}
	// Drive health shows once: a stored finding and the cache reading of the
	// same drive are one alert, the stored one with its reading time.
	drive := Alert{ID: "drive_health:nvme0n1", Level: LevelRelevant,
		Cause:    Message{Key: "alert.drive_health.cause", Params: map[string]any{"drive": "nvme0n1", "read_at": "2027-01-01T12:00:00Z"}},
		Impact:   Message{Key: "alert.drive_health.impact", Params: map[string]any{"drive": "nvme0n1", "read_at": "2027-01-01T12:00:00Z"}},
		NextStep: Message{Key: "alert.drive_health.next", Params: map[string]any{"drive": "nvme0n1", "read_at": "2027-01-01T12:00:00Z"}}}
	cacheAt := time.Date(2027, 1, 1, 13, 0, 0, 0, time.UTC)
	got = Evaluate(healthy(), AlertContext{Drives: []string{"nvme0n1"}, DrivesAt: cacheAt, Scheduled: []Alert{drive}})
	var drives []Alert
	for _, a := range got {
		if a.ID == "drive_health:nvme0n1" {
			drives = append(drives, a)
		}
	}
	if len(drives) != 1 {
		t.Fatalf("drive health shown %d times, want once: %+v", len(drives), got)
	}
	if drives[0].Cause.Params["read_at"] != "2027-01-01T12:00:00Z" {
		t.Errorf("the cache reading won over the stored finding: %+v", drives[0])
	}
	// The cache alone still alerts as before.
	got = Evaluate(healthy(), AlertContext{Drives: []string{"nvme0n1"}, DrivesAt: cacheAt})
	if len(got) != 1 || got[0].ID != "drive_health:nvme0n1" {
		t.Errorf("the cache reading alone: %+v", got)
	}
	// The stored finding alone still alerts: it survives a restart, when the
	// cache is empty.
	got = Evaluate(healthy(), AlertContext{Scheduled: []Alert{drive}})
	if len(got) != 1 || got[0].ID != "drive_health:nvme0n1" {
		t.Errorf("the stored drive finding alone: %+v", got)
	}
	// While the plugin is off there are no scheduled findings: unchanged.
	if plain := Evaluate(withTemp(95), AlertContext{}); len(plain) != 1 {
		t.Errorf("without scheduled findings: %+v", plain)
	}
}
