package metrics

import (
	"encoding/binary"
	"io/fs"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/platform/source"
)

// The board readings (step HW1, ORB-DASH-004): fans, undervoltage, the power
// supply the firmware negotiated and the battery of the clock. Everything is
// read from files; a board without one of them reports nothing for it.

const (
	dirRTCBattery = "sys/class/rtc/rtc0/battery_voltage"
	pathPSUMax    = "proc/device-tree/chosen/power/max_current"
	dirNVMe       = "sys/class/nvme"
	// MaxFans bounds the fans in one snapshot.
	MaxFans = 4
)

// Fan is one fan with a tachometer. ID is the sensor's directory name.
type Fan struct {
	ID  string `json:"id"`
	RPM *int   `json:"rpm"`
	// Percent is the drive signal of the fan, null when the driver names none.
	Percent *float64 `json:"percent"`
	// StartsAtCelsius is the lowest temperature at which the kernel switches a
	// fan on; null when no thermal zone names one.
	StartsAtCelsius *float64 `json:"starts_at_celsius"`
}

// Power is what the board says about its supply. Every value is null on a
// board that does not report it.
type Power struct {
	// Undervoltage is the alarm of the board's voltage monitor. False means
	// "no alarm", which says something only on a board that has the monitor;
	// the board profile tells that.
	Undervoltage *bool `json:"undervoltage"`
	// SupplyMaxMilliamps is the current the supply offered at start.
	SupplyMaxMilliamps *int `json:"supply_max_milliamps"`
	// ClockBatteryMillivolts is the voltage of the battery of the real-time
	// clock, 0 when none is connected.
	ClockBatteryMillivolts *int `json:"clock_battery_millivolts"`
}

type boardRefs struct {
	fans      []string // hwmon directories with fan1_input
	startsAt  *float64
	alarm     string // path of the undervoltage alarm, "" without one
	supplyMax *int
	battery   *int
}

func discoverBoard(fsys fs.FS) boardRefs {
	var b boardRefs
	for _, dir := range numbered(fsys, dirHwmon, "hwmon") {
		base := dirHwmon + "/" + dir
		if len(b.fans) < MaxFans && readInt(fsys, base+"/fan1_input") != nil {
			b.fans = append(b.fans, dir)
		}
		if cleanName(fsys, base+"/name", "") == "rpi_volt" && readInt(fsys, base+"/in0_lcrit_alarm") != nil {
			b.alarm = base + "/in0_lcrit_alarm"
		}
	}
	if len(b.fans) > 0 {
		b.startsAt = fanStart(fsys)
	}
	// A device-tree number: four bytes, big endian.
	if data, err := source.ReadFile(fsys, pathPSUMax, limitSmall); err == nil && len(data) == 4 {
		if v := binary.BigEndian.Uint32(data); v > 0 && v <= 20_000 {
			n := int(v)
			b.supplyMax = &n
		}
	}
	if v := readInt(fsys, dirRTCBattery); v != nil && *v >= 0 && *v <= 10_000_000 {
		n := *v / 1000
		b.battery = &n
	}
	return b
}

// fanStart is the lowest "active" trip point of the thermal zones.
func fanStart(fsys fs.FS) *float64 {
	var lowest *float64
	for _, dir := range numbered(fsys, dirThermal, "thermal_zone") {
		for i := 0; i < 16; i++ {
			base := dirThermal + "/" + dir + "/trip_point_" + strconv.Itoa(i)
			data, err := source.ReadFile(fsys, base+"_type", limitSmall)
			if err != nil {
				break
			}
			if strings.TrimSpace(string(data)) != "active" {
				continue
			}
			if c := readCelsius(fsys, base+"_temp"); c != nil && *c > 0 && (lowest == nil || *c < *lowest) {
				lowest = c
			}
		}
	}
	return lowest
}

func (b boardRefs) read(fsys fs.FS) ([]Fan, Power) {
	fans := []Fan{}
	for _, dir := range b.fans {
		f := Fan{ID: dir, StartsAtCelsius: b.startsAt}
		if v := readInt(fsys, dirHwmon+"/"+dir+"/fan1_input"); v != nil && *v >= 0 && *v <= 100_000 {
			f.RPM = v
		}
		if v := readInt(fsys, dirHwmon+"/"+dir+"/pwm1"); v != nil && *v >= 0 && *v <= 255 {
			p := round(float64(*v)/255*100, 0)
			f.Percent = &p
		}
		fans = append(fans, f)
	}
	p := Power{SupplyMaxMilliamps: b.supplyMax, ClockBatteryMillivolts: b.battery}
	if b.alarm != "" {
		if v := readInt(fsys, b.alarm); v != nil {
			on := *v != 0
			p.Undervoltage = &on
		}
	}
	return fans, p
}

func readInt(fsys fs.FS, path string) *int {
	data, err := source.ReadFile(fsys, path, limitSmall)
	if err != nil {
		return nil
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return nil
	}
	return &v
}

// nvmeByHwmon maps a hwmon directory to the drive that owns it, so that two
// drives whose sensors carry the same label stay apart.
func nvmeByHwmon(fsys fs.FS) map[string]string {
	out := map[string]string{}
	for _, drive := range numbered(fsys, dirNVMe, "nvme") {
		for _, h := range numbered(fsys, dirNVMe+"/"+drive, "hwmon") {
			out[h] = drive
		}
	}
	return out
}
