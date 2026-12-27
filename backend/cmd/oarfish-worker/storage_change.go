package main

// The changes of storage (ADR 0018 ST-4 to ST-6), class storage. A request
// names drives by the kernel names the broker found and by ids; the ids are
// computed again from the drives, and a difference writes nothing. Every
// program has an absolute path and a fixed argument list; no shell. The unit
// that runs this may open the chosen drives and no other block device.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	wipefsTool = "/usr/sbin/wipefs"
	sfdiskTool = "/usr/sbin/sfdisk"
	mdadmTool  = "/usr/sbin/mdadm"
	smartTool  = "/usr/sbin/smartctl"

	unitDir       = "/etc/systemd/system"
	mountRoot     = "/mnt"
	maxVolumeName = 11 // the label of exFAT and FAT

	storageDeadline = 55 * time.Minute

	// The two runs of an erasing operation (ST-5): prepare writes the
	// partition table; finish uses the partitions the broker then found.
	stagePrepare = "prepare"
	stageFinish  = "finish"

	// minDrive is the smallest drive that is formatted. A partition of this
	// program starts at partitionGrain and is a multiple of it long.
	minDrive       = 64 << 20
	partitionGrain = 1 << 20

	refusalDriveUnknown   = "drive_unknown"
	refusalDriveChanged   = "drive_changed"
	refusalDriveSystem    = "drive_system"
	refusalDriveBusy      = "drive_busy"
	refusalDriveNotEmpty  = "drive_not_empty"
	refusalDriveTooSmall  = "drive_too_small"
	refusalVolumeName     = "name_invalid"
	refusalNameTaken      = "name_taken"
	refusalFilesystem     = "filesystem_unsupported"
	refusalVolumeInUse    = "volume_in_use"
	refusalArray          = "array_unsupported"
	refusalArrayTooSmall  = "array_too_small"
	refusalStorageFailed  = "storage_failed"
	refusalAlreadyInState = "already_in_state"
)

// storageTarget is one drive or array of a request: the kernel name the
// broker found, the id the person chose, and in the second run the disk
// sequence number and the partition.
type storageTarget struct {
	Name string `json:"name"`
	ID   string `json:"id,omitempty"`
	Seq  string `json:"seq,omitempty"`
	Part string `json:"part,omitempty"`
}

// storageRequest is the member storage of a request.
type storageRequest struct {
	Stage   string          `json:"stage,omitempty"`
	Drives  []storageTarget `json:"drives,omitempty"`
	Array   *storageTarget  `json:"array,omitempty"`
	Volume  *storageTarget  `json:"volume,omitempty"`
	Allowed []string        `json:"allowed,omitempty"` // the devices the unit may open
	Name    string          `json:"name,omitempty"`
	FS      string          `json:"fs,omitempty"`
	Level   string          `json:"level,omitempty"`
	Erase   bool            `json:"erase,omitempty"`
	UUID    string          `json:"uuid,omitempty"` // of the volume the broker keeps
	Tool    string          `json:"tool,omitempty"`
}

// storageMade is what a change made, for the broker's list of volumes.
type storageMade struct {
	Name  string `json:"name"`
	UUID  string `json:"uuid"`
	Array string `json:"array"` // the UUID of the array, "" for a drive
}

var volumeNamePattern = regexp.MustCompile(`^[a-z][a-z0-9]{0,10}$`)

func validVolumeName(n string) bool { return volumeNamePattern.MatchString(n) }

// ---- the mount unit ----------------------------------------------------------------

type mountUnit struct {
	name, uuid, fsType string
	uid, gid           int
}

// ownerless are the file systems that know no owner: the files belong to the
// ordinary account of the device.
var ownerless = map[string]bool{"exfat": true, "vfat": true, "ntfs3": true}

// text is the whole unit file. Nothing but checked values gets into it.
func (u mountUnit) text() string {
	options := "nofail,nodev,nosuid,noatime"
	if ownerless[u.fsType] {
		options += ",uid=" + strconv.Itoa(u.uid) + ",gid=" + strconv.Itoa(u.gid) + ",fmask=0133,dmask=0022"
	}
	return "# Written by Oarfish (page Speicher). Changed by hand, it is no longer managed there.\n" +
		"[Unit]\nDescription=Oarfish volume " + u.name + "\n\n" +
		"[Mount]\nWhat=/dev/disk/by-uuid/" + u.uuid + "\nWhere=" + mountRoot + "/" + u.name + "\nType=" + u.fsType + "\nOptions=" + options + "\n\n" +
		"[Install]\nWantedBy=local-fs.target\n"
}

func unitName(name string) string { return "mnt-" + name + ".mount" }
func unitPath(name string) string { return unitDir + "/" + unitName(name) }

var (
	unitWhat  = regexp.MustCompile(`(?m)^What=/dev/disk/by-uuid/([0-9A-Za-z-]{4,40})$`)
	unitType  = regexp.MustCompile(`(?m)^Type=([a-z0-9]{2,8})$`)
	unitOwner = regexp.MustCompile(`,uid=([0-9]{1,9}),gid=([0-9]{1,9}),`)
)

// readUnit reads a unit of Oarfish. ok is false for a file whose text is not
// exactly what Oarfish writes.
func (h storageHost) readUnit(name string) (mountUnit, bool) {
	data, ok := readSmall(h.path(unitPath(name)), 4<<10)
	if !ok {
		return mountUnit{}, false
	}
	what, typ := unitWhat.FindSubmatch(data), unitType.FindSubmatch(data)
	if what == nil || typ == nil {
		return mountUnit{}, false
	}
	u := mountUnit{name: name, uuid: string(what[1]), fsType: string(typ[1])}
	if o := unitOwner.FindSubmatch(data); o != nil {
		u.uid, _ = strconv.Atoi(string(o[1]))
		u.gid, _ = strconv.Atoi(string(o[2]))
	}
	return u, u.text() == string(data)
}

// nameFree: no unit, no mount and no folder with something in it.
func (h storageHost) nameFree(l *lookup, name string) bool {
	if _, err := os.Lstat(h.path(unitPath(name))); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	place := mountRoot + "/" + name
	if slices.ContainsFunc(l.mounts, func(m mountLine) bool { return m.point == place }) {
		return false
	}
	fi, err := os.Lstat(h.path(place))
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil || !fi.IsDir() {
		return false
	}
	ents, err := os.ReadDir(h.path(place))
	return err == nil && len(ents) == 0
}

func (h storageHost) command(ctx context.Context, program string, args ...string) bool {
	_, exit, err := h.run(ctx, program, args, "")
	return err == nil && exit == 0
}

// mount writes the unit, starts it and reads everything again. When the file
// system is not where it should be, the unit is taken back.
func (h storageHost) mount(ctx context.Context, name, device string, s signature) (refusal string) {
	uid, gid, _ := h.account()
	u := mountUnit{name: name, uuid: s.uuid, fsType: mountTypes[s.fsType], uid: uid, gid: gid}
	if u.fsType == "" || !uuidPattern.MatchString(u.uuid) {
		return refusalFilesystem
	}
	if err := writeFile(h.path(unitPath(name)), []byte(u.text())); err != nil {
		return refusalStorageFailed
	}
	// systemd waits 90 seconds for a link that is not there; ask first. One
	// reload is enough for the unit and its link: it takes seconds on a small
	// board.
	link := h.path("/dev/disk/by-uuid/" + u.uuid)
	ok := h.waitFor(ctx, func() bool { to, err := os.Readlink(link); return err == nil && path.Base(to) == device }) &&
		h.command(ctx, systemctl, "enable", "--quiet", "--no-reload", unitName(name)) &&
		h.command(ctx, systemctl, "daemon-reload") &&
		h.command(ctx, systemctl, "start", unitName(name))
	if ok {
		m, found := h.newLookup().at(mountRoot + "/" + name)
		ok = found && h.blockOf(m) == device
	}
	if !ok {
		h.dropUnit(ctx, name)
		return refusalStorageFailed
	}
	return refusalNone
}

func (l *lookup) at(point string) (m mountLine, found bool) {
	for _, e := range l.mounts {
		if e.point == point {
			m, found = e, true // the last one is on top
		}
	}
	return m, found
}

// dropUnit stops and removes a unit of Oarfish with its empty folder. It
// reports false, and leaves the unit, when the volume is in use.
func (h storageHost) dropUnit(ctx context.Context, name string) bool {
	h.command(ctx, systemctl, "stop", unitName(name))
	if _, still := h.newLookup().at(mountRoot + "/" + name); still {
		return false
	}
	h.command(ctx, systemctl, "disable", "--quiet", "--no-reload", unitName(name))
	os.Remove(h.path(unitPath(name)))
	h.command(ctx, systemctl, "daemon-reload")
	os.Remove(h.path(mountRoot + "/" + name)) // removes an empty folder only
	return true
}

// ---- the operations --------------------------------------------------------------------

// change carries the operations of the class storage.
func (h storageHost) change(op string, q storageRequest) (refusal string, made *storageMade) {
	ctx, cancel := context.WithTimeout(context.Background(), storageDeadline)
	defer cancel()
	lock, ok := checkUpdate(h.path(h.updateDir))
	if !ok {
		return refusalOSBusy, nil
	}
	defer lock.release()
	switch op {
	case opStorageMount:
		return h.mountVolume(ctx, q)
	case opStorageUnmount:
		return h.unmountVolume(ctx, q), nil
	case opStorageArrayRemove:
		return h.removeArray(ctx, q), nil
	case opStorageArrayFormat:
		return h.formatArray(ctx, q)
	case opStorageArrayCheck, opStorageArrayCheckStop:
		return h.checkArray(op, q), nil
	}
	if q.Stage == stagePrepare {
		return h.prepareDrives(ctx, op, q), nil
	}
	return h.finish(ctx, op, q)
}

// chosenVolume finds the volume of a request on its drive or array.
func (h storageHost) chosenVolume(q storageRequest) (volume, string) {
	if q.Volume == nil {
		return volume{}, refusalDriveUnknown
	}
	list := h.look(q.Allowed)
	var all []volume
	for _, d := range list.Drives {
		if d.State == driveSystem {
			return volume{}, refusalDriveSystem
		}
		all = append(all, d.Volumes...)
	}
	for _, a := range list.Arrays {
		if a.System {
			return volume{}, refusalDriveSystem
		}
		if a.Volume != nil {
			all = append(all, *a.Volume)
		}
	}
	for _, v := range all {
		if v.Name == q.Volume.Name {
			if v.ID != q.Volume.ID {
				return volume{}, refusalDriveChanged
			}
			return v, ""
		}
	}
	return volume{}, refusalDriveChanged
}

func (h storageHost) mountVolume(ctx context.Context, q storageRequest) (string, *storageMade) {
	v, refusal := h.chosenVolume(q)
	switch {
	case refusal != "":
		return refusal, nil
	case v.Mount != "":
		return refusalAlreadyInState, nil
	case !validVolumeName(q.Name):
		return refusalVolumeName, nil
	case !h.nameFree(h.newLookup(), q.Name):
		return refusalNameTaken, nil
	case !h.kernelHas(mountTypes[v.FS]):
		return refusalFilesystem, nil
	}
	if refusal := h.mount(ctx, q.Name, v.Name, signature{fsType: v.FS, uuid: v.UUID}); refusal != refusalNone {
		return refusal, nil
	}
	return refusalNone, &storageMade{Name: q.Name, UUID: v.UUID}
}

func (h storageHost) unmountVolume(ctx context.Context, q storageRequest) string {
	v, refusal := h.chosenVolume(q)
	if refusal != "" {
		return refusal
	}
	name, ok := strings.CutPrefix(v.Mount, mountRoot+"/")
	if !ok || !v.Unit || name != q.Name || v.UUID != q.UUID {
		return refusalDriveBusy // not Oarfish's
	}
	if !h.dropUnit(ctx, name) {
		return refusalVolumeInUse
	}
	return refusalNone
}

// fit checks one drive that is about to be erased.
func fit(d drive, id string, erase bool) string {
	switch {
	case d.State == driveSystem || d.Reason == reasonNoRoot:
		return refusalDriveSystem
	case d.ID != id:
		return refusalDriveChanged
	case d.State != driveEmpty && d.State != driveAvailable && d.State != driveOther:
		return refusalDriveBusy
	case d.State != driveEmpty && !erase:
		return refusalDriveNotEmpty
	case d.Size < minDrive:
		return refusalDriveTooSmall
	}
	return ""
}

// partitionTypes are the types of the one partition in the table.
const (
	partitionLinux = "0FC63DAF-8483-4772-8E79-3D69D8477DE4"
	partitionRAID  = "A19D880F-05FC-4D3B-A006-743F0F84911E"
	partitionBasic = "EBD0A0A2-B9E5-4433-87C0-68B6B72699C7"
)

// prepareDrives is the first run: every check, for all drives, before the
// first byte is written; then the old signatures go and each drive gets a
// table with one partition over its whole length.
func (h storageHost) prepareDrives(ctx context.Context, op string, q storageRequest) string {
	list := h.look(q.Allowed)
	partition := partitionLinux
	switch op {
	case opStorageFormat:
		if len(q.Drives) != 1 {
			return refusalDriveUnknown
		}
		if q.FS == "exfat" {
			partition = partitionBasic
		}
	case opStorageArrayCreate, opStorageArrayAdd:
		partition = partitionRAID
		if list.RAID != "ready" || op == opStorageArrayCreate && (q.Level != "raid1" || q.FS == "exfat") {
			return refusalArray
		}
		if n := len(q.Drives); op == opStorageArrayCreate && (n < 2 || n > 8) || op == opStorageArrayAdd && n != 1 {
			return refusalDriveUnknown
		}
	default:
		return refusalStorageFailed
	}
	if op != opStorageArrayAdd {
		switch {
		case !validVolumeName(q.Name):
			return refusalVolumeName
		case !h.nameFree(h.newLookup(), q.Name):
			return refusalNameTaken
		case !slices.Contains(list.Formats, q.FS):
			return refusalFilesystem
		}
	}
	for i, t := range q.Drives {
		at := slices.IndexFunc(list.Drives, func(d drive) bool { return d.Name == t.Name })
		if at < 0 || slices.ContainsFunc(q.Drives[:i], func(o storageTarget) bool { return o.Name == t.Name }) {
			return refusalDriveUnknown
		}
		if refusal := fit(list.Drives[at], t.ID, q.Erase); refusal != "" {
			return refusal
		}
	}
	if op == opStorageArrayAdd {
		if refusal := h.addable(list, q); refusal != "" {
			return refusal
		}
	}
	// Held open from here to the end, a drive cannot be replaced by another
	// under its name; the number of the open drive is compared once more.
	for _, t := range q.Drives {
		release, err := h.hold(t.Name)
		if err != nil {
			return refusalDriveChanged
		}
		defer release()
		seq, busy, err := h.claim(t.Name)
		switch {
		case busy:
			return refusalDriveBusy
		case err != nil || seq != h.text("/sys/block/"+t.Name+"/diskseq"):
			return refusalDriveChanged
		}
		d := list.Drives[slices.IndexFunc(list.Drives, func(d drive) bool { return d.Name == t.Name })]
		if d.seq != seq {
			return refusalDriveChanged
		}
	}
	for _, t := range q.Drives {
		dev := "/dev/" + t.Name
		if !h.command(ctx, wipefsTool, "--all", "--quiet", dev) {
			return refusalStorageFailed
		}
		if _, exit, err := h.run(ctx, sfdiskTool, []string{"--quiet", "--wipe", "always", "--wipe-partitions", "always", dev},
			"label: gpt\ntype="+partition+"\n"); err != nil || exit != 0 {
			return refusalStorageFailed
		}
	}
	if op == opStorageArrayCreate {
		// The unit of the second run may name the array only by its number,
		// and the modules have to be there before mdadm asks for one: this
		// class cannot load them, systemd's own unit can.
		h.command(ctx, systemctl, "start", "modprobe@md_mod.service", "modprobe@raid1.service")
	}
	for _, t := range q.Drives {
		if !h.waitFor(ctx, func() bool { return len((&lookup{h: h}).partitions(t.Name)) == 1 }) {
			return refusalStorageFailed
		}
	}
	return refusalNone
}

func (h storageHost) waitFor(ctx context.Context, done func() bool) bool {
	for range 100 {
		if done() {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		h.wait(100 * time.Millisecond)
	}
	return false
}

// addable checks the array a drive is added to: it is chosen by its id, misses
// a member, and the new drive holds at least as much as each member.
func (h storageHost) addable(list driveList, q storageRequest) string {
	if q.Array == nil || len(list.Arrays) != 1 || list.Arrays[0].Name != q.Array.Name {
		return refusalDriveUnknown
	}
	a := list.Arrays[0]
	switch {
	case a.System:
		return refusalDriveSystem
	case a.ID != q.Array.ID || a.UUID != q.UUID:
		return refusalDriveChanged
	case a.Level != "raid1" || !a.Active:
		return refusalArray
	case a.Degraded == 0:
		return refusalAlreadyInState
	}
	need := h.number("/sys/block/"+a.Name+"/md/component_size") * 1024
	var offset uint64
	for _, s := range a.slaves {
		offset = max(offset, h.number("/sys/block/"+a.Name+"/md/dev-"+s+"/offset")*512)
	}
	d := list.Drives[slices.IndexFunc(list.Drives, func(d drive) bool { return d.Name == q.Drives[0].Name })]
	if need == 0 || partitionOf(d.Size, h.number("/sys/block/"+d.Name+"/queue/logical_block_size")) < need+offset {
		return refusalArrayTooSmall
	}
	return ""
}

// partitionOf is the length of the one partition that sfdisk makes on a drive
// of this size. It is exact: a drive of the same model as the lost one has no
// room to spare. At the end the table keeps its copy, 16 KiB and one block.
func partitionOf(size, block uint64) uint64 {
	kept := partitionGrain + 16<<10 + max(block, 512)
	if size < kept {
		return 0
	}
	return (size - kept) / partitionGrain * partitionGrain
}

// finish is the second run: the partitions the broker found on the drives of
// the first run become the file system or the array.
func (h storageHost) finish(ctx context.Context, op string, q storageRequest) (string, *storageMade) {
	l := h.newLookup()
	if !l.rootSeen {
		return refusalDriveSystem, nil
	}
	var parts []string
	for _, t := range q.Drives {
		here := l.partitions(t.Name)
		switch {
		case !drivePattern.MatchString(t.Name) || l.system[t.Name]:
			return refusalDriveSystem, nil
		case t.Seq == "" || h.text("/sys/block/"+t.Name+"/diskseq") != t.Seq || len(here) != 1 || here[0] != t.Part:
			return refusalDriveChanged, nil
		case len(l.mounted[t.Part]) > 0 || len(h.names("/sys/class/block/"+t.Part+"/holders")) > 0:
			return refusalDriveBusy, nil
		}
		release, err := h.hold(t.Name)
		if err != nil {
			return refusalDriveChanged, nil
		}
		defer release()
		parts = append(parts, "/dev/"+t.Part)
	}
	if len(parts) == 0 {
		return refusalDriveUnknown, nil
	}
	if op == opStorageArrayAdd {
		return h.addMember(ctx, q, parts[0]), nil
	}
	if !validVolumeName(q.Name) {
		return refusalVolumeName, nil
	}
	if !h.nameFree(l, q.Name) {
		return refusalNameTaken, nil
	}
	device, arrayUUID := strings.TrimPrefix(parts[0], "/dev/"), ""
	if op == opStorageArrayCreate {
		if q.Array == nil || !arrayPattern.MatchString(q.Array.Name) || h.exists("/sys/block/"+q.Array.Name+"/md/raid_disks") && h.number("/sys/block/"+q.Array.Name+"/md/raid_disks") > 0 {
			return refusalStorageFailed, nil
		}
		device = q.Array.Name
		args := []string{"--create", "/dev/" + device, "--run", "--quiet", "--level=1", "--raid-devices=" + strconv.Itoa(len(parts)),
			"--metadata=1.2", "--bitmap=internal", "--homehost=any", "--name=" + arrayPrefix + q.Name}
		if !h.command(ctx, mdadmTool, append(args, parts...)...) {
			h.dropArray(ctx, device, parts)
			return refusalStorageFailed, nil
		}
		if s, ok := h.probe(strings.TrimPrefix(parts[0], "/dev/")); ok && s.fsType == "linux_raid_member" {
			arrayUUID = s.uuid
		}
		if arrayUUID == "" {
			h.dropArray(ctx, device, parts)
			return refusalStorageFailed, nil
		}
	}
	undo := func(refusal string) (string, *storageMade) {
		if op == opStorageArrayCreate {
			h.dropArray(ctx, device, parts)
		}
		return refusal, nil
	}
	made, refusal := h.makeAndMount(ctx, q.Name, q.FS, device)
	if refusal != refusalNone {
		return undo(refusal)
	}
	made.Array = arrayUUID
	return refusalNone, made
}

// makeAndMount makes the file system on a device and mounts it under the name.
func (h storageHost) makeAndMount(ctx context.Context, name, fsName, device string) (*storageMade, string) {
	uid, gid, one := h.account()
	if !one {
		uid, gid = 0, 0
	}
	if !h.command(ctx, makerOf(fsName), makeArgs(fsName, name, "/dev/"+device, uid, gid)...) {
		return nil, refusalStorageFailed
	}
	s, ok := h.probe(device)
	if !ok || !mountable(s) || s.fsType != fsName {
		return nil, refusalStorageFailed
	}
	if refusal := h.mount(ctx, name, device, s); refusal != refusalNone {
		return nil, refusal
	}
	// The top folder belongs to the ordinary account, so that Files can
	// write there later. Two of the programs cannot be told so.
	if fsName == "btrfs" || fsName == "xfs" {
		if err := h.chown(h.path(mountRoot+"/"+name), uid, gid); err != nil {
			h.dropUnit(ctx, name)
			return nil, refusalStorageFailed
		}
	}
	return &storageMade{Name: name, UUID: s.uuid}, refusalNone
}

// chosenArray finds the array of a request again, as the broker chose it.
func (h storageHost) chosenArray(q storageRequest) (driveList, array, string) {
	list := h.look(q.Allowed)
	if q.Array == nil || len(list.Arrays) != 1 || list.Arrays[0].Name != q.Array.Name || !arrayPattern.MatchString(q.Array.Name) {
		return list, array{}, refusalDriveUnknown
	}
	a := list.Arrays[0]
	switch {
	case a.System || slices.ContainsFunc(list.Drives, func(d drive) bool { return d.State == driveSystem || d.Reason == reasonNoRoot }):
		return list, a, refusalDriveSystem
	case a.ID != q.Array.ID || a.UUID == "" || a.UUID != q.UUID:
		return list, a, refusalDriveChanged
	}
	return list, a, ""
}

// formatArray makes a new, empty file system on an array of Oarfish (A3). The
// array and its members stay; all data on it is gone.
func (h storageHost) formatArray(ctx context.Context, q storageRequest) (string, *storageMade) {
	list, a, refusal := h.chosenArray(q)
	switch {
	case refusal != "":
		return refusal, nil
	case !a.Active:
		return refusalArray, nil
	case !q.Erase:
		return refusalDriveNotEmpty, nil
	case !validVolumeName(q.Name):
		return refusalVolumeName, nil
	case q.FS == "exfat" || !slices.Contains(list.Formats, q.FS):
		return refusalFilesystem, nil
	}
	old := ""
	if a.Volume != nil && a.Volume.Mount != "" {
		name, ok := strings.CutPrefix(a.Volume.Mount, mountRoot+"/")
		if !ok || !a.Volume.Unit {
			return refusalDriveBusy, nil
		}
		old = name
	}
	// Every check comes before the first change.
	if q.Name != old && !h.nameFree(h.newLookup(), q.Name) {
		return refusalNameTaken, nil
	}
	if old != "" && !h.dropUnit(ctx, old) {
		return refusalVolumeInUse, nil
	}
	if !h.command(ctx, wipefsTool, "--all", "--quiet", "/dev/"+a.Name) {
		return refusalStorageFailed, nil
	}
	made, refusal := h.makeAndMount(ctx, q.Name, q.FS, a.Name)
	if refusal != refusalNone {
		return refusal, nil
	}
	made.Array = a.UUID
	return refusalNone, made
}

// checkArray starts or stops the data check of an array (A3): the kernel reads
// every copy and counts where they differ. Nothing is erased.
func (h storageHost) checkArray(op string, q storageRequest) string {
	_, a, refusal := h.chosenArray(q)
	if refusal != "" {
		return refusal
	}
	control := "/sys/block/" + a.Name + "/md/sync_action"
	now, word := h.text(control), "check"
	switch {
	case op == opStorageArrayCheckStop:
		if now != "check" {
			return refusalAlreadyInState
		}
		word = "idle"
	case a.Level != "raid1" || !a.Active || a.Degraded > 0:
		return refusalArray
	case now == "check":
		return refusalAlreadyInState
	case now != "idle":
		return refusalDriveBusy // a resync or a recovery runs
	}
	if os.WriteFile(h.path(control), []byte(word+"\n"), 0o644) != nil {
		return refusalStorageFailed
	}
	return refusalNone
}

// makeArgs is the fixed argument list of each program.
func makeArgs(fsName, label, dev string, uid, gid int) []string {
	switch fsName {
	case "ext4":
		return []string{"-F", "-q", "-L", label, "-E", "root_owner=" + strconv.Itoa(uid) + ":" + strconv.Itoa(gid), dev}
	case "exfat":
		return []string{"-L", label, dev}
	}
	return []string{"-f", "-q", "-L", label, dev} // btrfs, xfs
}

// addMember takes failed and missing members out and adds the new one. The
// copying runs on in the kernel.
func (h storageHost) addMember(ctx context.Context, q storageRequest, part string) string {
	if q.Array == nil || !arrayPattern.MatchString(q.Array.Name) {
		return refusalDriveUnknown
	}
	list := h.look([]string{q.Array.Name})
	if len(list.Arrays) != 1 || list.Arrays[0].System || list.Arrays[0].UUID != q.UUID || q.UUID == "" {
		return refusalDriveChanged
	}
	dev := "/dev/" + q.Array.Name
	// Both end with an error when there is nothing to take out.
	h.command(ctx, mdadmTool, "--manage", dev, "--quiet", "--remove", "failed")
	h.command(ctx, mdadmTool, "--manage", dev, "--quiet", "--remove", "detached")
	if !h.command(ctx, mdadmTool, "--manage", dev, "--quiet", "--add", part) {
		return refusalStorageFailed
	}
	if !h.exists("/sys/block/" + q.Array.Name + "/slaves/" + path.Base(part)) {
		return refusalStorageFailed
	}
	return refusalNone
}

// dropArray stops an array and erases the marks on its members.
func (h storageHost) dropArray(ctx context.Context, name string, parts []string) bool {
	h.command(ctx, mdadmTool, "--stop", "--quiet", "/dev/"+name)
	if h.number("/sys/block/"+name+"/md/raid_disks") > 0 {
		return false
	}
	ok := true
	for _, p := range parts {
		ok = h.command(ctx, mdadmTool, "--zero-superblock", "--quiet", p) && ok
	}
	return ok
}

// removeArray dissolves an array of Oarfish: unmount, stop, erase the marks
// on every member. All data is gone.
func (h storageHost) removeArray(ctx context.Context, q storageRequest) string {
	list := h.look(q.Allowed)
	if q.Array == nil || len(list.Arrays) != 1 || list.Arrays[0].Name != q.Array.Name {
		return refusalDriveUnknown
	}
	a := list.Arrays[0]
	switch {
	case a.System || slices.ContainsFunc(list.Drives, func(d drive) bool { return d.State == driveSystem || d.Reason == reasonNoRoot }):
		return refusalDriveSystem
	case a.ID != q.Array.ID || a.UUID == "" || a.UUID != q.UUID:
		return refusalDriveChanged
	}
	if a.Volume != nil && a.Volume.Mount != "" {
		name, ok := strings.CutPrefix(a.Volume.Mount, mountRoot+"/")
		if !ok || !a.Volume.Unit {
			return refusalDriveBusy
		}
		if !h.dropUnit(ctx, name) {
			return refusalVolumeInUse
		}
	}
	var parts []string
	for _, s := range a.slaves {
		parts = append(parts, "/dev/"+s)
	}
	if !h.dropArray(ctx, a.Name, parts) {
		return refusalStorageFailed
	}
	// The members are empty drives again. A drive that held more than the one
	// partition of Oarfish keeps the rest.
	for _, d := range list.Drives {
		if len(d.parts) != 1 || !slices.Contains(a.slaves, d.parts[0]) {
			continue
		}
		if !h.command(ctx, wipefsTool, "--all", "--quiet", "/dev/"+d.Name) {
			return refusalStorageFailed
		}
	}
	return refusalNone
}

// ---- the programs that can be installed -----------------------------------------------------

// storageTools are the two packages of ST-6 and ST-6a and what they bring.
var storageTools = map[string]struct{ pkg, program string }{
	"raid":  {"mdadm", mdadmTool},
	"smart": {"smartmontools", smartTool},
	"smb":   {"cifs-utils", cifsTool},
	"nfs":   {"nfs-common", nfsTool},
}

// installTool installs one of the packages from the sources the system
// has, without recommended packages: refresh and simulate in folders of its
// own, refuse when anything would be removed or upgraded, then install.
func (h packageHost) installTool(ctx context.Context, tool string) (refusal string) {
	t, ok := storageTools[tool]
	if !ok {
		return refusalSourceUnknown
	}
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy
	}
	defer release()
	if _, err := os.Stat(h.path(t.program)); err == nil {
		return refusalAlreadyInState
	}
	return h.installPackage(ctx, t.pkg, t.program)
}

// installPackage installs one fixed package and checks that program is there.
// mayUpgrade are the packages that have to move with it. The caller holds the
// lock of the updates.
func (h packageHost) installPackage(ctx context.Context, pkg, program string, mayUpgrade ...string) (refusal string) {
	work := filepath.Join(h.stateDir, "apt")
	os.RemoveAll(work)
	defer os.RemoveAll(work)
	lists, cache := filepath.Join(work, "lists"), filepath.Join(work, "cache")
	for _, d := range []string{filepath.Join(lists, "partial"), filepath.Join(cache, "archives", "partial")} {
		if os.MkdirAll(d, 0o700) != nil {
			return refusalHostUnknown
		}
	}
	if linkLists(h.path("/var/lib/apt/lists"), lists) != nil {
		return refusalHostUnknown
	}
	opts := []string{"-o", "APT::Sandbox::User=root", "-o", "Dir::State::lists=" + lists + "/", "-o", "Dir::Cache=" + cache + "/"}
	out, exit, err := h.run(ctx, aptGet, slices.Concat(opts, []string{"-o", "APT::Update::Error-Mode=any", "update"}))
	switch {
	case lockHeld(out):
		return refusalOSBusy
	case err != nil || exit != 0:
		return refusalUnreachableS
	}
	install := []string{"--no-install-recommends", "install", pkg}
	out, exit, err = h.run(ctx, aptGet, slices.Concat(opts, []string{"-s"}, install))
	if err != nil || exit != 0 || !onlyAdds(out, pkg, mayUpgrade...) {
		return refusalInstallFailed
	}
	out, exit, err = h.run(ctx, aptGet, slices.Concat(opts, []string{"--print-uris", "-qq", "-y"}, install))
	free, known := h.free(h.path("/var"))
	switch {
	case err != nil || exit != 0:
		return refusalInstallFailed
	case !known:
		return refusalHostUnknown
	case free < 3*parseSizes(out)+(32<<20):
		return refusalNoSpace
	}
	out, exit, err = h.run(ctx, aptGet, slices.Concat(opts, []string{
		"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", "-o", "DPkg::Lock::Timeout=60",
		"-y", "-q", "--no-remove"}, install))
	_, missing := os.Stat(h.path(program))
	switch {
	case missing != nil && lockHeld(out):
		return refusalOSBusy
	case missing != nil:
		return refusalInstallFailed
	case err != nil || exit != 0 || !h.audit(ctx):
		return refusalPartial
	}
	return refusalNone
}

// onlyAdds: the simulation adds the package and at most a few it needs, and
// removes and upgrades nothing.
func onlyAdds(out []byte, pkg string, mayUpgrade ...string) bool {
	n, found := 0, false
	for line := range strings.Lines(string(out)) {
		if remvLine.MatchString(line) {
			return false
		}
		if !strings.HasPrefix(line, "Inst ") {
			continue
		}
		m := instLine.FindStringSubmatch(line)
		if n++; m == nil || m[2] != "" && !slices.Contains(mayUpgrade, m[1]) || n > maxPlanPackages {
			return false
		}
		found = found || m[1] == pkg
	}
	return found
}
