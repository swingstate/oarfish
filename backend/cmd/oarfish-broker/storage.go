package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Storage at the root side (ADR 0018, ST2): two operations that read, and
// seven that change. A change names drives, volumes and arrays by ids and
// nothing else. The broker looks at the drives itself before every change (a
// worker of the class storage-read), finds the kernel name behind each id, and
// starts the worker of the class storage with a device rule that opens these
// names only (ST-3). The worker checks everything again.
//
// A change runs longer than a request: the answer is accepted, and op.status
// tells its step. Erasing operations take two runs of the worker, because the
// new partition does not exist when the first one starts; whoever asks next
// starts the second. What runs is a file, storage-operation.json, so a broker
// that left and came back goes on with it.
//
// The names and UUIDs of volumes are in no answer that needs none, in no line
// of the record or the journal, and in no request or result file that stays.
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

	stagePrepare = "prepare"
	stageFinish  = "finish"

	storageOperationFile = "storage-operation.json"
	storageVolumesFile   = "storage-volumes.json"
	maxStorageFile       = 32 << 10
	maxStorageResult     = 128 << 10
	maxKeptVolumes       = 64

	// storageHandover is how long the second run may wait to be started. After
	// it, the operation ends: the drives may be other ones by now.
	storageHandover = 10 * time.Minute

	erasuresPerHour = 10
	maxMembers      = 8

	// A new array gets the first free number of these, above the numbers
	// the system gives by itself while it is small and below its 127.
	firstArray, lastArray = 64, 95
)

// storageRate is how many of a reading operation are accepted per rateWindow.
var storageRate = map[string]int{opStorageDrives: 20, opStorageHealth: 6}

func isStorageOp(op string) bool { return strings.HasPrefix(op, "storage.") }

func isStorageChange(op string) bool { return isStorageOp(op) && storageRate[op] == 0 }

func erases(op string) bool {
	return op == opStorageFormat || op == opStorageArrayCreate || op == opStorageArrayAdd || op == opStorageArrayRemove || op == opStorageArrayFormat
}

func twoRuns(op string) bool {
	return op == opStorageFormat || op == opStorageArrayCreate || op == opStorageArrayAdd
}

func storageClassOf(op string) string { o, _ := lookupOp(op); return o.Class }

var storageRefusals = []code{codeDriveUnknown, codeDriveChanged, codeDriveSystem, codeDriveBusy, codeDriveNotEmpty, codeDriveTooSmall,
	codeNameInvalid, codeNameTaken, codeFilesystemUnsupported, codeVolumeInUse, codeArrayUnsupported, codeArrayTooSmall,
	codeStorageFailed, codeAlreadyInState, codeOSBusy}

var storageToolRefusals = []code{codeOSBusy, codeAlreadyInState, codePackageSourceUnknown, codeSourceUnreachable, codePackageInstallFailed,
	codePartial, codeNotEnoughSpace, codeHostUnknown}

// storagePhases are the steps op.status names.
var storagePhases = map[string][]string{
	opStorageMount: {"mounting"}, opStorageArrayFormat: {"formatting"}, opStorageArrayCheck: {"checking"}, opStorageArrayCheckStop: {"stopping"},
	opStorageUnmount: {"unmounting"}, opStorageArrayRemove: {"dissolving"}, opStorageToolInstall: {"installing"},
	opStorageFormat: {"preparing", "formatting"}, opStorageArrayCreate: {"preparing", "creating"}, opStorageArrayAdd: {"preparing", "adding"},
}

var (
	storageFilesystems = []string{"ext4", "exfat", "btrfs", "xfs"}
	storageTools       = []string{"raid", "smart", "smb", "nfs"}

	storageIDForm   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	storageUUIDForm = regexp.MustCompile(`^[0-9A-Za-z:-]{0,40}$`)
	volumeNameForm  = regexp.MustCompile(`^[a-z][a-z0-9]{0,10}$`)
	driveNameForm   = regexp.MustCompile(`^(nvme[0-9]{1,4}n[0-9]{1,4}|sd[a-z]{1,3}|mmcblk[0-9]{1,3}|vd[a-z]{1,3})$`)
	arrayNameForm   = regexp.MustCompile(`^md[0-9]{1,7}$`)
	blockNameForm   = regexp.MustCompile(`^[a-z0-9]{2,24}$`)
	storageWordForm = regexp.MustCompile(`^[A-Za-z0-9_.-]{0,32}$`)
)

// ---- what the worker answers -----------------------------------------------------

// storageVolume, storageDrive and storageArray are the lists of storage.drives.
// UUID and Unit are for the broker and taken out of the answer; Managed is the
// broker's own word: Oarfish made this mount or this array.
type storageVolume struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	FS       string `json:"fs"`
	Label    string `json:"label"`
	Size     uint64 `json:"size"`
	Mount    string `json:"mount"`
	ReadOnly bool   `json:"read_only"`
	Unit     bool   `json:"unit,omitempty"`
	UUID     string `json:"uuid,omitempty"`
	Managed  bool   `json:"managed"`
}

type storageDrive struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Model     string          `json:"model"`
	Size      uint64          `json:"size"`
	Removable bool            `json:"removable"`
	Link      string          `json:"link"`
	State     string          `json:"state"`
	Reason    string          `json:"reason"`
	Content   []string        `json:"content"`
	Array     string          `json:"array"`
	Volumes   []storageVolume `json:"volumes"`
}

type storageArray struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Label    string         `json:"label"`
	Level    string         `json:"level"`
	Size     uint64         `json:"size"`
	Active   bool           `json:"active"`
	Slots    int            `json:"slots"`
	Degraded int            `json:"degraded"`
	System   bool           `json:"system"`
	Members  []string       `json:"members"`
	UUID     string         `json:"uuid,omitempty"`
	Volume   *storageVolume `json:"volume"`
	Check    *storageCheck  `json:"check,omitempty"`
	Managed  bool           `json:"managed"`
}

// storageCheck is how the last data check of an array ended (A3).
type storageCheck struct {
	At     int64  `json:"at"`
	Done   bool   `json:"done"`
	Errors uint64 `json:"errors"`
}

type storageList struct {
	Drives  []storageDrive `json:"drives"`
	More    int            `json:"more"`
	Arrays  []storageArray `json:"arrays"`
	Formats []string       `json:"formats"`
	RAID    string         `json:"raid"`
	SMART   string         `json:"smart"`
	Owner   bool           `json:"owner"`
	Faults  []storageFault `json:"faults,omitempty"`
}

// storageFault is one line of the kernel about a failing drive (A4).
type storageFault struct {
	At     int64  `json:"at"`
	Kind   string `json:"kind"`
	Device string `json:"device"`
	Text   string `json:"text"`
}

var storageFaultKinds = []string{"down", "lost", "io", "array", "fs"}

func (f storageFault) valid() bool {
	return f.At > 0 && f.At < 1<<40 && slices.Contains(storageFaultKinds, f.Kind) && blockNameForm.MatchString(f.Device) && f.Text != "" && shownText(f.Text, 960)
}

type storageHealth struct {
	Name         string  `json:"name"`
	Warning      bool    `json:"warning"`
	LifePercent  *uint64 `json:"life_percent,omitempty"`
	Celsius      *uint64 `json:"celsius,omitempty"`
	SparePercent *uint64 `json:"spare_percent,omitempty"`
	WrittenBytes *uint64 `json:"written_bytes,omitempty"`
	Hours        *uint64 `json:"hours,omitempty"`
	Starts       *uint64 `json:"starts,omitempty"`
	Unsafe       *uint64 `json:"unsafe,omitempty"`
	MediaErrors  *uint64 `json:"media_errors,omitempty"`
}

// storageMade is what a change made, for the list of volumes.
type storageMade struct {
	Name  string `json:"name"`
	UUID  string `json:"uuid"`
	Array string `json:"array"`
}

// decodeInto decodes one value without unknown members and without anything
// after it.
func decodeInto(raw []byte, v any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && !d.More()
}

// shownText: a text of a drive that is safe to hand on.
func shownText(s string, most int) bool {
	return len(s) <= most && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f || r == 0xfffd })
}

func (v storageVolume) valid() bool {
	return storageIDForm.MatchString(v.ID) && (blockNameForm.MatchString(v.Name)) && storageWordForm.MatchString(v.FS) &&
		shownText(v.Label, 128) && shownText(v.Mount, 1024) && storageUUIDForm.MatchString(v.UUID)
}

var (
	driveStates  = []string{"system", "empty", "available", "mounted", "array", "other", "busy", "failed"}
	driveReasons = []string{"", "mounted", "held", "no_medium", "read_only", "unreadable", "system_unknown"}
	driveKinds   = []string{"nvme", "sata", "usb", "sd", "emmc", "virtual", "unknown"}
)

// decodeStorageList is the strict form of the list. The worker's result is
// input: it read what foreign drives say.
func decodeStorageList(raw []byte) (*storageList, error) {
	var l storageList
	if !decodeInto(raw, &l) || len(l.Drives) > 16 || len(l.Arrays) > 8 || l.More < 0 || l.More > 1<<16 ||
		!slices.Contains([]string{"ready", "missing", "unsupported"}, l.RAID) || !slices.Contains([]string{"ready", "missing"}, l.SMART) ||
		slices.ContainsFunc(l.Formats, func(f string) bool { return !slices.Contains(storageFilesystems, f) }) ||
		len(l.Faults) > 40 || slices.ContainsFunc(l.Faults, func(f storageFault) bool { return !f.valid() }) {
		return nil, errResult
	}
	for i := range l.Drives {
		d := &l.Drives[i]
		if !storageIDForm.MatchString(d.ID) || !driveNameForm.MatchString(d.Name) || !slices.Contains(driveKinds, d.Kind) || !shownText(d.Model, 256) ||
			!shownText(d.Link, 32) || !slices.Contains(driveStates, d.State) || !slices.Contains(driveReasons, d.Reason) || len(d.Content) > 8 ||
			slices.ContainsFunc(d.Content, func(c string) bool { return !storageWordForm.MatchString(c) }) ||
			d.Array != "" && !arrayNameForm.MatchString(d.Array) || len(d.Volumes) > 16 ||
			slices.ContainsFunc(d.Volumes, func(v storageVolume) bool { return !v.valid() }) {
			return nil, errResult
		}
	}
	for i := range l.Arrays {
		a := &l.Arrays[i]
		if !storageIDForm.MatchString(a.ID) || !arrayNameForm.MatchString(a.Name) || !shownText(a.Label, 128) || !storageWordForm.MatchString(a.Level) ||
			!storageUUIDForm.MatchString(a.UUID) || a.Slots < 0 || a.Slots > 64 || a.Degraded < 0 || a.Degraded > 64 || len(a.Members) > 64 ||
			slices.ContainsFunc(a.Members, func(m string) bool { return !driveNameForm.MatchString(m) }) ||
			a.Check != nil && (a.Check.At <= 0 || a.Check.At > 1<<40 || a.Check.Errors > 1<<53) || a.Volume != nil && !a.Volume.valid() {
			return nil, errResult
		}
	}
	return &l, nil
}

func decodeStorageHealth(raw []byte) (*[]storageHealth, error) {
	var h []storageHealth
	if !decodeInto(raw, &h) || h == nil || len(h) > 16 {
		return nil, errResult
	}
	for _, r := range h {
		if !driveNameForm.MatchString(r.Name) {
			return nil, errResult
		}
		for _, n := range []struct {
			v    *uint64
			most uint64
		}{{r.LifePercent, 100}, {r.SparePercent, 100}, {r.Celsius, 200}, {r.WrittenBytes, 1 << 53}, {r.Hours, 1 << 53}, {r.Starts, 1 << 53}, {r.Unsafe, 1 << 53}, {r.MediaErrors, 1 << 53}} {
			if n.v != nil && *n.v > n.most {
				return nil, errResult
			}
		}
	}
	return &h, nil
}

func decodeStorageMade(raw []byte) (*storageMade, error) {
	var m storageMade
	if !decodeInto(raw, &m) || !volumeNameForm.MatchString(m.Name) || m.UUID == "" || !storageUUIDForm.MatchString(m.UUID) || !storageUUIDForm.MatchString(m.Array) {
		return nil, errResult
	}
	return &m, nil
}

// ---- the list of volumes ------------------------------------------------------------

// keptVolume is one entry of storage-volumes.json: a volume that Oarfish
// mounted. An entry of a drive goes when it is unmounted; that of an array
// stays until the array is dissolved.
type keptVolume struct {
	Name  string `json:"name"`
	UUID  string `json:"uuid"`
	Array string `json:"array"`
}

func (b *broker) readVolumes() ([]keptVolume, error) {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, storageVolumesFile), maxStorageFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []keptVolume
	if err != nil || !decodeInto(data, &out) || len(out) > maxKeptVolumes {
		return nil, errOperation
	}
	return out, nil
}

func (b *broker) writeVolumes(v []keptVolume) error {
	if len(v) > maxKeptVolumes {
		v = v[len(v)-maxKeptVolumes:]
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeAtomic(b.o.stateDir, storageVolumesFile, append(data, '\n'), true)
}

// mark adds the broker's own word to the list: what Oarfish manages. A mount
// that only looks like one of Oarfish's is somebody else's.
func (l *storageList) mark(kept []keptVolume) {
	ours := func(v *storageVolume) {
		v.Managed = v.Unit && v.UUID != "" && slices.ContainsFunc(kept, func(k keptVolume) bool { return k.UUID == v.UUID && v.Mount == "/mnt/"+k.Name })
	}
	for i := range l.Drives {
		d := &l.Drives[i]
		for j := range d.Volumes {
			v := &d.Volumes[j]
			ours(v)
			if v.Mount != "" && !v.Managed && d.State == "mounted" {
				d.State, d.Reason = "busy", "mounted"
			}
		}
	}
	for i := range l.Arrays {
		a := &l.Arrays[i]
		a.Managed = !a.System && a.UUID != "" && slices.ContainsFunc(kept, func(k keptVolume) bool { return k.Array == a.UUID })
		if a.Volume != nil {
			ours(a.Volume)
		}
	}
}

// strip takes out what only the broker needs.
func (l *storageList) strip() {
	for i := range l.Drives {
		for j := range l.Drives[i].Volumes {
			l.Drives[i].Volumes[j].UUID, l.Drives[i].Volumes[j].Unit = "", false
		}
	}
	for i := range l.Arrays {
		l.Arrays[i].UUID = ""
		if v := l.Arrays[i].Volume; v != nil {
			v.UUID, v.Unit = "", false
		}
	}
}

// ---- the operation file ----------------------------------------------------------------

// storageTarget is one drive, volume or array of the request to a worker.
type storageTarget struct {
	Name string `json:"name"`
	ID   string `json:"id,omitempty"`
	Seq  string `json:"seq,omitempty"`
	Part string `json:"part,omitempty"`
}

// storageWork is the member storage of the request to a worker.
type storageWork struct {
	Stage   string          `json:"stage,omitempty"`
	Drives  []storageTarget `json:"drives,omitempty"`
	Array   *storageTarget  `json:"array,omitempty"`
	Volume  *storageTarget  `json:"volume,omitempty"`
	Allowed []string        `json:"allowed,omitempty"`
	Name    string          `json:"name,omitempty"`
	FS      string          `json:"fs,omitempty"`
	Level   string          `json:"level,omitempty"`
	Erase   bool            `json:"erase,omitempty"`
	UUID    string          `json:"uuid,omitempty"`
	Tool    string          `json:"tool,omitempty"`
}

// storageOperation is storage-operation.json: the last change. Code is empty
// while it is not closed; then Work is dropped. Erased are the times of the
// erasing operations of the last hour.
type storageOperation struct {
	Op      string       `json:"op"`
	CID     string       `json:"cid"`
	Code    string       `json:"code"`
	RunCID  string       `json:"run_cid"` // the correlation id of the run
	Started int64        `json:"started"` // of the run
	Work    *storageWork `json:"work"`
	Array   string       `json:"array"` // the UUID of the array the volume is on
	Erased  []int64      `json:"erased"`
}

func (b *broker) readStorageOperation() (*storageOperation, error) {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, storageOperationFile), maxStorageFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var o storageOperation
	if err != nil || !decodeInto(data, &o) || !isStorageChange(o.Op) || !validCorrelationID(o.CID) || !validCorrelationID(o.RunCID) ||
		(o.Code == "") != (o.Work != nil) || len(o.Erased) > erasuresPerHour {
		return nil, errOperation
	}
	return &o, nil
}

func (b *broker) writeStorageOperation(o *storageOperation) error {
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return writeAtomic(b.o.stateDir, storageOperationFile, append(data, '\n'), true)
}

// storageRunning brings the operation forward and reports whether it still
// runs. A file that cannot be read counts as running.
func (b *broker) storageRunning() bool {
	b.storageMu.Lock()
	defer b.storageMu.Unlock()
	return b.advance()
}

// advance: the caller holds storageMu.
func (b *broker) advance() bool {
	o, err := b.readStorageOperation()
	if err != nil {
		return true
	}
	if o == nil || o.Code != "" {
		return false
	}
	class := storageClassOf(o.Op)
	running, known := b.unitRunning(workerUnit(class))
	data, found, rerr := b.readResult(o.RunCID)
	if !known || running {
		return true // also with a result: the unit is about to end
	}
	end := codeEndedWithoutResult
	var made *storageMade
	if found {
		end = codeResultInvalid
		if rerr == nil {
			if res, err := decodeResult(data, o.RunCID, o.Op, class); err == nil {
				made = res.Made
				switch {
				case res.Code != resultSuccess:
					end = codeJobFailed
				case res.Refusal != refusalNone:
					end = code(res.Refusal)
				default:
					end = codeSuccess
				}
			}
		}
	}
	if end == codeSuccess && o.Work.Stage == stagePrepare {
		if end = b.startFinish(o); end == "" {
			return true
		}
	} else if end == codeSuccess {
		if b.keepMade(o, made) != nil {
			b.j.line("op=" + o.Op + " cid=" + o.CID + " volumes=not_kept")
			end = codePartial
		}
	}
	run := o.RunCID
	o.Code, o.Work, o.Array = string(end), nil, ""
	if err := b.writeStorageOperation(o); err != nil {
		b.j.line("op=" + o.Op + " cid=" + o.CID + " operation=not_closed")
		return true
	}
	b.dropRun(run)
	b.recordWorker(request{Op: o.Op, CorrelationID: o.CID}, "worker/"+class, end)
	return false
}

func (b *broker) dropRun(cid string) {
	b.removeRequest(cid)
	b.removeResult(cid)
}

// keepMade writes the list of volumes after a change that worked.
func (b *broker) keepMade(o *storageOperation, made *storageMade) error {
	kept, err := b.readVolumes()
	if err != nil {
		return err
	}
	switch o.Op {
	case opStorageMount, opStorageFormat, opStorageArrayCreate, opStorageArrayFormat:
		if made == nil {
			return errOperation
		}
		array := made.Array
		if array == "" {
			array = o.Array
		}
		kept = slices.DeleteFunc(kept, func(k keptVolume) bool {
			return k.UUID == made.UUID || k.Name == made.Name && k.Array == "" || o.Op == opStorageArrayFormat && k.Array == array
		})
		kept = append(kept, keptVolume{Name: made.Name, UUID: made.UUID, Array: array})
	case opStorageUnmount:
		kept = slices.DeleteFunc(kept, func(k keptVolume) bool { return k.UUID == o.Work.UUID && k.Array == "" })
	case opStorageArrayRemove:
		kept = slices.DeleteFunc(kept, func(k keptVolume) bool { return k.Array == o.Work.UUID })
	default:
		return nil
	}
	return b.writeVolumes(kept)
}

// startFinish starts the second run with exactly the partitions that are on
// the chosen drives now. It answers "" when the run started.
func (b *broker) startFinish(o *storageOperation) code {
	if b.now().Sub(time.Unix(o.Started, 0)).Abs() > storageHandover {
		return codeDriveChanged
	}
	w := *o.Work
	w.Stage, w.Allowed = stageFinish, nil
	w.Drives = slices.Clone(w.Drives)
	var devices []string
	for i := range w.Drives {
		t := &w.Drives[i]
		parts := b.partitionsOf(t.Name)
		if b.diskSeq(t.Name) != t.Seq || len(parts) != 1 {
			return codeDriveChanged
		}
		t.Part, t.ID = parts[0], ""
		devices = append(devices, "/dev/"+t.Name+" r", "/dev/"+t.Part+" rw")
	}
	switch o.Op {
	case opStorageArrayCreate:
		n := b.freeArray()
		if n < 0 {
			return codeStorageFailed
		}
		w.Array = &storageTarget{Name: "md" + strconv.Itoa(n)}
		devices = append(devices, "/dev/block/9:"+strconv.Itoa(n)+" rwm")
	case opStorageArrayAdd:
		devices = append(devices, b.arrayDevices(w.Array.Name)...)
	}
	run := newCID()
	if run == "" {
		return codeInternal
	}
	b.dropRun(o.RunCID)
	o.Work, o.RunCID, o.Started = &w, run, b.now().Unix()
	if b.startRun(o, devices) != "" {
		return codeInternal
	}
	return ""
}

// startRun writes the operation and the request and starts the worker.
func (b *broker) startRun(o *storageOperation, devices []string) code {
	class, ok := lookupClass(storageClassOf(o.Op))
	if !ok || len(devices) > maxStorageDevices {
		return codeInternal
	}
	if class.name == classStorage {
		class.devices = devices
	}
	if err := b.writeStorageOperation(o); err != nil {
		return codeInternal
	}
	switch err := b.writeRequest(workerRequest{Op: o.Op, Class: class.name, CorrelationID: o.RunCID, Storage: o.Work}); {
	case errors.Is(err, errExists):
		return codeBadRequest
	case err != nil:
		return codeInternal
	}
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.dropRun(o.RunCID)
		return codeInternal
	}
	return ""
}

func newCID() string {
	var raw [cidLength / 2]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(raw[:])
}

// ---- what the broker reads itself --------------------------------------------------------

func (b *broker) diskSeq(name string) string {
	data, err := os.ReadFile(filepath.Join(b.o.sysBlock, name, "diskseq"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (b *broker) partitionsOf(name string) []string {
	ents, _ := os.ReadDir(filepath.Join(b.o.sysBlock, name))
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), name) && blockNameForm.MatchString(e.Name()) && exists(filepath.Join(b.o.sysBlock, name, e.Name(), "partition")) {
			out = append(out, e.Name())
		}
	}
	return out
}

// driveDevices is the device rule for a drive and what is on it.
func (b *broker) driveDevices(name, access string) []string {
	out := []string{"/dev/" + name + " " + access}
	for _, p := range b.partitionsOf(name) {
		out = append(out, "/dev/"+p+" "+access)
	}
	return out
}

// arrayDevices is the device rule for an array and its members.
func (b *broker) arrayDevices(name string) []string {
	out := []string{"/dev/" + name + " rw"}
	ents, _ := os.ReadDir(filepath.Join(b.o.sysBlock, name, "slaves"))
	for _, e := range ents {
		if blockNameForm.MatchString(e.Name()) {
			out = append(out, "/dev/"+e.Name()+" rw")
		}
	}
	return out
}

// freeArray is the first number of an array that nothing uses.
func (b *broker) freeArray() int {
	for n := firstArray; n <= lastArray; n++ {
		if !exists(filepath.Join(b.o.sysBlock, "md"+strconv.Itoa(n))) {
			return n
		}
	}
	return -1
}

// ---- the operations -------------------------------------------------------------------------

// storageOp runs an operation of storage.
func (b *broker) storageOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	if isStorageChange(req.Op) {
		return b.storageChange(req)
	}
	target := "worker/" + storageClassOf(req.Op)
	counted := func(a answer) answer {
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", a.Code))
		return a
	}
	if ok, wait := b.takeNamedSlot(req.Op, storageRate[req.Op]); !ok {
		return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	res, refusal := b.readStorage(req.Op, req.CorrelationID)
	if refusal != "" {
		return counted(answer{Code: refusal})
	}
	if req.Op == opStorageHealth {
		return counted(answer{Code: codeSuccess, Health: res.Health})
	}
	kept, err := b.readVolumes()
	if err != nil {
		b.j.line("op=" + req.Op + " cid=" + req.CorrelationID + " volumes=not_read")
	}
	res.Storage.mark(kept)
	res.Storage.strip()
	return counted(answer{Code: codeSuccess, Storage: res.Storage})
}

// readStorage runs one of the two reading operations and removes its files.
func (b *broker) readStorage(op, cid string) (workerResult, code) {
	class, ok := lookupClass(storageClassOf(op))
	if !ok {
		return workerResult{}, codeInternal
	}
	// Two pages, or a page and a change, may ask at the same time: the look
	// takes a second at most, so the second one waits a little.
	deadline := time.Now().Add(b.o.storageTurn)
	for !b.takeClass(class.name) {
		if !time.Now().Before(deadline) {
			return workerResult{}, codeBusy
		}
		time.Sleep(b.o.pollEvery)
	}
	defer b.releaseClass(class.name)
	if b.ensureWorkerDirs() != nil {
		return workerResult{}, codeInternal
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	for {
		running, ok := b.unitRunning(unit)
		if !ok {
			return workerResult{}, codeInternal
		}
		if !running {
			break
		}
		if !time.Now().Before(deadline) {
			return workerResult{}, codeBusy
		}
		time.Sleep(b.o.pollEvery)
	}
	switch err := b.writeRequest(workerRequest{Op: op, Class: class.name, CorrelationID: cid}); {
	case errors.Is(err, errExists):
		return workerResult{}, codeBadRequest
	case err != nil:
		return workerResult{}, codeInternal
	}
	defer b.dropRun(cid)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		return workerResult{}, codeInternal
	}
	res, refusal := b.awaitWorker(request{Op: op, CorrelationID: cid}, class, unit)
	if refusal == "" && res.Refusal != refusalNone {
		refusal = code(res.Refusal)
	}
	return res, refusal
}

// storageChange starts a change: the grant, the values, no other work on the
// device, a fresh look at the drives, the checks of ST-4, then the worker.
func (b *broker) storageChange(req request) answer {
	class := storageClassOf(req.Op)
	target := "worker/" + class
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	if code := b.requireGrant(req); code != "" {
		return refuse(code)
	}
	if hasName := req.Op == opStorageMount || req.Op == opStorageFormat || req.Op == opStorageArrayCreate || req.Op == opStorageArrayFormat; hasName && !volumeNameForm.MatchString(req.Name) {
		return refuse(codeNameInvalid)
	}
	// One change at a time, and none beside a package operation, an update or
	// a restart. The class is held until the worker has been started.
	if !b.takeClass(class) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(class)
	if b.ensureWorkerDirs() != nil {
		return refuse(codeInternal)
	}
	if b.packageRunning() {
		return refuse(codeOSBusy)
	}
	b.mu.Lock()
	power := b.power
	b.mu.Unlock()
	if power {
		return refuse(codeBusy)
	}
	b.storageMu.Lock()
	defer b.storageMu.Unlock()
	if b.advance() {
		return refuse(codeBusy)
	}
	if running, ok := b.unitRunning(workerUnit(class)); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeBusy)
	}
	lock, ok := checkUpdate(b.o.updateDir)
	if !ok {
		return refuse(codeOSBusy)
	}
	lock.release() // the worker takes its own for the whole operation

	last, err := b.readStorageOperation()
	if err != nil {
		return refuse(codeInternal)
	}
	run := newCID()
	if run == "" {
		return refuse(codeInternal)
	}
	now := b.now()
	o := &storageOperation{Op: req.Op, CID: req.CorrelationID, RunCID: run, Started: now.Unix(), Work: &storageWork{Tool: req.Tool}}
	if last != nil {
		for _, t := range last.Erased {
			if at := time.Unix(t, 0); !at.After(now) && now.Sub(at) < time.Hour {
				o.Erased = append(o.Erased, t)
			}
		}
	}
	var devices []string
	if req.Op != opStorageToolInstall {
		res, code := b.readStorage(opStorageDrives, newCID())
		if code != "" {
			return refuse(code)
		}
		kept, err := b.readVolumes()
		if err != nil {
			return refuse(codeInternal)
		}
		res.Storage.mark(kept)
		if devices, code = b.choose(req, res.Storage, kept, o); code != "" {
			return refuse(code)
		}
	}
	if erases(req.Op) {
		if len(o.Erased) >= erasuresPerHour {
			b.recordWorker(req, target, codeRateLimited)
			wait := time.Unix(o.Erased[0], 0).Add(time.Hour).Sub(now)
			return answer{Code: codeRateLimited, RetryAfterS: max(1, int((wait+time.Second-1)/time.Second))}
		}
		o.Erased = append(o.Erased, now.Unix())
	}
	if code := b.startRun(o, devices); code != "" {
		o.Code, o.Work, o.Array = string(code), nil, ""
		_ = b.writeStorageOperation(o)
		return refuse(code)
	}
	b.recordWorkerStart(req, target)
	return answer{Code: codeAccepted}
}

// choose finds what the ids of a request stand for, checks the states and
// fills in the work. The devices are the rule of the worker's unit.
func (b *broker) choose(req request, l *storageList, kept []keptVolume, o *storageOperation) (devices []string, refusal code) {
	w := o.Work
	array := func(id string) (*storageArray, code) {
		i := slices.IndexFunc(l.Arrays, func(a storageArray) bool { return a.ID == id })
		switch {
		case i < 0:
			return nil, codeDriveChanged
		case l.Arrays[i].System:
			return nil, codeDriveSystem
		case !l.Arrays[i].Managed:
			return nil, codeDriveBusy // made by somebody else
		}
		return &l.Arrays[i], ""
	}
	if twoRuns(req.Op) {
		w.Stage, w.Erase, w.Name, w.FS, w.Level = stagePrepare, req.Erase, req.Name, req.FS, req.Level
		switch {
		case req.Op != opStorageArrayAdd && !slices.Contains(l.Formats, req.FS), req.Op == opStorageArrayCreate && req.FS == "exfat":
			return nil, codeFilesystemUnsupported
		case req.Op != opStorageFormat && l.RAID != "ready":
			return nil, codeArrayUnsupported
		case req.Op != opStorageArrayAdd && slices.ContainsFunc(kept, func(k keptVolume) bool { return k.Name == req.Name }) && b.nameKept(l, req.Name, kept):
			return nil, codeNameTaken
		}
		for _, id := range req.Drives {
			i := slices.IndexFunc(l.Drives, func(d storageDrive) bool { return d.ID == id })
			if i < 0 {
				return nil, codeDriveChanged
			}
			d := l.Drives[i]
			switch {
			case d.State == "system" || d.Reason == "system_unknown":
				return nil, codeDriveSystem
			case !slices.Contains([]string{"empty", "available", "other"}, d.State):
				return nil, codeDriveBusy
			case d.State != "empty" && !req.Erase:
				return nil, codeDriveNotEmpty
			}
			seq := b.diskSeq(d.Name)
			if seq == "" {
				return nil, codeStorageFailed // a kernel without the number: no safe way to name a drive
			}
			w.Drives = append(w.Drives, storageTarget{Name: d.Name, ID: d.ID, Seq: seq})
			w.Allowed = append(w.Allowed, d.Name)
			devices = append(devices, b.driveDevices(d.Name, "rw")...)
		}
		if req.Op == opStorageArrayAdd {
			a, code := array(req.ID)
			if code != "" {
				return nil, code
			}
			if a.Degraded == 0 {
				return nil, codeAlreadyInState
			}
			w.Array, w.UUID = &storageTarget{Name: a.Name, ID: a.ID}, a.UUID
			w.Allowed = append(w.Allowed, a.Name)
			devices = append(devices, b.arrayDevices(a.Name)...)
		}
		return devices, tooMany(devices)
	}
	if req.Op == opStorageArrayFormat || req.Op == opStorageArrayCheck || req.Op == opStorageArrayCheckStop {
		a, code := array(req.ID)
		if code != "" {
			return nil, code
		}
		w.Array, w.UUID, w.Allowed = &storageTarget{Name: a.Name, ID: a.ID}, a.UUID, []string{a.Name}
		access := "r"
		if req.Op == opStorageArrayFormat {
			switch {
			case !req.Erase:
				return nil, codeDriveNotEmpty
			case req.FS == "exfat" || !slices.Contains(l.Formats, req.FS):
				return nil, codeFilesystemUnsupported
			// The array keeps its own name; another volume's is taken.
			case b.nameKept(l, req.Name, slices.DeleteFunc(slices.Clone(kept), func(k keptVolume) bool { return k.Array == a.UUID })):
				return nil, codeNameTaken
			}
			w.Name, w.FS, w.Erase, access = req.Name, req.FS, true, "rw"
		}
		devices = []string{"/dev/" + a.Name + " " + access}
		for _, m := range a.Members {
			w.Allowed = append(w.Allowed, m)
			devices = append(devices, b.driveDevices(m, "r")...)
		}
		return devices, tooMany(devices)
	}
	if req.Op == opStorageArrayRemove {
		a, code := array(req.ID)
		if code != "" {
			return nil, code
		}
		w.Array, w.UUID, w.Allowed = &storageTarget{Name: a.Name, ID: a.ID}, a.UUID, []string{a.Name}
		devices = b.arrayDevices(a.Name)
		for _, m := range a.Members {
			w.Allowed = append(w.Allowed, m)
			for _, d := range b.driveDevices(m, "rw") {
				if !slices.Contains(devices, d) {
					devices = append(devices, d)
				}
			}
		}
		return devices, tooMany(devices)
	}
	// Mount and unmount: a volume of a drive or of an array.
	var v *storageVolume
	state, reason := "", ""
	for i := range l.Drives {
		d := &l.Drives[i]
		for j := range d.Volumes {
			if d.Volumes[j].ID == req.ID {
				v, state, reason = &d.Volumes[j], d.State, d.Reason
				w.Allowed, devices = []string{d.Name}, b.driveDevices(d.Name, "r")
			}
		}
	}
	for i := range l.Arrays {
		if a := &l.Arrays[i]; a.Volume != nil && a.Volume.ID == req.ID {
			v, o.Array = a.Volume, a.UUID
			w.Allowed, devices = []string{a.Name}, []string{"/dev/" + a.Name + " r"}
			if a.System {
				state = "system"
			}
		}
	}
	switch {
	case v == nil:
		return nil, codeDriveChanged
	case state == "system" || reason == "system_unknown":
		return nil, codeDriveSystem
	case req.Op == opStorageMount && v.Mount != "":
		return nil, codeAlreadyInState
	case req.Op == opStorageMount && slices.Contains([]string{"busy", "failed", "array"}, state):
		return nil, codeDriveBusy
	case req.Op == opStorageUnmount && v.Mount == "":
		return nil, codeAlreadyInState
	case req.Op == opStorageUnmount && !v.Managed:
		return nil, codeDriveBusy
	}
	w.Volume = &storageTarget{Name: v.Name, ID: v.ID}
	w.Name, w.UUID = req.Name, v.UUID
	if req.Op == opStorageUnmount {
		w.Name = strings.TrimPrefix(v.Mount, "/mnt/")
	}
	return devices, tooMany(devices)
}

// maxStorageDevices bounds the device rule of one unit.
const maxStorageDevices = 160

func tooMany(devices []string) code {
	if len(devices) > maxStorageDevices {
		return codeStorageFailed
	}
	return ""
}

// nameKept: an entry of the list holds the name for an array that is still
// there. An entry of a drive that was pulled out does not.
func (b *broker) nameKept(l *storageList, name string, kept []keptVolume) bool {
	for _, k := range kept {
		if k.Name == name && k.Array != "" && slices.ContainsFunc(l.Arrays, func(a storageArray) bool { return a.UUID == k.Array }) {
			return true
		}
	}
	return false
}

// storageStatus answers op.status for a change of storage; ok is false when the
// id is not that of the last one.
func (b *broker) storageStatus(cid string) (a answer, ok bool) {
	b.storageMu.Lock()
	defer b.storageMu.Unlock()
	b.advance()
	o, err := b.readStorageOperation()
	if err != nil || o == nil || o.CID != cid {
		return answer{}, false
	}
	phases := storagePhases[o.Op]
	st := &operationState{Name: o.Op, Done: o.Code != "", Steps: len(phases)}
	if st.Done {
		st.Result, st.Step = code(o.Code), len(phases)
		return answer{Code: codeSuccess, Operation: st}, true
	}
	st.Step = 1
	if o.Work.Stage == stageFinish {
		st.Step = 2
	}
	st.Phase = phases[st.Step-1]
	return answer{Code: codeSuccess, Operation: st}, true
}
