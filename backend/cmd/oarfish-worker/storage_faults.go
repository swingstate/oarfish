package main

// What the kernel said about failing drives since the system started (ADR 0018
// A4): the lines of its log in the journal that name a drive that went away, a
// failed access, a member an array gave up, or a file system that could not
// read. A line is input: it is matched against the patterns below, cleaned and
// bounded, and the name of the hardware before it is left out.

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxFaults    = 40
	maxFaultText = 240
	// faultLines is how many lines one question may give. Failed accesses can
	// come by the thousand and would push the cause out, so the causes are asked
	// for alone when the first answer is full.
	faultLines = 200
)

// The kinds of a line.
const (
	faultDown  = "down"  // the drive stopped answering; the kernel tries to get it back
	faultLost  = "lost"  // the kernel gave the drive up
	faultIO    = "io"    // one access failed
	faultArray = "array" // an array gave a member up
	faultFS    = "fs"    // a file system could not read or write
)

type storageFault struct {
	At     int64  `json:"at"` // seconds since 1970
	Kind   string `json:"kind"`
	Device string `json:"device"` // the drive or the array, by its kernel name
	Text   string `json:"text"`
}

const (
	faultCauses = `nvme[0-9]+: (controller is down|Disabling device|Removing after probe failure)|rejecting I/O to (offline|dead) device|md/raid[^:]*:md[0-9]+: Disk failure on`
	faultEffect = `(I/O|critical medium|critical target) error, dev [a-z0-9]+, sector|EXT4-fs (error|warning) \(device [a-z0-9]+\): .*error -5|EXT4-fs \([a-z0-9]+\): Remounting filesystem read-only`
)

// faultKinds finds the kind and the device of a message. The device is the
// first group.
var faultKinds = []struct {
	kind string
	form *regexp.Regexp
}{
	{faultDown, regexp.MustCompile(`^nvme (nvme[0-9]{1,4}): controller is down`)},
	{faultLost, regexp.MustCompile(`^nvme (nvme[0-9]{1,4}): (?:Disabling device|Removing after probe failure)`)},
	{faultLost, regexp.MustCompile(`\[(sd[a-z]{1,3})\].*rejecting I/O to (?:offline|dead) device`)},
	{faultArray, regexp.MustCompile(`^md/raid[^:]{0,8}:(md[0-9]{1,7}): Disk failure on`)},
	{faultIO, regexp.MustCompile(`(?:I/O|critical medium|critical target) error, dev ([a-z0-9]{2,24}), sector`)},
	{faultFS, regexp.MustCompile(`^EXT4-fs (?:error|warning) \(device ([a-z0-9]{2,24})\): .*error -5`)},
	{faultFS, regexp.MustCompile(`^EXT4-fs \(([a-z0-9]{2,24})\): Remounting filesystem read-only`)},
}

var (
	// "1798200000.123456 host kernel: message"
	faultLine     = regexp.MustCompile(`^([0-9]{1,12})\.[0-9]+ \S+ kernel: (.*)$`)
	nvmeAlone     = regexp.MustCompile(`^nvme[0-9]{1,4}$`)
	partitionName = regexp.MustCompile(`^((?:nvme[0-9]{1,4}n[0-9]{1,4}|mmcblk[0-9]{1,3})p[0-9]+|(?:sd|vd)[a-z]{1,3}[0-9]+)$`)
)

// faults gives the lines, oldest first. No journal, no program or no line is no
// fault: nothing is made up from it.
func (h storageHost) faults() []storageFault {
	if !h.exists(journalTool) {
		return nil
	}
	found, full := h.kernelFaults(faultCauses + "|" + faultEffect)
	if full {
		causes, _ := h.kernelFaults(faultCauses)
		for _, f := range found {
			if !slices.Contains(causes, f) {
				causes = append(causes, f)
			}
		}
		found = causes
	}
	// The causes come first when not everything fits.
	slices.SortStableFunc(found, func(a, b storageFault) int { return faultRank(a) - faultRank(b) })
	found = found[:min(len(found), maxFaults)]
	slices.SortStableFunc(found, func(a, b storageFault) int { return int(a.At - b.At) })
	return found
}

func faultRank(f storageFault) int {
	if f.Kind == faultIO || f.Kind == faultFS {
		return 1
	}
	return 0
}

// kernelFaults asks the journal once. The newest lines come first; they are
// given back oldest first. full says that there may be more.
func (h storageHost) kernelFaults(pattern string) (out []storageFault, full bool) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	raw, exit, err := h.run(ctx, journalTool, []string{"--dmesg", "--boot", "--quiet", "--no-pager", "--output=short-unix",
		"--lines=" + strconv.Itoa(faultLines), "--case-sensitive=yes", "--grep=" + pattern}, "")
	if err != nil || exit != 0 {
		return nil, false
	}
	n := 0
	for line := range strings.Lines(string(raw)) {
		m := faultLine.FindStringSubmatch(strings.TrimRight(line, "\n"))
		if m == nil {
			continue // the second line of a message
		}
		n++
		at, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || at <= 0 {
			continue
		}
		for _, k := range faultKinds {
			if d := k.form.FindStringSubmatch(m[2]); d != nil {
				out = append(out, storageFault{At: at, Kind: k.kind, Device: h.wholeDrive(d[1]), Text: cleanText(m[2], maxFaultText)})
				break
			}
		}
	}
	slices.Reverse(out)
	return out, n >= faultLines
}

// wholeDrive is the drive of a partition or of an NVMe controller.
func (h storageHost) wholeDrive(name string) string {
	if nvmeAlone.MatchString(name) {
		for _, b := range h.names("/sys/block") {
			if strings.HasPrefix(b, name+"n") {
				return b
			}
		}
		return name + "n1"
	}
	if partitionName.MatchString(name) {
		name = strings.TrimRight(name, "0123456789")
		if strings.HasPrefix(name, "nvme") || strings.HasPrefix(name, "mmcblk") {
			name = strings.TrimSuffix(name, "p")
		}
	}
	return name
}
