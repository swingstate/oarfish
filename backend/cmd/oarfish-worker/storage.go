package main

// The look at the drives (ADR 0018 ST-2, ST-3; ST2): storage.drives, class
// storage-read, and the same look at the chosen drives in the class storage,
// right before it writes. Everything is found at run time in sysfs, the mount
// table and the content of the drives; no model, size, count, board or name of
// a distribution is compiled in. What a drive or a program says is untrusted:
// bounded, checked and cleaned. Serial numbers and WWNs are never read.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	classStorageRead   = "storage-read"
	classStorageHealth = "storage-health"
	classStorage       = "storage"
	classStorageTools  = "storage-tools"

	opStorageDrives      = "storage.drives"
	opStorageHealth      = "storage.health"
	opStorageMount       = "storage.mount"
	opStorageUnmount     = "storage.unmount"
	opStorageFormat      = "storage.format"
	opStorageArrayCreate = "storage.array_create"
	opStorageArrayAdd    = "storage.array_add"
	opStorageArrayRemove = "storage.array_remove"
	// ADR 0018 A3.
	opStorageArrayFormat    = "storage.array_format"
	opStorageArrayCheck     = "storage.array_check"
	opStorageArrayCheckStop = "storage.array_check_stop"
	opStorageToolInstall    = "storage.tool_install"

	blkidTool   = "/usr/sbin/blkid"
	journalTool = "/usr/bin/journalctl"

	maxDrives     = 16
	maxVolumes    = 16 // of one drive
	maxArrays     = 8
	maxSysfsFile  = 4 << 10
	maxMountTable = 1 << 20
	probeTimeout  = 10 * time.Second

	// arrayPrefix starts the name of a mirror that Oarfish made.
	arrayPrefix = "oarfish-"
)

// The states of a drive (ST-2).
const (
	driveSystem    = "system"
	driveEmpty     = "empty"
	driveAvailable = "available"
	driveMounted   = "mounted"
	driveInArray   = "array"
	driveOther     = "other"
	driveBusy      = "busy"
	driveFailed    = "failed"
)

// The reasons of busy and failed.
const (
	reasonMounted    = "mounted"        // by the system or an administrator
	reasonHeld       = "held"           // by another device
	reasonNoMedium   = "no_medium"      // no size
	reasonReadOnly   = "read_only"      // the kernel refuses to write
	reasonUnreadable = "unreadable"     // it cannot be opened or read
	reasonNoRoot     = "system_unknown" // the drive of / was not found: nothing is offered
)

// volume is one file system: on a drive, a partition or an array.
type volume struct {
	ID       string `json:"id"`
	Name     string `json:"name"` // the kernel name
	FS       string `json:"fs"`
	Label    string `json:"label"`
	Size     uint64 `json:"size"`
	Mount    string `json:"mount"` // "" when it is not mounted
	ReadOnly bool   `json:"read_only"`
	// Unit: the mount belongs to a unit with the text Oarfish writes. Whether
	// Oarfish made it is the broker's list.
	Unit bool   `json:"unit"`
	UUID string `json:"uuid"`
}

type drive struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Model     string   `json:"model"`
	Size      uint64   `json:"size"`
	Removable bool     `json:"removable"`
	Link      string   `json:"link"`
	State     string   `json:"state"`
	Reason    string   `json:"reason"`
	Content   []string `json:"content"`
	Array     string   `json:"array"` // the kernel name of the array it belongs to
	Volumes   []volume `json:"volumes"`
	seq       string
	parts     []string
}

type array struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"` // the kernel name
	Label    string   `json:"label"`
	Level    string   `json:"level"`
	Size     uint64   `json:"size"`
	Active   bool     `json:"active"`
	Slots    int      `json:"slots"`
	Degraded int      `json:"degraded"`
	System   bool     `json:"system"`
	Members  []string `json:"members"` // the drives
	UUID     string   `json:"uuid"`
	Volume   *volume  `json:"volume"`
	// Check is the last data check since the system started, if there was one.
	Check  *arrayCheck `json:"check,omitempty"`
	slaves []string
}

// arrayCheck is how a data check ended (ADR 0018 A3): the time from the
// kernel's line in the journal, and the sectors in which the copies differed.
type arrayCheck struct {
	At     int64  `json:"at"` // seconds since 1970
	Done   bool   `json:"done"`
	Errors uint64 `json:"errors"`
}

// driveList is what storage.drives answers.
type driveList struct {
	Drives  []drive  `json:"drives"`
	More    int      `json:"more"` // drives beyond maxDrives
	Arrays  []array  `json:"arrays"`
	Formats []string `json:"formats"` // the file systems this system can make and mount
	RAID    string   `json:"raid"`    // ready, missing (the program) or unsupported (the kernel)
	SMART   string   `json:"smart"`   // ready or missing
	Owner   bool     `json:"owner"`   // there is exactly one ordinary account
	// Faults is what the kernel said about failing drives since the start.
	Faults []storageFault `json:"faults,omitempty"`
}

// storageHost is the system as the storage classes see it. root is "" in
// production; the tests use a tree of their own and fake programs.
type storageHost struct {
	root      string
	updateDir string
	run       func(ctx context.Context, program string, args []string, stdin string) (out []byte, exit int, err error)
	// claim opens the device exclusively for reading and gives its disk
	// sequence number; busy is true when the kernel refuses because it is in use.
	claim func(name string) (seq string, busy bool, err error)
	// hold keeps the device from being replaced under its name.
	hold  func(name string) (release func(), err error)
	nvme  func(name string) ([]byte, error)
	wait  func(d time.Duration)
	chown func(path string, uid, gid int) error
}

var storageFrom = func() storageHost { return productionStorage() }

func (h storageHost) path(p string) string { return h.root + p }

func (h storageHost) exists(p string) bool { _, err := os.Stat(h.path(p)); return err == nil }

// text reads one small file of sysfs or procfs, trimmed; "" when it cannot.
func (h storageHost) text(p string) string {
	data, err := readBounded(h.path(p), maxSysfsFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (h storageHost) number(p string) uint64 {
	n, err := strconv.ParseUint(h.text(p), 10, 63)
	if err != nil {
		return 0
	}
	return n
}

func (h storageHost) names(dir string) []string {
	ents, err := os.ReadDir(h.path(dir))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

var (
	drivePattern = regexp.MustCompile(`^(nvme[0-9]{1,4}n[0-9]{1,4}|sd[a-z]{1,3}|mmcblk[0-9]{1,3}|vd[a-z]{1,3})$`)
	arrayPattern = regexp.MustCompile(`^md[0-9]{1,7}$`)
	blockPattern = regexp.MustCompile(`^[a-zA-Z0-9_!.-]{1,32}$`)
	usbPath      = regexp.MustCompile(`/usb[0-9]+/`)
	ataPath      = regexp.MustCompile(`/ata[0-9]+/`)
	pcieSpeed    = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9])? GT/s`)
	uuidPattern  = regexp.MustCompile(`^[0-9A-Za-z-]{4,40}$`)
)

// mountTypes are the file systems of ST-5: what blkid calls them, and the type
// the kernel mounts them with.
var mountTypes = map[string]string{"ext4": "ext4", "exfat": "exfat", "vfat": "vfat", "ntfs": "ntfs3", "btrfs": "btrfs", "xfs": "xfs"}

// ---- the mount table and the system drive --------------------------------------

type mountLine struct {
	dev, root, point, fs, source string
	readOnly                     bool
}

// parseMountTable reads the mount table (proc_pid_mountinfo(5)).
func parseMountTable(data []byte) []mountLine {
	var out []mountLine
	for line := range strings.Lines(string(data)) {
		left, right, ok := strings.Cut(strings.TrimRight(line, "\n"), " - ")
		f, g := strings.Fields(left), strings.Fields(right)
		if !ok || len(f) < 6 || len(g) < 2 {
			continue
		}
		super := ""
		if len(g) > 2 {
			super = g[2]
		}
		ro := slices.Contains(strings.Split(super, ","), "ro")
		out = append(out, mountLine{dev: f[2], root: f[3], point: unescapeOctal(f[4]), fs: g[0], source: unescapeOctal(g[1]), readOnly: ro})
	}
	return out
}

func unescapeOctal(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// systemPlaces are the mount points that make a drive the system's: itself
// and, for those marked, what is mounted below.
var systemPlaces = map[string]bool{"/": false, "/boot": true, "/efi": true, "/usr": true, "/var": true, "/etc": true, "/opt": true,
	"/root": true, "/home": false, "/srv": false, "/nix": true}

func isSystemPlace(p string) bool {
	if _, ok := systemPlaces[p]; ok {
		return true
	}
	for place, below := range systemPlaces {
		if below && strings.HasPrefix(p, place+"/") {
			return true
		}
	}
	return false
}

// blockOf is the kernel name of the block device of a mount: from its number,
// and from its source where the number is anonymous (btrfs).
func (h storageHost) blockOf(m mountLine) string {
	if link, err := os.Readlink(h.path("/sys/dev/block/" + m.dev)); err == nil && blockPattern.MatchString(path.Base(link)) {
		return path.Base(link)
	}
	return h.blockOfPath(m.source)
}

// blockOfPath is the kernel name behind a path below /dev.
func (h storageHost) blockOfPath(p string) string {
	if !strings.HasPrefix(p, "/dev/") {
		return ""
	}
	for range 4 {
		if b := path.Base(p); blockPattern.MatchString(b) && h.exists("/sys/class/block/"+b) {
			return b
		}
		link, err := os.Readlink(h.path(p))
		if err != nil {
			return ""
		}
		if !path.IsAbs(link) {
			link = path.Join(path.Dir(p), link)
		}
		p = link
	}
	return ""
}

// lookup is one look at the system.
type lookup struct {
	h        storageHost
	mounts   []mountLine
	mounted  map[string][]mountLine // by kernel name
	system   map[string]bool        // drives and arrays of the running system
	rootSeen bool
}

// disksBelow adds every drive below a block device: through partitions,
// mirrors, mapped devices and the files of loop devices. ok is false when the
// way ends at nothing known.
func (l *lookup) disksBelow(name string, into map[string]bool, depth int) (ok bool) {
	if name == "" || depth > 8 {
		return false
	}
	sys := "/sys/class/block/" + name
	if !l.h.exists(sys) {
		return false
	}
	if l.h.exists(sys + "/partition") {
		link, err := filepath.EvalSymlinks(l.h.path(sys))
		if err != nil {
			return false
		}
		return l.disksBelow(filepath.Base(filepath.Dir(link)), into, depth+1)
	}
	into[name] = true
	if slaves := l.h.names(sys + "/slaves"); len(slaves) > 0 {
		all := true
		for _, s := range slaves {
			all = l.disksBelow(s, into, depth+1) && all
		}
		return all
	}
	if strings.HasPrefix(name, "loop") {
		return l.disksBelow(l.holding(l.h.text(sys+"/loop/backing_file")), into, depth+1)
	}
	return drivePattern.MatchString(name) || strings.HasPrefix(name, "zram")
}

// holding is the block device of the file system that holds a path.
func (l *lookup) holding(p string) string {
	if !path.IsAbs(p) {
		return ""
	}
	best, found := mountLine{}, false
	for _, m := range l.mounts {
		if (m.point == "/" || p == m.point || strings.HasPrefix(p, m.point+"/")) && (!found || len(m.point) >= len(best.point)) {
			best, found = m, true
		}
	}
	if !found {
		return ""
	}
	return l.h.blockOf(best)
}

// btrfsPeers are all devices of the btrfs that name belongs to.
func (l *lookup) btrfsPeers(name string) []string {
	for _, id := range l.h.names("/sys/fs/btrfs") {
		if devs := l.h.names("/sys/fs/btrfs/" + id + "/devices"); slices.Contains(devs, name) {
			return devs
		}
	}
	return nil
}

// newLookup reads the tables and finds the drives of the running system (ST-3).
func (h storageHost) newLookup() *lookup {
	l := &lookup{h: h, mounted: map[string][]mountLine{}, system: map[string]bool{}}
	data, err := readBounded(h.path("/proc/self/mountinfo"), maxMountTable)
	if err != nil {
		return l
	}
	l.mounts = parseMountTable(data)
	complete := true
	for _, m := range l.mounts {
		name := h.blockOf(m)
		if name == "" {
			// A system place that is on no block device, such as an overlay.
			if m.point == "/" {
				complete = false
			}
			continue
		}
		names := []string{name}
		if m.fs == "btrfs" {
			for _, p := range l.btrfsPeers(name) {
				if p != name {
					names = append(names, p)
				}
			}
		}
		for _, n := range names {
			l.mounted[n] = append(l.mounted[n], m)
			if isSystemPlace(m.point) {
				if ok := l.disksBelow(n, l.system, 0); m.point == "/" {
					l.rootSeen = true
					complete = complete && ok
				}
			}
		}
	}
	swaps, err := readBounded(h.path("/proc/swaps"), 64<<10)
	if err != nil && h.exists("/proc/swaps") {
		complete = false
	}
	first := true
	for line := range strings.Lines(string(swaps)) {
		if first {
			first = false
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		p := unescapeOctal(f[0])
		name := h.blockOfPath(p)
		if f[1] == "file" {
			name = l.holding(p)
		}
		complete = l.disksBelow(name, l.system, 0) && complete
	}
	l.rootSeen = l.rootSeen && complete
	return l
}

// ---- what is on a device ----------------------------------------------------------

type signature struct{ fsType, usage, label, uuid, table string }

// probe runs blkid on one device. An empty device has the zero signature; ok
// is false when the device could not be read or has contradicting signatures.
func (h storageHost) probe(name string) (signature, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	out, exit, err := h.run(ctx, blkidTool, []string{"-p", "-o", "udev", "/dev/" + name}, "")
	switch {
	case exit == 2 && len(strings.TrimSpace(string(out))) == 0:
		return signature{}, true
	case err != nil || exit != 0:
		return signature{}, false
	}
	return parseProbe(out)
}

// parseProbe reads the lines of `blkid -p -o udev`.
func parseProbe(out []byte) (signature, bool) {
	var s signature
	if len(out) > 16<<10 {
		return s, false
	}
	for line := range strings.Lines(string(out)) {
		k, v, ok := strings.Cut(strings.TrimRight(line, "\n"), "=")
		if !ok {
			continue
		}
		switch k {
		case "ID_FS_TYPE":
			s.fsType = plainToken(v)
		case "ID_FS_USAGE":
			s.usage = plainToken(v)
		case "ID_FS_LABEL_ENC":
			s.label = cleanText(unescapeHex(v), 32)
		case "ID_FS_UUID":
			if uuidPattern.MatchString(v) {
				s.uuid = v
			}
		case "ID_PART_TABLE_TYPE":
			s.table = plainToken(v)
		case "ID_FS_AMBIVALENT":
			return signature{}, false
		}
	}
	return s, true
}

func plainToken(v string) string {
	if len(v) > 32 {
		return "unknown"
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return "unknown"
		}
	}
	return v
}

func unescapeHex(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			if n, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// cleanText makes a text of a drive safe to show: printable characters only,
// at most n of them.
func cleanText(s string, n int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	var b strings.Builder
	for _, r := range s {
		if n == 0 {
			break
		}
		if !unicode.IsPrint(r) {
			continue
		}
		b.WriteRune(r)
		n--
	}
	return strings.TrimSpace(b.String())
}

func identity(parts ...string) string {
	sum := sha256.Sum256([]byte("oarfish-storage-1\n" + strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:16])
}

// ---- the list -----------------------------------------------------------------------

// look finds the drives and arrays. only limits it to the named drives and
// arrays, for a worker that may open nothing else; nil is everything.
func (h storageHost) look(only []string) driveList {
	l := h.newLookup()
	wanted := func(n string) bool { return only == nil || slices.Contains(only, n) }
	list := driveList{Drives: []drive{}, Arrays: []array{}, Formats: h.formats(), RAID: h.raidSupport(), SMART: "missing"}
	if h.exists(smartTool) {
		list.SMART = "ready"
	}
	_, _, list.Owner = h.account()
	if only == nil {
		list.Faults = h.faults()
	}
	blocks := h.names("/sys/block")
	slices.SortFunc(blocks, naturalOrder)
	for _, n := range blocks {
		if arrayPattern.MatchString(n) && wanted(n) && len(list.Arrays) < maxArrays && l.h.number("/sys/block/"+n+"/md/raid_disks") > 0 {
			list.Arrays = append(list.Arrays, l.array(n))
		}
	}
	// The system drives first, so that a list that is cut still has them.
	var names []string
	for _, n := range blocks {
		if drivePattern.MatchString(n) && h.text("/sys/block/"+n+"/hidden") != "1" && wanted(n) {
			names = append(names, n)
		}
	}
	slices.SortStableFunc(names, func(a, b string) int {
		switch sa, sb := l.system[a], l.system[b]; {
		case sa == sb:
			return 0
		case sa:
			return -1
		}
		return 1
	})
	for _, n := range names {
		if len(list.Drives) == maxDrives {
			list.More++
			continue
		}
		list.Drives = append(list.Drives, l.drive(n))
	}
	return list
}

// naturalOrder sorts sda, sdb, sdaa and mmcblk2, mmcblk10 as a person would.
func naturalOrder(a, b string) int {
	if len(a) != len(b) && strings.TrimRight(a, "0123456789") == strings.TrimRight(b, "0123456789") || strings.HasPrefix(a, "sd") && strings.HasPrefix(b, "sd") && len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

func (l *lookup) partitions(name string) []string {
	var out []string
	for _, n := range l.h.names("/sys/block/" + name) {
		if strings.HasPrefix(n, name) && blockPattern.MatchString(n) && l.h.exists("/sys/block/"+name+"/"+n+"/partition") {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, naturalOrder)
	return out
}

// mountOf is where a device is mounted: the file system itself, not a folder
// of it, and the shortest place.
func (l *lookup) mountOf(name string) (m mountLine, found bool) {
	for _, e := range l.mounted[name] {
		if e.root != "/" && e.fs != "btrfs" {
			continue
		}
		if !found || len(e.point) < len(m.point) {
			m, found = e, true
		}
	}
	return m, found
}

func (l *lookup) volume(name, seq string, s signature) volume {
	v := volume{Name: name, FS: s.fsType, Label: s.label, UUID: s.uuid, Size: l.h.number("/sys/class/block/"+name+"/size") * 512}
	if m, ok := l.mountOf(name); ok {
		v.Mount, v.ReadOnly = cleanText(m.point, 255), m.readOnly
		if n, ok := strings.CutPrefix(m.point, "/mnt/"); ok && validVolumeName(n) {
			u, ok := l.h.readUnit(n)
			v.Unit = ok && u.uuid == s.uuid
		}
	}
	v.ID = identity("volume", name, seq, strconv.FormatUint(v.Size, 10), s.fsType, s.uuid, s.label, v.Mount)
	return v
}

func mountable(s signature) bool {
	return s.usage == "filesystem" && mountTypes[s.fsType] != "" && s.uuid != ""
}

func (l *lookup) drive(name string) drive {
	h, sys := l.h, "/sys/block/"+name
	d := drive{Name: name, Size: h.number(sys+"/size") * 512, Removable: h.text(sys+"/removable") == "1", Content: []string{}, Volumes: []volume{},
		seq: h.text(sys + "/diskseq"), parts: l.partitions(name)}
	d.Kind, d.Link = h.kindOf(name)
	d.Model = cleanText(h.text(sys+"/device/model"), 64)
	if d.Model == "" {
		d.Model = cleanText(h.text(sys+"/device/name"), 64) // SD and eMMC
	}
	var sigs []string
	sigs, d.State, d.Reason = l.judge(&d)
	d.ID = identity(slices.Concat([]string{"drive", name, d.seq, strconv.FormatUint(d.Size, 10), d.State, d.Array}, sigs)...)
	return d
}

// judge finds the state of a drive and what is on it.
func (l *lookup) judge(d *drive) (sigs []string, state, reason string) {
	h, sys := l.h, "/sys/block/"+d.Name
	all := append([]string{d.Name}, d.parts...)
	if l.system[d.Name] {
		for _, n := range all {
			if m, ok := l.mountOf(n); ok && len(d.Volumes) < maxVolumes {
				d.Volumes = append(d.Volumes, l.volume(n, d.seq, signature{fsType: plainToken(m.fs)}))
			}
		}
		return nil, driveSystem, ""
	}
	held, mounted, foreign := false, false, false
	for _, n := range all {
		for _, holder := range h.names("/sys/class/block/" + n + "/holders") {
			if arrayPattern.MatchString(holder) && d.Array == "" {
				d.Array = holder
			} else if holder != d.Array {
				held = true
			}
		}
		mounted = mounted || len(l.mounted[n]) > 0
	}
	switch {
	case !l.rootSeen:
		return nil, driveBusy, reasonNoRoot
	case d.Size == 0:
		return nil, driveFailed, reasonNoMedium
	case h.text(sys+"/ro") == "1":
		return nil, driveFailed, reasonReadOnly
	}
	// The kernel's own word on whether something uses the drive.
	if _, busy, err := h.claim(d.Name); err != nil && !busy {
		return nil, driveFailed, reasonUnreadable
	} else if busy && !mounted && d.Array == "" {
		held = true
	}
	unknown := false
	note := func(what string) {
		if what != "" && !slices.Contains(d.Content, what) && len(d.Content) < 8 {
			d.Content = append(d.Content, what)
		}
	}
	for _, n := range all {
		s, ok := h.probe(n)
		if !ok {
			unknown = true
			note("unknown")
		}
		sigs = append(sigs, strings.Join([]string{n, strconv.FormatUint(h.number("/sys/class/block/"+n+"/size"), 10), s.table, s.fsType, s.usage, s.uuid, s.label}, " "))
		note(s.table)
		note(s.fsType)
		if mountable(s) && len(d.Volumes) < maxVolumes {
			v := l.volume(n, d.seq, s)
			d.Volumes = append(d.Volumes, v)
			foreign = foreign || v.Mount != "" && !v.Unit
		} else if len(l.mounted[n]) > 0 {
			foreign = true
		}
	}
	switch {
	case held:
		return sigs, driveBusy, reasonHeld
	case d.Array != "":
		return sigs, driveInArray, ""
	case mounted && foreign:
		return sigs, driveBusy, reasonMounted
	case mounted:
		return sigs, driveMounted, ""
	case len(d.Volumes) > 0:
		return sigs, driveAvailable, ""
	case unknown || len(d.Content) > 0:
		return sigs, driveOther, ""
	}
	return sigs, driveEmpty, ""
}

func (l *lookup) array(name string) array {
	h, sys := l.h, "/sys/block/"+name
	a := array{Name: name, Level: plainToken(h.text(sys + "/md/level")), Size: h.number(sys+"/size") * 512, Members: []string{},
		Slots: int(min(h.number(sys+"/md/raid_disks"), 64)), Degraded: int(min(h.number(sys+"/md/degraded"), 64)), System: l.system[name]}
	switch h.text(sys + "/md/array_state") {
	case "clean", "active", "active-idle", "write-pending", "readonly", "read-auto":
		a.Active = true
	}
	a.slaves = h.names(sys + "/slaves")
	slices.SortFunc(a.slaves, naturalOrder)
	for _, s := range a.slaves {
		into := map[string]bool{}
		l.disksBelow(s, into, 0)
		for n := range into {
			if drivePattern.MatchString(n) && !slices.Contains(a.Members, n) {
				a.Members = append(a.Members, n)
			}
		}
		if a.UUID == "" && !a.System {
			if s, ok := h.probe(s); ok && s.fsType == "linux_raid_member" {
				a.UUID = s.uuid
				// "host:name", or the name alone.
				a.Label = s.label[strings.LastIndex(s.label, ":")+1:]
			}
		}
	}
	slices.SortFunc(a.Members, naturalOrder)
	if a.Active && !a.System {
		if s, ok := h.probe(name); ok && mountable(s) {
			v := l.volume(name, h.text(sys+"/diskseq"), s)
			a.Volume = &v
		}
	}
	a.Check = h.lastCheck(name)
	a.ID = identity(slices.Concat([]string{"array", name, a.UUID, strconv.Itoa(a.Slots), strconv.Itoa(a.Degraded)}, a.slaves)...)
	return a
}

// kindOf reads the kind of a drive and its connection from sysfs.
func (h storageHost) kindOf(name string) (kind, link string) {
	real, err := filepath.EvalSymlinks(h.path("/sys/block/" + name))
	if err != nil {
		return "unknown", ""
	}
	below := strings.TrimPrefix(real, h.root)
	usb := usbPath.MatchString(below)
	switch {
	case usb:
		kind = "usb"
		// The nearest device above with a speed is the USB device itself.
		for dir := path.Dir(below); len(dir) > len("/sys"); dir = path.Dir(dir) {
			if n := h.number(dir + "/speed"); n > 0 {
				return kind, "USB " + strconv.FormatUint(n, 10) + " Mbit/s"
			}
		}
	case strings.HasPrefix(name, "nvme"):
		kind = "nvme"
		speed, width := h.text("/sys/block/"+name+"/device/device/current_link_speed"), h.number("/sys/block/"+name+"/device/device/current_link_width")
		if m := pcieSpeed.FindString(speed); m != "" && width > 0 && width <= 32 {
			return kind, "PCIe " + m + " x" + strconv.FormatUint(width, 10)
		}
	case strings.HasPrefix(name, "mmcblk"):
		kind = map[string]string{"SD": "sd", "MMC": "emmc"}[h.text("/sys/block/"+name+"/device/type")]
	case strings.HasPrefix(name, "vd"), strings.Contains(below, "/virtio"):
		kind = "virtual"
	case ataPath.MatchString(below):
		kind = "sata"
	}
	if kind == "" {
		kind = "unknown"
	}
	return kind, ""
}

// ---- what the system can do -----------------------------------------------------------

// makers are the programs that make a file system, in the order of the page.
var makers = []struct{ fs, program string }{
	{"ext4", "/usr/sbin/mkfs.ext4"}, {"exfat", "/usr/sbin/mkfs.exfat"}, {"btrfs", "/usr/sbin/mkfs.btrfs"}, {"xfs", "/usr/sbin/mkfs.xfs"},
}

func makerOf(fs string) string {
	for _, m := range makers {
		if m.fs == fs {
			return m.program
		}
	}
	return ""
}

func (h storageHost) formats() []string {
	out := []string{}
	for _, m := range makers {
		if h.exists(m.program) && h.kernelHas(m.fs) {
			out = append(out, m.fs)
		}
	}
	return out
}

// kernelHas: the kernel has a file system or a module, built in or loadable.
func (h storageHost) kernelHas(module string) bool {
	if data, err := readBounded(h.path("/proc/filesystems"), 64<<10); err == nil && slices.Contains(strings.Fields(string(data)), module) {
		return true
	}
	if h.exists("/sys/module/" + module) {
		return true
	}
	release := h.text("/proc/sys/kernel/osrelease")
	if release == "" || strings.Contains(release, "/") {
		return false
	}
	for _, f := range []string{"modules.builtin", "modules.dep"} {
		for _, dir := range []string{"/usr/lib/modules/", "/lib/modules/"} {
			data, err := readBounded(h.path(dir+release+"/"+f), 8<<20)
			if err == nil && strings.Contains(string(data), "/"+module+".ko") {
				return true
			}
		}
	}
	return false
}

func (h storageHost) raidSupport() string {
	switch {
	case !h.kernelHas("raid1"):
		return "unsupported"
	case !h.exists(mdadmTool):
		return "missing"
	}
	return "ready"
}

// account is the one ordinary login account; ok is false with none or several.
func (h storageHost) account() (uid, gid int, ok bool) {
	data, err := readBounded(h.path("/etc/passwd"), 1<<20)
	if err != nil {
		return 0, 0, false
	}
	n := 0
	for line := range strings.Lines(string(data)) {
		f := strings.Split(strings.TrimRight(line, "\n"), ":")
		if len(f) != 7 {
			continue
		}
		u, err1 := strconv.Atoi(f[2])
		g, err2 := strconv.Atoi(f[3])
		shell := path.Base(f[6])
		if err1 != nil || err2 != nil || u < 1000 || u >= 60000 || g < 0 || shell == "nologin" || shell == "false" {
			continue
		}
		uid, gid, n = u, g, n+1
	}
	if n != 1 {
		return 0, 0, false
	}
	return uid, gid, true
}

// lastCheck is the end of the last data check of an array. The kernel keeps
// what was found until the next resync or recovery, but not when; that is read
// from its line in the journal, which holds the time of this start only.
func (h storageHost) lastCheck(name string) *arrayCheck {
	md := "/sys/block/" + name + "/md/"
	if h.text(md+"last_sync_action") != "check" || h.text(md+"sync_action") != "idle" || !h.exists(journalTool) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	out, exit, err := h.run(ctx, journalTool, []string{"--dmesg", "--boot", "--quiet", "--no-pager", "--output=short-unix",
		"--lines=1", "--grep=md: " + name + ": (data-)?check (done|interrupted)"}, "")
	if err != nil || exit != 0 {
		return nil
	}
	line := strings.TrimSpace(string(out))
	stamp, _, _ := strings.Cut(line, " ")
	whole, _, _ := strings.Cut(stamp, ".")
	at, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || at <= 0 {
		return nil
	}
	return &arrayCheck{At: at, Done: strings.HasSuffix(line, "check done."), Errors: h.number(md + "mismatch_cnt")}
}
