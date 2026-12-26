// Package detector combines hardware, operating system, capabilities and the
// profile registry into one result and computes the support tier. It is the
// only package that knows about all of them; hardware and operating_system do
// not know about each other. Detection runs once; only the CPU temperature is
// read again on request.
package detector

import (
	"io/fs"
	"sync"

	"github.com/swingstate/oarfish/backend/internal/platform/capabilities"
	"github.com/swingstate/oarfish/backend/internal/platform/hardware"
	"github.com/swingstate/oarfish/backend/internal/platform/operating_system"
	"github.com/swingstate/oarfish/backend/internal/platform/profiles"
)

// ProfileRef names the profile that matched the hardware.
type ProfileRef struct {
	ID        string
	Version   string
	MatchedBy string
	// Sensors are the names the board profile binds, never nil.
	Sensors []string
	// SupplyRequiredMilliamps is from the board profile, 0 when not said.
	SupplyRequiredMilliamps int
}

// Result is the cached outcome of detection.
type Result struct {
	Hardware     hardware.Info
	OS           operating_system.Info
	Capabilities []capabilities.Capability
	BootMedium   capabilities.BootMedium
	Profile      ProfileRef
	// SoCFamily is the SoC family from the matched SoC profile if there is
	// one, else what hardware detection found.
	SoCFamily string
	Support   Support
	// InstalledMemoryBytes is the memory on the board from the matched board
	// profile, 0 when no board profile matched or the profile does not say.
	InstalledMemoryBytes uint64
	// ProfileList is the number of the installed board profile list, 0 for
	// the built-in profiles; ProfilesSkipped counts what it holds that this
	// program does not understand (ADR 0026).
	ProfileList, ProfilesSkipped int
}

// Detector holds the detection result and the temperature sensor.
type Detector struct {
	fsys fs.FS
	env  hardware.Env

	mu     sync.RWMutex
	result Result
	sensor *capabilities.Sensor
}

// New runs detection once. It never fails: whatever cannot be determined
// becomes an unavailable capability or a lower support tier with a reason.
func New(fsys fs.FS, env hardware.Env, reg *profiles.Registry) *Detector {
	hw := hardware.Detect(fsys, env)
	osInfo := operating_system.Detect(fsys)
	caps := capabilities.Detect(fsys)
	match := reg.Match(hw.Compatible, hw.Model)

	soc := hw.SoCFamily
	if match.SoC != nil {
		soc = match.SoC.SoCFamily
	}
	sensors := []string{}
	if match.IsBoard() {
		for _, b := range match.Profile.SensorBindings {
			sensors = append(sensors, b.Sensor)
		}
	}
	var installed uint64
	if match.IsBoard() && match.Profile.InstalledMemoryMiB > 0 {
		installed = uint64(match.Profile.InstalledMemoryMiB) << 20
	}
	return &Detector{
		fsys: fsys, env: env,
		result: Result{
			Hardware:     hw,
			OS:           osInfo,
			Capabilities: caps.List,
			BootMedium:   caps.BootMedium,
			Profile: ProfileRef{
				ID:        match.Profile.ProfileID,
				Version:   match.Profile.Version,
				MatchedBy: match.MatchedBy,
				Sensors:   sensors,

				SupplyRequiredMilliamps: match.Profile.SupplyRequiredMilliamps,
			},
			SoCFamily: soc,
			Support:   computeSupport(hw, osInfo, caps, match),

			InstalledMemoryBytes: installed,
		},
		sensor: caps.Temperature,
	}
}

// Result returns the cached detection result.
func (d *Detector) Result() Result {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.result
}

// Reload runs detection again with other profiles (ADR 0026).
func (d *Detector) Reload(reg *profiles.Registry, list, skipped int) {
	n := New(d.fsys, d.env, reg)
	n.result.ProfileList, n.result.ProfilesSkipped = list, skipped
	d.mu.Lock()
	defer d.mu.Unlock()
	d.result, d.sensor = n.result, n.sensor
}

// CPUTemperature reads the CPU temperature now. ok is false if there is no
// usable sensor or the reading failed.
func (d *Detector) CPUTemperature() (celsius float64, ok bool) {
	d.mu.RLock()
	sensor := d.sensor
	d.mu.RUnlock()
	return sensor.Celsius()
}
