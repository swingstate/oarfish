package metrics

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Alert levels, most severe first (Pflichtenheft ORB-DASH-005).
const (
	LevelCritical      = "critical"
	LevelRelevant      = "relevant"
	LevelInformational = "informational"
)

// Levels lists the levels from the most to the least severe.
var Levels = []string{LevelCritical, LevelRelevant, LevelInformational}

// The thresholds of the alert rules. They are named constants in this one
// table, documented in docs/DASHBOARD.md, and not configurable in Gate G5.
// "From" means >=, "below" means <, "above" means >.
const (
	CPUTemperatureRelevantC = 70.0 // CPU temperature from this value: relevant
	CPUTemperatureCriticalC = 80.0 // CPU temperature from this value: critical

	MemoryAvailableRelevantPercent = 15.0 // available memory below this share of the total: relevant
	MemoryAvailableCriticalPercent = 8.0  // below this share: critical

	// SwapUsedRelevantPercent is the share of the swap total that counts as a
	// lot. Pages that the kernel parks in swap stay there without any swap
	// activity, so a small occupied share is normal and raises nothing (D-C38).
	SwapUsedRelevantPercent = 25.0 // swap occupied from this share of the swap total: relevant

	StorageRelevantPercent = 85.0 // a real file system used above this share: relevant
	StorageCriticalPercent = 95.0 // above this share: critical

	// The write load of an SD card or eMMC (ORB-STO-004): the average since
	// the start, so that nothing samples in the background and nothing is
	// stored. The first day is not judged: a first start and its updates
	// write much once. NVMe and SATA drives are not judged.
	WriteLoadMinUptimeSeconds  = 24 * 60 * 60
	WriteLoadRelevantGiBPerDay = 10.0 // above this average: relevant
)

// The load rule has no constant: the one-minute load average above the number
// of logical cores is relevant.

// Message is a translation key with parameters. Go never builds user text.
// Parameters are numbers (rounded to one decimal) or short strings.
type Message struct {
	Key    string         `json:"key"`
	Params map[string]any `json:"params,omitempty"`
}

// Alert is one prioritised hint: what is wrong, what follows from it, and what
// to do next (ORB-DASH-005). ID is stable for the same rule and subject (for
// storage, the mount point); the level may change while the ID stays.
type Alert struct {
	ID       string  `json:"id"`
	Level    string  `json:"level"`
	Cause    Message `json:"cause"`
	Impact   Message `json:"impact"`
	NextStep Message `json:"next_step"`
}

// Thresholds are the warning limits a person may set in the settings of
// Monitoring (ORB-MON-021). The constants above are the defaults.
type Thresholds struct {
	TempRelevant    float64 `json:"temp_relevant"`
	TempCritical    float64 `json:"temp_critical"`
	StorageRelevant float64 `json:"storage_relevant"`
	StorageCritical float64 `json:"storage_critical"`
}

// DefaultThresholds are the limits while nothing else is set.
func DefaultThresholds() Thresholds {
	return Thresholds{CPUTemperatureRelevantC, CPUTemperatureCriticalC, StorageRelevantPercent, StorageCriticalPercent}
}

// Valid bounds the limits: a warning must not be switched off by a value the
// hardware never reaches, and the critical one lies above the first.
func (t Thresholds) Valid() bool {
	return t.TempRelevant >= 40 && t.TempCritical > t.TempRelevant && t.TempCritical <= 90 &&
		t.StorageRelevant >= 50 && t.StorageCritical > t.StorageRelevant && t.StorageCritical <= 99
}

// StorageLimits are the limits of the fill bars, sent with a snapshot only
// when they are not the defaults.
type StorageLimits struct {
	Relevant float64 `json:"relevant"`
	Critical float64 `json:"critical"`
}

func (c AlertContext) limits() Thresholds {
	if c.Thresholds == nil {
		return DefaultThresholds()
	}
	return *c.Thresholds
}

func (c AlertContext) storageLimits() *StorageLimits {
	t, d := c.limits(), DefaultThresholds()
	if t.StorageRelevant == d.StorageRelevant && t.StorageCritical == d.StorageCritical {
		return nil
	}
	return &StorageLimits{t.StorageRelevant, t.StorageCritical}
}

// AlertContext carries what the rules need besides the snapshot.
type AlertContext struct {
	// SupportTier is the tier from device detection ("generic", "compatible", ...).
	SupportTier string
	// Drives are the drives whose last health reading warns, and DrivesAt is
	// when that was (ADR 0018 ST-6a). Nothing reads the drives by a timer
	// unless the plugin monitor is active (ADR 0031).
	Drives   []string
	DrivesAt time.Time
	// Scheduled are the findings of the scheduled checks of the plugin
	// monitor (ADR 0031 M4, ORB-MON-007), each with the time of its reading
	// in the params. Only what the live sampler cannot know reaches the
	// dashboard from the store: a newer release, the drive health, the quiet
	// hint of a job that failed three times. A stored finding of a rule the
	// sampler measures itself never replaces or adds to the live list — the
	// live reading wins (corrected 2027-01-01). While the plugin is off there
	// are none.
	Scheduled []Alert
	// Thresholds are the set limits; nil means the defaults.
	Thresholds *Thresholds
}

// samplerRules are the ids of the rules the live sampler measures itself from
// the snapshot, and samplerRulePrefixes the prefixes of the rules that name
// their object after a colon. A stored finding of one of these rules never
// reaches the dashboard: the live reading wins (ADR 0031 M4, corrected
// 2027-01-01). A new rule of the sampler is added here together with the rule.
// Drive health is not in this list: it comes from the last reading of the
// storage cache, not from the snapshot, so a stored finding of it does reach
// the dashboard.
var samplerRules = map[string]bool{
	"cpu_temperature":  true,
	"undervoltage":     true,
	"memory_available": true,
	"swap_in_use":      true,
	"network_no_link":  true,
	"cpu_load":         true,
	"support_generic":  true,
}

var samplerRulePrefixes = []string{"storage_usage:", "raid_degraded:", "raid_failed:", "write_load:"}

// samplerOwned says whether the id belongs to a rule the live sampler
// measures itself.
func samplerOwned(id string) bool {
	if samplerRules[id] {
		return true
	}
	for _, p := range samplerRulePrefixes {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// Evaluate applies all rules to a snapshot. The result is never nil, sorted by
// level (critical first) and then in the fixed order of the rules below.
func Evaluate(s Snapshot, ctx AlertContext) []Alert {
	alerts := []Alert{}
	add := func(a Alert) { alerts = append(alerts, a) }
	// The ids of the stored findings, so that a drive the store already
	// carries is not alerted a second time from the cache (shown once).
	scheduledIDs := make(map[string]bool, len(ctx.Scheduled))
	for _, f := range ctx.Scheduled {
		scheduledIDs[f.ID] = true
	}

	limits := ctx.limits()

	// 1. CPU temperature: the hottest sensor that stands for the processor.
	if t, ok := hottestCPU(s.Temperatures); ok {
		switch {
		case t >= limits.TempCritical:
			add(leveled("cpu_temperature", LevelCritical, map[string]any{"celsius": round(t, 1), "threshold": limits.TempCritical}))
		case t >= limits.TempRelevant:
			add(leveled("cpu_temperature", LevelRelevant, map[string]any{"celsius": round(t, 1), "threshold": limits.TempRelevant}))
		}
	}

	// 1a. The voltage monitor of the board reports a supply that is too weak.
	if s.Power.Undervoltage != nil && *s.Power.Undervoltage {
		add(simple("undervoltage", LevelCritical, nil))
	}

	// 2. Memory available (not "free": cache that can be dropped counts as available).
	if m := s.Memory; m.TotalBytes != nil && m.AvailableBytes != nil && *m.TotalBytes > 0 {
		pct := float64(*m.AvailableBytes) / float64(*m.TotalBytes) * 100
		switch {
		case pct < MemoryAvailableCriticalPercent:
			add(leveled("memory_available", LevelCritical, map[string]any{"percent": round(pct, 1), "threshold": MemoryAvailableCriticalPercent}))
		case pct < MemoryAvailableRelevantPercent:
			add(leveled("memory_available", LevelRelevant, map[string]any{"percent": round(pct, 1), "threshold": MemoryAvailableRelevantPercent}))
		}
	}

	// 3. Swap occupied: a share of the swap total. Occupied is not active, so
	// the texts do not claim that the system is swapping. An unknown or zero
	// swap total (no swap configured) raises nothing.
	if m := s.Memory; m.SwapTotalBytes != nil && m.SwapUsedBytes != nil && *m.SwapTotalBytes > 0 {
		pct := float64(*m.SwapUsedBytes) / float64(*m.SwapTotalBytes) * 100
		if pct >= SwapUsedRelevantPercent {
			add(simple("swap_in_use", LevelRelevant, map[string]any{"percent": round(pct, 1), "used_mib": round(float64(*m.SwapUsedBytes)/(1<<20), 1)}))
		}
	}

	// 4. Storage: every real file system on its own.
	for _, st := range s.Storage {
		params := func(threshold float64) map[string]any {
			return map[string]any{"mount": st.MountPoint, "percent": st.UsedPercent, "threshold": threshold}
		}
		var a Alert
		switch {
		case st.UsedPercent > limits.StorageCritical:
			a = leveled("storage_usage", LevelCritical, params(limits.StorageCritical))
		case st.UsedPercent > limits.StorageRelevant:
			a = leveled("storage_usage", LevelRelevant, params(limits.StorageRelevant))
		default:
			continue
		}
		a.ID += ":" + st.MountPoint
		add(a)
	}

	// 4a. Arrays: a member is missing, so one more failure loses the data. An
	// array the kernel calls broken lost its last drive: nothing can be read.
	for _, ar := range s.Arrays {
		if ar.Degraded == 0 && ar.State != "broken" {
			continue
		}
		name := ar.Volume
		if name == "" {
			name = ar.Name
		}
		a := simple("raid_degraded", LevelCritical, map[string]any{"name": name, "missing": ar.Degraded})
		if ar.State == "broken" {
			a = simple("raid_failed", LevelCritical, map[string]any{"name": name})
		}
		a.ID += ":" + ar.Name
		add(a)
	}

	// 4b. The health of a drive, from the last reading. A drive the stored
	// findings already carry is not alerted again from the cache: shown once,
	// with the time of its reading.
	for _, d := range ctx.Drives {
		if scheduledIDs["drive_health:"+d] {
			continue
		}
		a := simple("drive_health", LevelRelevant, map[string]any{"drive": d, "read_at": ctx.DrivesAt.UTC().Format(time.RFC3339)})
		a.ID += ":" + d
		add(a)
	}

	// 4c. Write load of SD cards and eMMC, averaged since the start.
	if s.DiskIO != nil && s.UptimeSeconds != nil && *s.UptimeSeconds >= WriteLoadMinUptimeSeconds {
		for _, d := range s.DiskIO.Flash {
			perDay := float64(d.Bytes) / (1 << 30) / (*s.UptimeSeconds / 86400)
			if perDay > WriteLoadRelevantGiBPerDay {
				a := simple("write_load", LevelRelevant, map[string]any{"drive": d.Drive, "gib": round(perDay, 1), "threshold": WriteLoadRelevantGiBPerDay})
				a.ID += ":" + d.Drive
				add(a)
			}
		}
	}

	// 5. Network: interfaces exist (loopback excluded) but none has a link. A
	// system that lists no interface at all is not alerted: that is far more
	// often a sysfs that could not be read than a device without a network.
	linkUp := false
	for _, n := range s.Network {
		linkUp = linkUp || n.LinkUp
	}
	if len(s.Network) > 0 && !linkUp {
		add(simple("network_no_link", LevelRelevant, nil))
	}

	// 6. Load: the one-minute average above the number of logical cores.
	if s.CPU.Load != nil && s.CPU.Cores != nil && *s.CPU.Cores > 0 && s.CPU.Load.One > float64(*s.CPU.Cores) {
		add(simple("cpu_load", LevelRelevant, map[string]any{"load": s.CPU.Load.One, "cores": *s.CPU.Cores}))
	}

	// 7. Informational: Generic Mode from device detection. The support tier
	// itself ("Compatible", "Verified", ...) is shown in the Home header and on
	// the Device page, not as an alert (D-C44).
	if ctx.SupportTier == "generic" {
		add(simple("support_generic", LevelInformational, nil))
	}

	// 8. The findings of the scheduled checks of the plugin monitor
	// (ORB-MON-007). Only what the live sampler cannot know reaches the
	// dashboard from the store: a newer release, the drive health, the quiet
	// hint of a job that failed three times. A stored finding of a rule the
	// sampler measures itself never replaces or adds to the live list — the
	// live reading wins (ADR 0031 M4, corrected 2027-01-01).
	for _, f := range ctx.Scheduled {
		if samplerOwned(f.ID) {
			continue
		}
		add(f)
	}

	sort.SliceStable(alerts, func(i, j int) bool { return levelRank(alerts[i].Level) < levelRank(alerts[j].Level) })
	return alerts
}

func levelRank(l string) int {
	for i, x := range Levels {
		if x == l {
			return i
		}
	}
	return len(Levels)
}

func hottestCPU(ts []Temperature) (float64, bool) {
	best, ok := 0.0, false
	for _, t := range ts {
		if t.CPU && t.Celsius != nil && (!ok || *t.Celsius > best) {
			best, ok = *t.Celsius, true
		}
	}
	return best, ok
}

// leveled builds an alert whose texts differ by level:
// alert.<rule>.<level>.cause, .impact and .next.
func leveled(rule, level string, params map[string]any) Alert {
	return build(rule, level, fmt.Sprintf("alert.%s.%s", rule, level), params)
}

// simple builds an alert with one wording: alert.<rule>.cause, .impact and .next.
func simple(rule, level string, params map[string]any) Alert {
	return build(rule, level, "alert."+rule, params)
}

func build(id, level, prefix string, params map[string]any) Alert {
	return Alert{
		ID: id, Level: level,
		Cause:    Message{Key: prefix + ".cause", Params: params},
		Impact:   Message{Key: prefix + ".impact", Params: params},
		NextStep: Message{Key: prefix + ".next", Params: params},
	}
}

// AlertKeys lists every translation key the rules can produce. Tests check
// that both language files have all of them.
func AlertKeys() []string {
	var keys []string
	for _, r := range []struct {
		rule   string
		levels []string
	}{
		{"cpu_temperature", []string{LevelRelevant, LevelCritical}},
		{"memory_available", []string{LevelRelevant, LevelCritical}},
		{"storage_usage", []string{LevelRelevant, LevelCritical}},
		{"write_load", nil}, {"raid_degraded", nil}, {"raid_failed", nil}, {"drive_health", nil},
		{"swap_in_use", nil}, {"network_no_link", nil}, {"cpu_load", nil},
		{"support_generic", nil}, {"undervoltage", nil},
		// The findings of the plugin monitor (ADR 0031 M4): a newer Oarfish
		// release, and the quiet hint of a job that failed three times, per job.
		{"update_available", nil},
		{"monitor_check_failed.sensors", nil},
		{"monitor_check_failed.health", nil},
		{"monitor_check_failed.release", nil},
		{"monitor_check_failed.applist", nil},
	} {
		for _, part := range []string{"cause", "impact", "next"} {
			if r.levels == nil {
				keys = append(keys, fmt.Sprintf("alert.%s.%s", r.rule, part))
				continue
			}
			for _, l := range r.levels {
				keys = append(keys, fmt.Sprintf("alert.%s.%s.%s", r.rule, l, part))
			}
		}
	}
	return keys
}
