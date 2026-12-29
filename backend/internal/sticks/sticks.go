// Package sticks lists the USB serial sticks of the hardware (radio sticks for
// Zigbee and the like) from the kernel's tables below /sys. It needs no right
// and opens no device (ADR 0019 A25).
package sticks

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Stick is one USB serial port. ID is "vendor:product:serial:interface"; the
// serial is empty for a stick that has none.
type Stick struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Tty is the kernel's name, "ttyUSB0"; it changes when a stick is plugged
	// in again.
	Tty string `json:"-"`
}

// Every part of an ID goes into a udev rule, so each is of a closed form.
var (
	reID     = regexp.MustCompile(`^([0-9a-f]{4}):([0-9a-f]{4}):([A-Za-z0-9_.-]{0,64}):([0-9a-f]{2})$`)
	reTty    = regexp.MustCompile(`^tty(USB|ACM)[0-9]{1,3}$`)
	reSerial = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
)

const maxSticks = 16

// Parts splits a valid ID.
func Parts(id string) (vendor, product, serial, iface string, ok bool) {
	m := reID.FindStringSubmatch(id)
	if m == nil {
		return "", "", "", "", false
	}
	return m[1], m[2], m[3], m[4], true
}

// List answers the sticks below root+"/sys/class/tty". Two that cannot be told
// apart are left out: a rule for one would open the other.
func List(root string) []Stick {
	found, count := []Stick{}, map[string]int{}
	entries, err := os.ReadDir(filepath.Join(root, "/sys/class/tty"))
	if err != nil {
		return found
	}
	for _, e := range entries {
		if !reTty.MatchString(e.Name()) || len(found) == maxSticks {
			continue
		}
		s, ok := read(root, e.Name())
		if ok {
			found, count[s.ID] = append(found, s), count[s.ID]+1
		}
	}
	return slices.DeleteFunc(found, func(s Stick) bool { return count[s.ID] > 1 })
}

// read walks from the port up to the USB interface and the USB device.
func read(root, tty string) (Stick, bool) {
	dir, err := filepath.EvalSymlinks(filepath.Join(root, "/sys/class/tty", tty, "device"))
	if err != nil {
		return Stick{}, false
	}
	iface := ""
	for range 4 {
		if iface == "" {
			iface = attr(dir, "bInterfaceNumber")
		}
		if vendor := attr(dir, "idVendor"); vendor != "" {
			serial := attr(dir, "serial")
			if !reSerial.MatchString(serial) {
				serial = ""
			}
			id := vendor + ":" + attr(dir, "idProduct") + ":" + serial + ":" + iface
			name := strings.TrimSpace(attr(dir, "manufacturer") + " " + attr(dir, "product"))
			if name == "" {
				name = "USB " + vendor + ":" + attr(dir, "idProduct")
			}
			return Stick{ID: id, Name: name, Tty: tty}, reID.MatchString(id)
		}
		dir = filepath.Dir(dir)
	}
	return Stick{}, false
}

// attr is one value of sysfs, without its line end and unprintable characters.
func attr(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || len(b) > 256 {
		return ""
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, string(b)))
}
