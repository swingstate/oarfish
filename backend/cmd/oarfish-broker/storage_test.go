package main

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// storeRig is a device with a card (the system), two empty drives, a stick with
// a file system and, when a test adds it, a mirror. Its worker answers the
// look with list and a change with refusal.
type storeRig struct {
	*rig
	list    storageList
	refusal string
	made    *storageMade
	works   []storageWork // the requests of the class storage
	argvs   [][]string    // and the vectors of their units
	looks   int
	silent  bool   // the worker ends without a result
	next    string // the correlation id of the next request
	n       int
}

// idOf is the id the fixtures give a device.
func idOf(name string) string {
	return (hex.EncodeToString([]byte(name)) + strings.Repeat("0", 32))[:32]
}

const (
	stickUUID = "11111111-2222-3333-4444-555555555555"
	arrayUUID = "aaaaaaaa:bbbbbbbb:cccccccc:dddddddd"
	madeUUID  = "99999999-8888-7777-6666-555555555555"
)

const otherUUID = "0f0e0d0c-1111-2222-3333-444455556666"

func storageRig(t *testing.T) *storeRig {
	t.Helper()
	s := &storeRig{rig: newRig(t)}
	s.o.sysBlock = t.TempDir()
	s.o.storageTurn = 20 * time.Millisecond
	drive := func(name, kind, state string) storageDrive {
		s.sys(t, name, "7")
		return storageDrive{ID: idOf(name), Name: name, Kind: kind, Model: "Test Drive", Size: 1 << 37, State: state, Content: []string{}, Volumes: []storageVolume{}}
	}
	card, stick := drive("mmcblk0", "sd", "system"), drive("sdb", "usb", "available")
	s.part(t, "sdb", "sdb1")
	stick.Volumes = []storageVolume{{ID: idOf("sdb1"), Name: "sdb1", FS: "ext4", Label: "daten", Size: 1 << 36, UUID: stickUUID}}
	s.list = storageList{Drives: []storageDrive{card, drive("nvme0n1", "nvme", "empty"), drive("nvme1n1", "nvme", "empty"), stick}, Arrays: []storageArray{},
		Formats: []string{"ext4", "exfat"}, RAID: "ready", SMART: "missing", Owner: true}
	s.onRun = func(r *rig) { s.work(t) }
	return s
}

func (s *storeRig) sys(t *testing.T, name, seq string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(s.o.sysBlock, name), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(s.o.sysBlock, name, "diskseq"), seq+"\n", 0o644)
}

func (s *storeRig) part(t *testing.T, drive, part string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(s.o.sysBlock, drive, part), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(s.o.sysBlock, drive, part, "partition"), "1\n", 0o644)
}

// mirror adds a mirror of Oarfish over the two drives, one of them missing.
func (s *storeRig) mirror(t *testing.T, degraded int) {
	t.Helper()
	s.part(t, "nvme0n1", "nvme0n1p1")
	if err := os.MkdirAll(filepath.Join(s.o.sysBlock, "md127", "slaves", "nvme0n1p1"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.list.Drives[1].State, s.list.Drives[1].Array = "array", "md127"
	s.list.Arrays = []storageArray{{ID: idOf("md127"), Name: "md127", Label: "oarfish-daten", Level: "raid1", Size: 1 << 37, Active: true, Slots: 2, Degraded: degraded,
		Members: []string{"nvme0n1"}, UUID: arrayUUID,
		Volume: &storageVolume{ID: idOf("md127v"), Name: "md127", FS: "ext4", Label: "daten", Size: 1 << 37, UUID: madeUUID, Mount: "/mnt/daten", Unit: true}}}
	s.keep(t, keptVolume{Name: "daten", UUID: madeUUID, Array: arrayUUID})
}

func (s *storeRig) keep(t *testing.T, v ...keptVolume) {
	t.Helper()
	if err := s.writeVolumes(v); err != nil {
		t.Fatal(err)
	}
}

// work is the worker: it finds the one request without a result.
func (s *storeRig) work(t *testing.T) {
	t.Helper()
	if s.silent {
		return
	}
	paths, _ := filepath.Glob(filepath.Join(s.requestsDir(), "*.json"))
	for _, p := range paths {
		cid := strings.TrimSuffix(filepath.Base(p), ".json")
		if exists(filepath.Join(s.resultsDir(), cid+".json")) {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var q workerRequest
		if err := json.Unmarshal(data, &q); err != nil {
			t.Fatal(err)
		}
		member := ""
		refusal := "none"
		switch q.Op {
		case opStorageDrives:
			s.looks++
			b, _ := json.Marshal(s.list)
			member = `,"storage":` + string(b)
		case opStorageHealth:
			member = `,"health":[{"name":"nvme0n1","warning":false,"life_percent":95,"celsius":38}]`
		default:
			s.works = append(s.works, *q.Storage)
			runs := s.runList()
			s.argvs = append(s.argvs, runs[len(runs)-1])
			if s.refusal != "" {
				refusal = s.refusal
			} else if s.made != nil && q.Storage.Stage != stagePrepare {
				b, _ := json.Marshal(s.made)
				member = `,"made":` + string(b)
			}
		}
		s.putResult(t, cid, `{"v":1,"correlation_id":"`+cid+`","op":"`+q.Op+`","class":"`+q.Class+`","code":"success","catalogue_version":28,"worker_version":"worker-28","refusal":"`+refusal+`"`+member+"}\n")
	}
}

// line is a request with a correlation id of its own.
func (s *storeRig) line(op, members string) string {
	s.n++
	s.next = (hex.EncodeToString([]byte{byte(s.n)}) + strings.Repeat("c", 16))[:16]
	grant := ""
	if isStorageChange(op) {
		grant = `,"grant":"` + testGrant + `"`
	}
	if members != "" {
		members = "," + members
	}
	return `{"v":1,"op":"` + op + `","correlation_id":"` + s.next + `"` + grant + members + `}`
}

func (s *storeRig) status(t *testing.T) *operationState {
	t.Helper()
	a := s.ask(t, statusOfOperation(s.next))
	if a.Code != codeSuccess || a.Operation == nil {
		t.Fatalf("op.status: %+v", a)
	}
	return a.Operation
}

// settle asks until the operation has ended.
func (s *storeRig) settle(t *testing.T) *operationState {
	t.Helper()
	for range 5 {
		if st := s.status(t); st.Done {
			return st
		}
	}
	t.Fatal("the operation does not end")
	return nil
}

func (s *storeRig) deviceLines(i int) []string {
	var out []string
	for _, a := range s.argvs[i] {
		if d, ok := strings.CutPrefix(a, "--property=DeviceAllow="); ok {
			out = append(out, d)
		}
	}
	return out
}

func formatMembers(drive, name, fs string, erase string) string {
	return `"drives":["` + idOf(drive) + `"],"name":"` + name + `","fs":"` + fs + `","erase":` + erase
}

// ORB-STO-005: the list of the page names no UUID, and says itself what Oarfish
// manages: only what is in its own list.
func TestStorageDrivesMarksWhatOarfishMade(t *testing.T) {
	s := storageRig(t)
	stick := &s.list.Drives[3]
	stick.State = "mounted"
	stick.Volumes[0].Mount, stick.Volumes[0].Unit, stick.Volumes[0].Managed = "/mnt/daten", true, true
	a := s.ask(t, s.line(opStorageDrives, ""))
	if a.Code != codeSuccess || a.Storage == nil || len(a.Storage.Drives) != 4 {
		t.Fatalf("answer %+v", a)
	}
	if d := a.Storage.Drives[3]; d.State != "busy" || d.Reason != "mounted" || d.Volumes[0].Managed {
		t.Errorf("a unit that Oarfish did not make counts as its own: %+v", d)
	}
	s.keep(t, keptVolume{Name: "daten", UUID: stickUUID})
	line := s.line(opStorageDrives, "")
	raw := string(s.respond(Caller{UID: testUID}, []byte(line)))
	if strings.Contains(raw, stickUUID) || strings.Contains(raw, `"unit"`) {
		t.Errorf("the answer carries a UUID or the unit: %s", raw)
	}
	if d := decodeAnswer(t, []byte(raw)).Storage.Drives[3]; d.State != "mounted" || !d.Volumes[0].Managed {
		t.Errorf("Oarfish's own volume: %+v", d)
	}
	if s.hasRequest(s.next) || exists(filepath.Join(s.resultsDir(), s.next+".json")) {
		t.Error("the files of the look stayed")
	}
}

func TestStorageHealth(t *testing.T) {
	s := storageRig(t)
	a := s.ask(t, s.line(opStorageHealth, ""))
	if a.Code != codeSuccess || a.Health == nil || len(*a.Health) != 1 || *(*a.Health)[0].LifePercent != 95 {
		t.Fatalf("%+v", a)
	}
}

// ORB-STO-008, ORB-STO-012: a format takes two runs; each may open the chosen
// drive only, the second with exactly the partition that is there then.
func TestStorageFormatTakesTwoRuns(t *testing.T) {
	s := storageRig(t)
	s.made = &storageMade{Name: "daten", UUID: madeUUID}
	if a := s.ask(t, s.line(opStorageFormat, formatMembers("nvme0n1", "daten", "ext4", "false"))); a.Code != codeAccepted {
		t.Fatalf("format: %s", a.Code)
	}
	if got := s.deviceLines(0); !slices.Equal(got, []string{"/dev/nvme0n1 rw"}) {
		t.Errorf("devices of the first run %v", got)
	}
	if w := s.works[0]; w.Stage != stagePrepare || len(w.Drives) != 1 || w.Drives[0] != (storageTarget{Name: "nvme0n1", ID: idOf("nvme0n1"), Seq: "7"}) || w.FS != "ext4" {
		t.Errorf("first run %+v", w)
	}
	s.part(t, "nvme0n1", "nvme0n1p1")
	if st := s.status(t); st.Done || st.Phase != "formatting" || st.Step != 2 || st.Steps != 2 {
		t.Errorf("after the first run: %+v", st)
	}
	if got := s.deviceLines(1); !slices.Equal(got, []string{"/dev/nvme0n1 r", "/dev/nvme0n1p1 rw"}) {
		t.Errorf("devices of the second run %v", got)
	}
	if w := s.works[1]; w.Stage != stageFinish || w.Drives[0].Part != "nvme0n1p1" || w.Drives[0].Seq != "7" {
		t.Errorf("second run %+v", w)
	}
	if st := s.status(t); !st.Done || st.Result != codeSuccess {
		t.Fatalf("end %+v", st)
	}
	if kept, _ := s.readVolumes(); len(kept) != 1 || kept[0] != (keptVolume{Name: "daten", UUID: madeUUID}) {
		t.Errorf("list %+v", kept)
	}
	if got := opLines(s.rig, t, opStorageFormat); !slices.Equal(got, []string{"started", "success"}) {
		t.Errorf("record %v", got)
	}
	// No name and no UUID outside the list of volumes; no file of a run stays.
	record, _ := os.ReadFile(filepath.Join(s.state, recordFile))
	operation, _ := os.ReadFile(filepath.Join(s.state, storageOperationFile))
	for _, text := range []string{string(record), string(operation), s.journal.String()} {
		if strings.Contains(text, "daten") || strings.Contains(text, madeUUID) || strings.Contains(text, "nvme") {
			t.Errorf("a trace of the volume: %s", text)
		}
	}
	for _, dir := range []string{s.requestsDir(), s.resultsDir()} {
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Errorf("%d files stay in %s", len(ents), filepath.Base(dir))
		}
	}
}

// Between the runs another drive may take the place, or the table may not be
// the one that was written: the second run does not start.
func TestStorageSecondRunChecksTheDrive(t *testing.T) {
	for name, change := range map[string]func(s *storeRig){
		"another drive":      func(s *storeRig) { s.part(t, "nvme0n1", "nvme0n1p1"); s.sys(t, "nvme0n1", "8") },
		"no partition":       func(s *storeRig) {},
		"two partitions":     func(s *storeRig) { s.part(t, "nvme0n1", "nvme0n1p1"); s.part(t, "nvme0n1", "nvme0n1p2") },
		"after a long time":  func(s *storeRig) { s.part(t, "nvme0n1", "nvme0n1p1"); s.clock.add(storageHandover + time.Second) },
		"drive no longer in": func(s *storeRig) { os.RemoveAll(filepath.Join(s.o.sysBlock, "nvme0n1")) },
	} {
		s := storageRig(t)
		if a := s.ask(t, s.line(opStorageFormat, formatMembers("nvme0n1", "daten", "ext4", "false"))); a.Code != codeAccepted {
			t.Fatalf("%s: %s", name, a.Code)
		}
		change(s)
		if st := s.settle(t); st.Result != codeDriveChanged || len(s.works) != 1 {
			t.Errorf("%s: %s after %d runs", name, st.Result, len(s.works))
		}
	}
}

// ORB-STO-009 and ST-4: what is refused starts no worker of the class storage.
func TestStorageRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		op, members string
		prep        func(s *storeRig)
		want        code
	}{
		"the system drive":           {opStorageFormat, formatMembers("mmcblk0", "daten", "ext4", "true"), nil, codeDriveSystem},
		"an id of before":            {opStorageFormat, formatMembers("sdz", "daten", "ext4", "true"), nil, codeDriveChanged},
		"data without erase":         {opStorageFormat, formatMembers("sdb", "daten", "ext4", "false"), nil, codeDriveNotEmpty},
		"a mounted drive":            {opStorageFormat, formatMembers("sdb", "daten", "ext4", "true"), func(s *storeRig) { s.list.Drives[3].State = "mounted" }, codeDriveBusy},
		"system drive unknown":       {opStorageFormat, formatMembers("sdb", "daten", "ext4", "true"), func(s *storeRig) { s.list.Drives[3].State, s.list.Drives[3].Reason = "busy", "system_unknown" }, codeDriveSystem},
		"a name with a path":         {opStorageFormat, formatMembers("nvme0n1", "../etc", "ext4", "false"), nil, codeNameInvalid},
		"a name too long":            {opStorageFormat, formatMembers("nvme0n1", "abcdefghijkl", "ext4", "false"), nil, codeNameInvalid},
		"a file system without tool": {opStorageFormat, formatMembers("nvme0n1", "daten", "btrfs", "false"), nil, codeFilesystemUnsupported},
		"no disk sequence number":    {opStorageFormat, formatMembers("nvme0n1", "daten", "ext4", "false"), func(s *storeRig) { os.Remove(filepath.Join(s.o.sysBlock, "nvme0n1", "diskseq")) }, codeStorageFailed},
		"the name of a mirror":       {opStorageFormat, formatMembers("nvme1n1", "daten", "ext4", "false"), func(s *storeRig) { s.mirror(t, 0) }, codeNameTaken},
		"a mirror with exFAT": {opStorageArrayCreate, `"level":"raid1","drives":["` + idOf("nvme0n1") + `","` + idOf("nvme1n1") + `"],"name":"daten","fs":"exfat","erase":false`,
			nil, codeFilesystemUnsupported},
		"a mirror without the program": {opStorageArrayCreate, `"level":"raid1","drives":["` + idOf("nvme0n1") + `","` + idOf("nvme1n1") + `"],"name":"daten","fs":"ext4","erase":false`,
			func(s *storeRig) { s.list.RAID = "missing" }, codeArrayUnsupported},
		"adding to a whole mirror":  {opStorageArrayAdd, `"id":"` + idOf("md127") + `","drives":["` + idOf("nvme1n1") + `"],"erase":false`, func(s *storeRig) { s.mirror(t, 0) }, codeAlreadyInState},
		"a mirror of somebody else": {opStorageArrayRemove, `"id":"` + idOf("md127") + `"`, func(s *storeRig) { s.mirror(t, 0); s.keep(t) }, codeDriveBusy},
		"a mirror of the system":    {opStorageArrayRemove, `"id":"` + idOf("md127") + `"`, func(s *storeRig) { s.mirror(t, 0); s.list.Arrays[0].System = true }, codeDriveSystem},
		"a foreign mount": {opStorageUnmount, `"id":"` + idOf("sdb1") + `"`, func(s *storeRig) {
			s.list.Drives[3].State = "mounted"
			s.list.Drives[3].Volumes[0].Mount = "/mnt/daten"
		}, codeDriveBusy},
		"not mounted": {opStorageUnmount, `"id":"` + idOf("sdb1") + `"`, nil, codeAlreadyInState},
		"an update runs": {opStorageUnmount, `"id":"` + idOf("sdb1") + `"`, func(s *storeRig) {
			os.MkdirAll(s.o.updateDir, 0o755)
			writeFile(t, filepath.Join(s.o.updateDir, "state.json"), "{", 0o644)
		}, codeOSBusy},
		"a package operation runs": {opStorageUnmount, `"id":"` + idOf("sdb1") + `"`, func(s *storeRig) {
			if err := s.writeOperation(packageOperation{Op: opTailscaleInstall, CID: testCID, Plugin: "tailscale"}); err != nil {
				t.Fatal(err)
			}
			s.setActive(workerUnit(classPackages), true)
		}, codeOSBusy},
		"a worker runs": {opStorageUnmount, `"id":"` + idOf("sdb1") + `"`, func(s *storeRig) { s.setActive(workerUnit(classStorage), true) }, codeBusy},
	} {
		s := storageRig(t)
		if c.prep != nil {
			c.prep(s)
		}
		if a := s.ask(t, s.line(c.op, c.members)); a.Code != c.want {
			t.Errorf("%s: %s, want %s", name, a.Code, c.want)
		}
		if len(s.works) != 0 {
			t.Errorf("%s: a worker started", name)
		}
	}
	// No operation without the administration mode, and none for a plugin.
	s := storageRig(t)
	for op, members := range map[string]string{opStorageMount: `"id":"` + idOf("sdb1") + `","name":"daten"`, opStorageFormat: formatMembers("nvme0n1", "daten", "ext4", "false"), opStorageToolInstall: `"tool":"raid"`} {
		if a := s.ask(t, strings.Replace(s.line(op, members), testGrant, strings.Repeat("b", 64), 1)); a.Code != codeAdminRequired {
			t.Errorf("%s without a grant: %s", op, a.Code)
		}
		if a := s.ask(t, s.line(op, members+`,"plugin":"tailscale"`)); a.Code != codeBadRequest {
			t.Errorf("%s for a plugin: %s", op, a.Code)
		}
	}
	if len(s.works)+s.looks != 0 {
		t.Error("a worker started")
	}
}

// ORB-STO-010: a mirror is made in two runs with a number of its own; adding
// opens the mirror and its members too; dissolving drops the entry.
func TestStorageMirror(t *testing.T) {
	s := storageRig(t)
	s.made = &storageMade{Name: "daten", UUID: madeUUID, Array: arrayUUID}
	s.sys(t, "md64", "9") // the first number is taken
	if a := s.ask(t, s.line(opStorageArrayCreate, `"level":"raid1","drives":["`+idOf("nvme0n1")+`","`+idOf("nvme1n1")+`"],"name":"daten","fs":"ext4","erase":false`)); a.Code != codeAccepted {
		t.Fatalf("create: %s", a.Code)
	}
	s.part(t, "nvme0n1", "nvme0n1p1")
	s.part(t, "nvme1n1", "nvme1n1p1")
	if st := s.settle(t); st.Result != codeSuccess {
		t.Fatalf("create ended %s", st.Result)
	}
	if got := s.deviceLines(1); !slices.Equal(got, []string{"/dev/nvme0n1 r", "/dev/nvme0n1p1 rw", "/dev/nvme1n1 r", "/dev/nvme1n1p1 rw", "/dev/block/9:65 rwm"}) {
		t.Errorf("devices %v", got)
	}
	if s.works[1].Array == nil || s.works[1].Array.Name != "md65" {
		t.Errorf("array %+v", s.works[1].Array)
	}

	s = storageRig(t)
	s.mirror(t, 1)
	if a := s.ask(t, s.line(opStorageArrayAdd, `"id":"`+idOf("md127")+`","drives":["`+idOf("nvme1n1")+`"],"erase":false`)); a.Code != codeAccepted {
		t.Fatalf("add: %s", a.Code)
	}
	s.part(t, "nvme1n1", "nvme1n1p1")
	if st := s.settle(t); st.Result != codeSuccess {
		t.Fatalf("add ended %s", st.Result)
	}
	if got := s.deviceLines(1); !slices.Equal(got, []string{"/dev/nvme1n1 r", "/dev/nvme1n1p1 rw", "/dev/md127 rw", "/dev/nvme0n1p1 rw"}) {
		t.Errorf("devices %v", got)
	}
	// Unmounting keeps the entry of the mirror, so that it stays Oarfish's.
	if a := s.ask(t, s.line(opStorageUnmount, `"id":"`+idOf("md127v")+`"`)); a.Code != codeAccepted || s.settle(t).Result != codeSuccess {
		t.Fatalf("unmount: %s", a.Code)
	}
	if kept, _ := s.readVolumes(); len(kept) != 1 {
		t.Errorf("list after unmounting %+v", kept)
	}
	// ADR 0018 A3: the check opens the devices to read, the new file system
	// writes to the array only and keeps the entry of the array.
	for _, op := range []string{opStorageArrayCheck, opStorageArrayCheckStop} {
		if a := s.ask(t, s.line(op, `"id":"`+idOf("md127")+`"`)); a.Code != codeAccepted || s.settle(t).Result != codeSuccess {
			t.Fatalf("%s: %s", op, a.Code)
		}
	}
	if a := s.ask(t, s.line(opStorageArrayFormat, `"id":"`+idOf("md127")+`","name":"neu","fs":"ext4","erase":false`)); a.Code != codeDriveNotEmpty {
		t.Errorf("format without erase: %s", a.Code)
	}
	if got := s.deviceLines(len(s.argvs) - 1); !slices.Equal(got, []string{"/dev/md127 r", "/dev/nvme0n1 r", "/dev/nvme0n1p1 r"}) {
		t.Errorf("devices of a check %v", got)
	}
	before, _ := s.readVolumes()
	s.made = &storageMade{Name: "neu", UUID: otherUUID, Array: arrayUUID}
	if a := s.ask(t, s.line(opStorageArrayFormat, `"id":"`+idOf("md127")+`","name":"neu","fs":"ext4","erase":true`)); a.Code != codeAccepted || s.settle(t).Result != codeSuccess {
		t.Fatalf("format: %s", a.Code)
	}
	if got := s.deviceLines(len(s.argvs) - 1); !slices.Equal(got, []string{"/dev/md127 rw", "/dev/nvme0n1 r", "/dev/nvme0n1p1 r"}) {
		t.Errorf("devices of a new file system %v", got)
	}
	// The entry of the array is the new one and there is one only.
	kept, _ := s.readVolumes()
	if len(kept) != len(before) || !slices.Contains(kept, keptVolume{Name: "neu", UUID: otherUUID, Array: arrayUUID}) {
		t.Errorf("list after formatting %+v", kept)
	}
	s.made = nil
	if a := s.ask(t, s.line(opStorageArrayRemove, `"id":"`+idOf("md127")+`"`)); a.Code != codeAccepted || s.settle(t).Result != codeSuccess {
		t.Fatalf("remove: %s", a.Code)
	}
	if kept, _ := s.readVolumes(); len(kept) != 0 {
		t.Errorf("list after dissolving %+v", kept)
	}
	if got := s.deviceLines(len(s.argvs) - 1); !slices.Equal(got, []string{"/dev/md127 rw", "/dev/nvme0n1p1 rw", "/dev/nvme0n1 rw"}) {
		t.Errorf("devices of dissolving %v", got)
	}
}

// ORB-STO-011: mounting opens the drive to read only, unmounting drops the
// entry of a drive.
func TestStorageMountAndUnmount(t *testing.T) {
	s := storageRig(t)
	s.made = &storageMade{Name: "fotos", UUID: stickUUID}
	if a := s.ask(t, s.line(opStorageMount, `"id":"`+idOf("sdb1")+`","name":"fotos"`)); a.Code != codeAccepted || s.settle(t).Result != codeSuccess {
		t.Fatalf("mount: %s", a.Code)
	}
	if got := s.deviceLines(0); !slices.Equal(got, []string{"/dev/sdb r", "/dev/sdb1 r"}) {
		t.Errorf("devices %v", got)
	}
	v := &s.list.Drives[3].Volumes[0]
	s.list.Drives[3].State, v.Mount, v.Unit = "mounted", "/mnt/fotos", true
	s.made = nil
	if a := s.ask(t, s.line(opStorageUnmount, `"id":"`+idOf("sdb1")+`"`)); a.Code != codeAccepted || s.settle(t).Result != codeSuccess {
		t.Fatalf("unmount: %s", a.Code)
	}
	if w := s.works[1]; w.Name != "fotos" || w.UUID != stickUUID {
		t.Errorf("unmount %+v", w)
	}
	if kept, _ := s.readVolumes(); len(kept) != 0 {
		t.Errorf("list %+v", kept)
	}
}

// While a change runs, a second one, a package operation and a restart wait;
// a worker that leaves no result ends the operation.
func TestStorageOneChangeAtATime(t *testing.T) {
	s := storageRig(t)
	s.o.runner = func(path string, d time.Duration, args []string) (runResult, error) { // the unit stays active
		r, err := s.run(path, d, args)
		if path == "/fake/systemd-run" && args[0] == "--unit="+workerUnit(classStorage) {
			s.setActive(workerUnit(classStorage), true)
		}
		return r, err
	}
	if a := s.ask(t, s.line(opStorageMount, `"id":"`+idOf("sdb1")+`","name":"daten"`)); a.Code != codeAccepted {
		t.Fatalf("mount: %s", a.Code)
	}
	first := s.next
	if st := s.status(t); st.Done || st.Phase != "mounting" {
		t.Errorf("%+v", st)
	}
	if a := s.ask(t, s.line(opStorageFormat, formatMembers("nvme0n1", "daten", "ext4", "false"))); a.Code != codeBusy {
		t.Errorf("a second change: %s", a.Code)
	}
	if a := s.ask(t, power(opSystemReboot)); a.Code != codeBusy {
		t.Errorf("a restart: %s", a.Code)
	}
	// A list that asks at the same time is served.
	if a := s.ask(t, s.line(opStorageDrives, "")); a.Code != codeSuccess {
		t.Errorf("the list: %s", a.Code)
	}
	paths, _ := filepath.Glob(filepath.Join(s.resultsDir(), "*.json"))
	for _, p := range paths {
		os.Remove(p)
	}
	s.setActive(workerUnit(classStorage), false)
	s.next = first
	if st := s.settle(t); st.Result != codeEndedWithoutResult {
		t.Errorf("a worker without a result: %s", st.Result)
	}
}

// ST-4: ten erasing operations in an hour, kept over the life of a broker.
func TestStorageEraseLimit(t *testing.T) {
	s := storageRig(t)
	s.refusal = string(codeStorageFailed)
	line := func() string { return s.line(opStorageFormat, formatMembers("nvme0n1", "daten", "ext4", "false")) }
	for i := range erasuresPerHour {
		if a := s.ask(t, line()); a.Code != codeAccepted {
			t.Fatalf("%d: %s", i, a.Code)
		}
		s.settle(t)
	}
	s.broker = newBroker(s.o, testUID, s.j)
	if a := s.ask(t, line()); a.Code != codeRateLimited || a.RetryAfterS < 3000 {
		t.Errorf("the eleventh: %+v", a)
	}
	s.clock.add(time.Hour)
	if a := s.ask(t, line()); a.Code != codeAccepted {
		t.Errorf("an hour later: %s", a.Code)
	}
}

func TestStorageToolInstall(t *testing.T) {
	s := storageRig(t)
	if a := s.ask(t, s.line(opStorageToolInstall, `"tool":"raid"`)); a.Code != codeAccepted || s.settle(t).Result != codeSuccess {
		t.Fatalf("install: %s", a.Code)
	}
	if s.works[0].Tool != "raid" || s.argvs[0][0] != "--unit="+workerUnit(classStorageTools) {
		t.Errorf("work %+v, %v", s.works[0], s.argvs[0])
	}
}

// The request takes ids and values of fixed lists, and nothing like a path, a
// program or an option.
func TestStorageRequestForms(t *testing.T) {
	id := idOf("sda")
	s := storageRig(t)
	for name, l := range map[string]string{
		"a path for a drive":  s.line(opStorageFormat, `"drives":["/dev/sda"],"name":"a","fs":"ext4","erase":true`),
		"two drives":          s.line(opStorageFormat, `"drives":["`+id+`","`+idOf("sdb")+`"],"name":"a","fs":"ext4","erase":true`),
		"no drive":            s.line(opStorageFormat, `"drives":[],"name":"a","fs":"ext4","erase":true`),
		"another file system": s.line(opStorageFormat, `"drives":["`+id+`"],"name":"a","fs":"ntfs","erase":true`),
		"erase as text":       s.line(opStorageFormat, `"drives":["`+id+`"],"name":"a","fs":"ext4","erase":"true"`),
		"without erase":       s.line(opStorageFormat, `"drives":["`+id+`"],"name":"a","fs":"ext4"`),
		"an option":           s.line(opStorageFormat, `"drives":["`+id+`"],"name":"a","fs":"ext4","erase":true,"options":"-F"`),
		"another level":       s.line(opStorageArrayCreate, `"level":"raid0","drives":["`+id+`","`+idOf("sdb")+`"],"name":"a","fs":"ext4","erase":true`),
		"one member":          s.line(opStorageArrayCreate, `"level":"raid1","drives":["`+id+`"],"name":"a","fs":"ext4","erase":true`),
		"the same twice":      s.line(opStorageArrayCreate, `"level":"raid1","drives":["`+id+`","`+id+`"],"name":"a","fs":"ext4","erase":true`),
		"another tool":        s.line(opStorageToolInstall, `"tool":"nginx"`),
		"a null":              s.line(opStorageUnmount, `"id":null`),
	} {
		if a := s.ask(t, l); a.Code != codeBadRequest {
			t.Errorf("%s: %s", name, a.Code)
		}
	}
}

// The one form of a device in the vector.
func TestStorageDeviceRule(t *testing.T) {
	for d, want := range map[string]bool{
		"/dev/sda rw": true, "/dev/nvme0n1p1 r": true, "/dev/mmcblk1p2 rw": true, "/dev/md127 rw": true, "/dev/block/9:64 rwm": true,
		"/dev/block/8:0 rwm": false, "/dev/mem rw": false, "/dev/sda rwm": false, "block-* rw": false, "/dev/../dev/sda rw": false, "/dev/sda rw\n": false, "char-* r": false,
	} {
		if got := deviceRule.MatchString("--property=DeviceAllow=" + d); got != want {
			t.Errorf("%q: %v", d, got)
		}
	}
}

// FuzzStorageResult: arbitrary bytes as the lists of a worker. Nothing panics,
// and what is taken holds only names of the fixed forms.
func FuzzStorageResult(f *testing.F) {
	f.Add([]byte(`{"drives":[{"id":"` + idOf("sda") + `","name":"sda","kind":"usb","state":"empty"}],"raid":"ready","smart":"ready"}`))
	f.Add([]byte(`[{"name":"nvme0n1","warning":true,"celsius":40}]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if l, err := decodeStorageList(data); err == nil {
			l.mark([]keptVolume{{Name: "a", UUID: "b"}})
			l.strip()
			for _, d := range l.Drives {
				if !deviceRule.MatchString("--property=DeviceAllow=/dev/" + d.Name + " rw") {
					t.Errorf("drive %q", d.Name)
				}
			}
		}
		if h, err := decodeStorageHealth(data); err == nil && len(*h) > 16 {
			t.Error("too many")
		}
	})
}
