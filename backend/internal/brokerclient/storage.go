package brokerclient

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Storage (ADR 0018 ST-4; ST2): the look at the drives, their health, and the
// changes. A change names drives, volumes and arrays by the ids of the last
// look, one name, and values of fixed lists. It outlives a request: accepted
// means that it runs, and OperationStatus tells its step.

const (
	OpStorageDrives = "storage.drives"
	opStorageHealth = "storage.health"

	// StorageDeadline is above the 22 s that the broker waits for a look, and
	// below the write timeout of the server (30 s).
	StorageDeadline = 25 * time.Second

	maxStorageAnswer = 128 << 10
)

// StorageAction is a change.
type StorageAction string

// The changes.
const (
	StorageMount          StorageAction = "mount"
	StorageUnmount        StorageAction = "unmount"
	StorageFormat         StorageAction = "format"
	StorageArrayCreate    StorageAction = "array_create"
	StorageArrayAdd       StorageAction = "array_add"
	StorageArrayRemove    StorageAction = "array_remove"
	StorageToolInstall    StorageAction = "tool_install"
	StorageArrayFormat    StorageAction = "array_format"
	StorageArrayCheck     StorageAction = "array_check"
	StorageArrayCheckStop StorageAction = "array_check_stop"
)

// The codes of storage.
const (
	CodeDriveUnknown          Code = "drive_unknown"
	CodeDriveChanged          Code = "drive_changed"
	CodeDriveSystem           Code = "drive_system"
	CodeDriveBusy             Code = "drive_busy"
	CodeDriveNotEmpty         Code = "drive_not_empty"
	CodeDriveTooSmall         Code = "drive_too_small"
	CodeNameInvalid           Code = "name_invalid"
	CodeNameTaken             Code = "name_taken"
	CodeFilesystemUnsupported Code = "filesystem_unsupported"
	CodeVolumeInUse           Code = "volume_in_use"
	CodeArrayUnsupported      Code = "array_unsupported"
	CodeArrayTooSmall         Code = "array_too_small"
	CodeStorageFailed         Code = "storage_failed"
)

// StorageCodes is the closed set of an answer to an operation of storage and of
// the result of one.
var StorageCodes = []Code{
	CodeSuccess, CodeAccepted, CodeBadRequest, CodeBusy, CodeRateLimited, CodeAlreadyInState, CodeAdminRequired, CodeJobFailed, CodeTimeout,
	CodeInternal, CodeOperationUnknown, CodeEndedWithoutResult, CodeResultInvalid, CodeOSBusy, CodeOperationNotFound,
	CodePackageSourceUnknown, CodeSourceUnreachable, CodeNotEnoughSpace, CodePackageInstallFailed, CodePartial, CodeHostUnknown,
	CodeDriveUnknown, CodeDriveChanged, CodeDriveSystem, CodeDriveBusy, CodeDriveNotEmpty, CodeDriveTooSmall, CodeNameInvalid,
	CodeNameTaken, CodeFilesystemUnsupported, CodeVolumeInUse, CodeArrayUnsupported, CodeArrayTooSmall, CodeStorageFailed,
}

var storageCodeSet = setOf(StorageCodes)

// StorageVolume is one file system, on a drive or an array. Mount is empty when
// it is not mounted; Managed says that Oarfish mounted it.
type StorageVolume struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	FS       string `json:"fs"`
	Label    string `json:"label"`
	Size     uint64 `json:"size"`
	Mount    string `json:"mount"`
	ReadOnly bool   `json:"read_only"`
	Managed  bool   `json:"managed"`
}

// StorageDrive is one drive with its state (ADR 0018 ST-2).
type StorageDrive struct {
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
	Volumes   []StorageVolume `json:"volumes"`
}

// StorageArray is one mirror (ST-6). Managed says that Oarfish may change it.
type StorageArray struct {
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
	Volume   *StorageVolume `json:"volume"`
	Check    *StorageCheck  `json:"check,omitempty"`
	Managed  bool           `json:"managed"`
}

// StorageCheck is how the last data check of an array ended (ADR 0018 A3).
type StorageCheck struct {
	At     int64  `json:"at"`
	Done   bool   `json:"done"`
	Errors uint64 `json:"errors"`
}

// StorageList is the look at the drives, and what this system can do.
type StorageList struct {
	Drives  []StorageDrive `json:"drives"`
	More    int            `json:"more"`
	Arrays  []StorageArray `json:"arrays"`
	Formats []string       `json:"formats"`
	RAID    string         `json:"raid"`
	SMART   string         `json:"smart"`
	Owner   bool           `json:"owner"`
	// Faults is what the kernel said about failing drives since the system
	// started, oldest first (ADR 0018 A4). Its text is shown and never logged.
	Faults []StorageFault `json:"faults,omitempty"`
}

// StorageFault is one line of the kernel. Device is a drive or an array.
type StorageFault struct {
	At     int64  `json:"at"`
	Kind   string `json:"kind"` // down, lost, io, array or fs
	Device string `json:"device"`
	Text   string `json:"text"`
}

// StorageHealth is what one drive says about itself (ST-6a). A value that the
// drive did not report is nil.
type StorageHealth struct {
	Name         string  `json:"name"`
	Warning      bool    `json:"warning"`
	LifePercent  *uint64 `json:"life_percent"`
	Celsius      *uint64 `json:"celsius"`
	SparePercent *uint64 `json:"spare_percent"`
	WrittenBytes *uint64 `json:"written_bytes"`
	Hours        *uint64 `json:"hours"`
	Starts       *uint64 `json:"starts"`
	Unsafe       *uint64 `json:"unsafe"`
	MediaErrors  *uint64 `json:"media_errors"`
}

// StorageRequest is one change. Which members are used depends on the action.
type StorageRequest struct {
	Action StorageAction
	ID     string   // the volume or the array
	Drives []string // ids
	Name   string
	FS     string
	Level  string
	Tool   string
	Erase  bool
}

// StorageAPI is what the service needs of the broker for storage.
type StorageAPI interface {
	Available() bool
	Status(ctx context.Context, cid string) (Status, Code)
	StorageDrives(ctx context.Context, cid string) (StorageList, Code)
	StorageHealth(ctx context.Context, cid string) ([]StorageHealth, Code)
	StorageChange(ctx context.Context, q StorageRequest, grant, cid string) (code Code, retryAfterS int)
	OperationStatus(ctx context.Context, operation, cid string) (Operation, Code)
}

var _ StorageAPI = (*Client)(nil)

// StorageDrives looks at the drives.
func (c *Client) StorageDrives(ctx context.Context, cid string) (StorageList, Code) {
	raw, code := c.readStorage(ctx, OpStorageDrives, "storage", cid)
	if code != CodeSuccess {
		return StorageList{}, code
	}
	l, ok := decodeStorageList(raw)
	if !ok {
		return StorageList{}, CodeInternal
	}
	return l, CodeSuccess
}

// StorageHealth reads the health of the drives.
func (c *Client) StorageHealth(ctx context.Context, cid string) ([]StorageHealth, Code) {
	raw, code := c.readStorage(ctx, opStorageHealth, "health", cid)
	if code != CodeSuccess {
		return nil, code
	}
	h, ok := decodeStorageHealth(raw)
	if !ok {
		return nil, CodeInternal
	}
	return h, CodeSuccess
}

func (c *Client) readStorage(ctx context.Context, op, member, cid string) (json.RawMessage, Code) {
	b, ok := line(head{protocolVersion, op, cid})
	if !ok || !validCorrelationID(cid) {
		return nil, CodeInternal
	}
	raw, code := c.exchangeUpTo(ctx, StorageDeadline, b, maxStorageAnswer)
	if code != "" {
		return nil, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", member})
	if !ok || string(m["v"]) != "1" {
		return nil, CodeInternal
	}
	code, ok = codeIn(m, storageCodeSet)
	if !ok || code == CodeAccepted || (m[member] != nil) != (code == CodeSuccess) {
		return nil, CodeInternal
	}
	return m[member], code
}

// StorageChange starts a change; accepted means that it runs, and cid names it
// from then on. A request without the shape of its action is not sent.
func (c *Client) StorageChange(ctx context.Context, q StorageRequest, grant, cid string) (Code, int) {
	b, ok := storageRequest(q, grant, cid)
	if !ok {
		return CodeBadRequest, 0
	}
	raw, code := c.exchange(ctx, StorageDeadline, b)
	if code != "" {
		return code, 0
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return CodeInternal, 0
	}
	code, ok = codeIn(m, storageCodeSet)
	if !ok || code == CodeSuccess || (m["retry_after_s"] != nil) != (code == CodeRateLimited) {
		return CodeInternal, 0
	}
	retry := 0
	if code == CodeRateLimited {
		if retry, ok = wholeNumber(m["retry_after_s"]); !ok || retry < 1 {
			return CodeInternal, 0
		}
	}
	return code, retry
}

var (
	storageFilesystems = []string{"ext4", "exfat", "btrfs", "xfs"}
	storageTools       = []string{"raid", "smart", "smb", "nfs"}

	driveName   = regexp.MustCompile(`^(nvme[0-9]{1,4}n[0-9]{1,4}|sd[a-z]{1,3}|mmcblk[0-9]{1,3}|vd[a-z]{1,3})$`)
	arrayName   = regexp.MustCompile(`^md[0-9]{1,7}$`)
	deviceName  = regexp.MustCompile(`^[a-z0-9]{2,24}$`)
	storageWord = regexp.MustCompile(`^[A-Za-z0-9_.-]{0,32}$`)
)

func storageID(s string) bool { return len(s) == 32 && isLowerHex(s) }

func storageRequest(q StorageRequest, grant, cid string) ([]byte, bool) {
	if !validCorrelationID(cid) || !ValidGrant(grant) || len(q.Name) > 64 {
		return nil, false
	}
	ids := func(least, most int) bool {
		return len(q.Drives) >= least && len(q.Drives) <= most && !slices.ContainsFunc(q.Drives, func(s string) bool { return !storageID(s) })
	}
	m := map[string]any{"v": protocolVersion, "op": "storage." + string(q.Action), "correlation_id": cid, "grant": grant}
	made := func() bool {
		m["drives"], m["name"], m["fs"], m["erase"] = q.Drives, q.Name, q.FS, q.Erase
		return slices.Contains(storageFilesystems, q.FS)
	}
	ok := false
	switch q.Action {
	case StorageMount:
		m["id"], m["name"], ok = q.ID, q.Name, storageID(q.ID)
	case StorageUnmount, StorageArrayRemove, StorageArrayCheck, StorageArrayCheckStop:
		m["id"], ok = q.ID, storageID(q.ID)
	case StorageFormat:
		ok = made() && ids(1, 1)
	case StorageArrayFormat:
		m["id"], m["name"], m["fs"], m["erase"], ok = q.ID, q.Name, q.FS, q.Erase, storageID(q.ID) && q.FS != "exfat" && slices.Contains(storageFilesystems, q.FS)
	case StorageArrayCreate:
		m["level"] = q.Level
		ok = made() && ids(2, 8) && q.Level == "raid1"
	case StorageArrayAdd:
		m["id"], m["drives"], m["erase"], ok = q.ID, q.Drives, q.Erase, storageID(q.ID) && ids(1, 1)
	case StorageToolInstall:
		m["tool"], ok = q.Tool, slices.Contains(storageTools, q.Tool)
	}
	if !ok {
		return nil, false
	}
	return line(m)
}

func decodeStrict(raw []byte, v any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && !d.More()
}

// shown: a text that came from a drive and may go to the page.
func shown(s string, most int) bool {
	return len(s) <= most && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func (v StorageVolume) valid() bool {
	return storageID(v.ID) && deviceName.MatchString(v.Name) && storageWord.MatchString(v.FS) && shown(v.Label, 128) && shown(v.Mount, 1024)
}

func bad[T any](xs []T, good func(T) bool) bool {
	return slices.ContainsFunc(xs, func(x T) bool { return !good(x) })
}

// decodeStorageList checks the list again: the bounds of the broker.
func decodeStorageList(raw []byte) (StorageList, bool) {
	var l StorageList
	if !decodeStrict(raw, &l) || l.Drives == nil || l.Arrays == nil || len(l.Drives) > 16 || len(l.Arrays) > 8 || l.More < 0 ||
		bad(l.Formats, func(f string) bool { return slices.Contains(storageFilesystems, f) }) ||
		!slices.Contains([]string{"ready", "missing", "unsupported"}, l.RAID) || !slices.Contains([]string{"ready", "missing"}, l.SMART) ||
		len(l.Faults) > 40 || bad(l.Faults, func(f StorageFault) bool {
		return f.At > 0 && slices.Contains([]string{"down", "lost", "io", "array", "fs"}, f.Kind) && deviceName.MatchString(f.Device) && f.Text != "" && shown(f.Text, 960)
	}) {
		return StorageList{}, false
	}
	if bad(l.Drives, func(d StorageDrive) bool {
		return storageID(d.ID) && driveName.MatchString(d.Name) && storageWord.MatchString(d.Kind) && shown(d.Model, 256) && shown(d.Link, 32) &&
			storageWord.MatchString(d.State) && storageWord.MatchString(d.Reason) && len(d.Content) <= 8 && !bad(d.Content, storageWord.MatchString) &&
			(d.Array == "" || arrayName.MatchString(d.Array)) && len(d.Volumes) <= 16 && !bad(d.Volumes, StorageVolume.valid)
	}) || bad(l.Arrays, func(a StorageArray) bool {
		return storageID(a.ID) && arrayName.MatchString(a.Name) && shown(a.Label, 128) && storageWord.MatchString(a.Level) && a.Slots >= 0 && a.Degraded >= 0 &&
			len(a.Members) <= 64 && !bad(a.Members, driveName.MatchString) && (a.Volume == nil || a.Volume.valid())
	}) {
		return StorageList{}, false
	}
	return l, true
}

func decodeStorageHealth(raw []byte) ([]StorageHealth, bool) {
	var h []StorageHealth
	if !decodeStrict(raw, &h) || h == nil || len(h) > 16 ||
		bad(h, func(r StorageHealth) bool {
			return driveName.MatchString(r.Name) && (r.LifePercent == nil || *r.LifePercent <= 100) && (r.Celsius == nil || *r.Celsius <= 200)
		}) {
		return nil, false
	}
	return h, true
}
