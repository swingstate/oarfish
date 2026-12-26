package metrics

import (
	"testing"
	"testing/fstest"
)

func sysFile(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

// HW1: the values of a Raspberry Pi 5, as read on one (hand-written files).
func TestBoardReadingsOfAPi5(t *testing.T) {
	fsys := fstest.MapFS{
		"sys/class/hwmon/hwmon0/name":                       sysFile("rpi_volt\n"),
		"sys/class/hwmon/hwmon0/in0_lcrit_alarm":            sysFile("0\n"),
		"sys/class/hwmon/hwmon1/name":                       sysFile("pwmfan\n"),
		"sys/class/hwmon/hwmon1/fan1_input":                 sysFile("3064\n"),
		"sys/class/hwmon/hwmon1/pwm1":                       sysFile("75\n"),
		"sys/class/hwmon/hwmon2/name":                       sysFile("nvme\n"),
		"sys/class/hwmon/hwmon2/temp1_input":                sysFile("60850\n"),
		"sys/class/hwmon/hwmon2/temp1_label":                sysFile("Composite\n"),
		"sys/class/nvme/nvme0/hwmon2/name":                  sysFile("nvme\n"),
		"sys/class/thermal/thermal_zone0/trip_point_0_type": sysFile("critical\n"),
		"sys/class/thermal/thermal_zone0/trip_point_0_temp": sysFile("110000\n"),
		"sys/class/thermal/thermal_zone0/trip_point_1_type": sysFile("active\n"),
		"sys/class/thermal/thermal_zone0/trip_point_1_temp": sysFile("60000\n"),
		"sys/class/thermal/thermal_zone0/trip_point_2_type": sysFile("active\n"),
		"sys/class/thermal/thermal_zone0/trip_point_2_temp": sysFile("50000\n"),
		"proc/device-tree/chosen/power/max_current":         sysFile("\x00\x00\x0b\xb8"),
		"sys/class/rtc/rtc0/battery_voltage":                sysFile("0\n"),
	}
	fans, p := discoverBoard(fsys).read(fsys)
	if len(fans) != 1 || *fans[0].RPM != 3064 || *fans[0].Percent != 29 || *fans[0].StartsAtCelsius != 50 {
		t.Fatalf("fans = %+v", fans)
	}
	if p.Undervoltage == nil || *p.Undervoltage || *p.SupplyMaxMilliamps != 3000 || *p.ClockBatteryMillivolts != 0 {
		t.Fatalf("power = %+v", p)
	}
	if s := discoverSensors(fsys); len(s) != 1 || s[0].Name != "nvme0" {
		t.Fatalf("sensors = %+v", s)
	}
	fsys["sys/class/hwmon/hwmon0/in0_lcrit_alarm"] = sysFile("1\n")
	_, p = discoverBoard(fsys).read(fsys)
	alerts := Evaluate(Snapshot{Power: p}, AlertContext{})
	if len(alerts) != 1 || alerts[0].ID != "undervoltage" || alerts[0].Level != LevelCritical {
		t.Fatalf("alerts = %+v", alerts)
	}
}

func TestBoardReadingsOfNothing(t *testing.T) {
	fans, p := discoverBoard(fstest.MapFS{}).read(fstest.MapFS{})
	if fans == nil || len(fans) != 0 || p != (Power{}) {
		t.Fatalf("fans = %v, power = %+v", fans, p)
	}
}
