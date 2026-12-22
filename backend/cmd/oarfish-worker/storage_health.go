package main

// storage.health (ADR 0018 ST-6a), class storage-health: what the drives say
// about themselves. An NVMe drive answers one reading request with a fixed
// block of 512 bytes; SATA and USB drives are read with the system's smartctl.
// The answers are untrusted. A value that is not reliable is left out, none is
// estimated, and no serial number is taken over.

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"
)

const smartTimeout = 6 * time.Second

// driveHealth is the reading of one drive. A nil value was not reported.
type driveHealth struct {
	Name         string  `json:"name"`
	Warning      bool    `json:"warning"`
	LifePercent  *uint64 `json:"life_percent,omitempty"` // 100 minus the used life
	Celsius      *uint64 `json:"celsius,omitempty"`
	SparePercent *uint64 `json:"spare_percent,omitempty"`
	WrittenBytes *uint64 `json:"written_bytes,omitempty"`
	Hours        *uint64 `json:"hours,omitempty"`
	Starts       *uint64 `json:"starts,omitempty"`
	Unsafe       *uint64 `json:"unsafe,omitempty"`
	MediaErrors  *uint64 `json:"media_errors,omitempty"`
}

// maxCounter keeps every number exact in the browser.
const maxCounter = 1 << 53

func counter(n uint64) *uint64 { n = min(n, maxCounter); return &n }

func (h storageHost) health() []driveHealth {
	out := []driveHealth{}
	names := h.names("/sys/block")
	slices.SortFunc(names, naturalOrder)
	deadline := time.Now().Add(18 * time.Second) // below the broker's wait
	for _, n := range names {
		if !drivePattern.MatchString(n) || h.text("/sys/block/"+n+"/hidden") == "1" || h.number("/sys/block/"+n+"/size") == 0 {
			continue
		}
		if len(out) == maxDrives || time.Now().After(deadline) {
			break
		}
		switch kind, _ := h.kindOf(n); kind {
		case "nvme":
			if block, err := h.nvme(n); err == nil {
				if r, ok := decodeNVMe(block); ok {
					r.Name = n
					out = append(out, r)
				}
			}
		case "sata", "usb", "unknown":
			if !h.exists(smartTool) || strings.HasPrefix(n, "mmcblk") {
				continue
			}
			if r, ok := h.smart(n, kind); ok {
				r.Name = n
				out = append(out, r)
			}
		}
	}
	return out
}

// decodeNVMe reads the SMART / Health Information page (NVMe Base
// Specification, Get Log Page, identifier 02h).
func decodeNVMe(b []byte) (driveHealth, bool) {
	var r driveHealth
	if len(b) != 512 {
		return r, false
	}
	at := func(i int) uint64 { // 16 bytes, little endian
		var n uint64
		for k := 15; k >= 0; k-- {
			if n > math.MaxUint64>>8 {
				return math.MaxUint64
			}
			n = n<<8 | uint64(b[i+k])
		}
		return n
	}
	kelvin := uint64(b[1]) | uint64(b[2])<<8
	spare, threshold, used := uint64(b[3]), uint64(b[4]), uint64(b[5])
	if kelvin < 233 || kelvin > 473 || spare > 100 || threshold > 100 {
		return r, false // not an answer of a drive that works
	}
	r.Celsius = counter(max(kelvin, 273) - 273)
	r.SparePercent = &spare
	r.LifePercent = counter(100 - min(used, 100))
	written := at(48)
	if written > maxCounter/512000 {
		written = maxCounter
	} else {
		written *= 512000
	}
	r.WrittenBytes, r.Starts, r.Hours, r.Unsafe, r.MediaErrors = &written, counter(at(112)), counter(at(128)), counter(at(144)), counter(at(160))
	r.Warning = b[0]&0x3f != 0 || spare < threshold || used >= 90 || *r.MediaErrors > 0
	return r, true
}

// smart runs smartctl on one drive. A sleeping disk is not woken. An adapter
// that the program does not know is tried once with the common way for USB.
func (h storageHost) smart(name, kind string) (driveHealth, bool) {
	args := []string{"--json=c", "--health", "--attributes", "--log=devstat", "--nocheck=standby"}
	r, ok := h.smartRun(append(slices.Clone(args), "/dev/"+name))
	if !ok && kind == "usb" {
		r, ok = h.smartRun(append(args, "--device=sat", "/dev/"+name))
	}
	return r, ok
}

func (h storageHost) smartRun(args []string) (driveHealth, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), smartTimeout)
	defer cancel()
	out, _, err := h.run(ctx, smartTool, args, "")
	if len(out) == 0 && err != nil {
		return driveHealth{}, false
	}
	return parseSmart(out)
}

// parseSmart takes the few values out of the program's answer. Its exit
// status is a set of bits that says less than the answer itself.
func parseSmart(out []byte) (driveHealth, bool) {
	var a struct {
		Status *struct {
			Passed *bool `json:"passed"`
		} `json:"smart_status"`
		Temperature struct {
			Current *int64 `json:"current"`
		} `json:"temperature"`
		PowerOn struct {
			Hours *int64 `json:"hours"`
		} `json:"power_on_time"`
		Starts    *int64 `json:"power_cycle_count"`
		Endurance struct {
			Percent *int64 `json:"current_percent"`
		} `json:"endurance_used"`
		Attributes struct {
			Table []struct {
				ID  int `json:"id"`
				Raw struct {
					Value *int64 `json:"value"`
				} `json:"raw"`
			} `json:"table"`
		} `json:"ata_smart_attributes"`
	}
	var r driveHealth
	if len(out) > maxProgramOutput || json.Unmarshal([]byte(strings.ToValidUTF8(string(out), "")), &a) != nil || a.Status == nil || a.Status.Passed == nil {
		return r, false
	}
	within := func(v *int64, most int64) *uint64 {
		if v == nil || *v < 0 || *v > most {
			return nil
		}
		return counter(uint64(*v))
	}
	r.Warning = !*a.Status.Passed
	r.Celsius = within(a.Temperature.Current, 200)
	r.Hours = within(a.PowerOn.Hours, 1<<24)
	r.Starts = within(a.Starts, 1<<32)
	if used := within(a.Endurance.Percent, 255); used != nil {
		r.LifePercent = counter(100 - min(*used, 100))
		r.Warning = r.Warning || *used >= 90
	}
	var bad uint64
	seen := false
	for _, t := range a.Attributes.Table {
		if t.ID == 197 || t.ID == 198 { // pending and unreadable sectors
			if n := within(t.Raw.Value, 1<<40); n != nil {
				bad, seen = max(bad, *n), true
			}
		}
	}
	if seen {
		r.MediaErrors = &bad
		r.Warning = r.Warning || bad > 0
	}
	return r, true
}
