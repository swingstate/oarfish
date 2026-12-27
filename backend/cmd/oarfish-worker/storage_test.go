package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeStore is a system in a temporary folder: a tree like sysfs, a mount
// table, and programs that change both the way the real ones do.
type fakeStore struct {
	journal string // what journalctl answers
	storageHost
	t      *testing.T
	sigs   map[string]string // what blkid -o udev prints per device; "?" is unreadable
	mounts []string
	calls  []string
	fail   string // a program that ends with an error
	inUse  bool   // systemctl stop does not unmount
	chowns []string
	minor  int
	seqs   map[string]string // what the open device says, when it differs
	// noTable: sfdisk ends well, but the kernel shows no partition.
	noTable bool
	noLinks bool // the system makes no link for a new file system
}

// links makes the links by UUID, as udev does a moment later.
func (f *fakeStore) links() {
	for dev, s := range f.sigs {
		_, rest, ok := strings.Cut(s, "ID_FS_UUID=")
		if uuid, _, _ := strings.Cut(rest, "\n"); ok && uuid != "" && !f.noLinks {
			f.dir("/dev/disk/by-uuid")
			link := f.path("/dev/disk/by-uuid/" + uuid)
			os.Remove(link)
			f.must(os.Symlink("../../"+dev, link))
		}
	}
}

const (
	uuidA = "11111111-2222-3333-4444-555555555555"
	uuidB = "99999999-8888-7777-6666-555555555555"
	uuidR = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	gb    = 1 << 30
)

func newFakeStore(t *testing.T) *fakeStore {
	t.Helper()
	f := &fakeStore{t: t, sigs: map[string]string{}, seqs: map[string]string{}}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.root, f.updateDir = root, "/none"
	for _, d := range []string{"/sys/block", "/sys/class/block", "/sys/dev/block", "/dev", "/proc", "/mnt", "/usr/sbin", "/etc/systemd/system"} {
		f.dir(d)
	}
	f.file("/etc/passwd", "root:x:0:0:root:/root:/bin/bash\ndaemon:x:1:1::/:/usr/sbin/nologin\nperson:x:1000:1000::/home/person:/bin/bash\n")
	f.file("/proc/filesystems", "nodev\tsysfs\n\text4\n\texfat\n\tvfat\n\tntfs3\n\tbtrfs\n\txfs\n")
	f.file("/proc/swaps", "Filename\tType\tSize\tUsed\tPriority\n")
	f.dir("/sys/module/raid1")
	for _, p := range []string{"/usr/sbin/mkfs.ext4", "/usr/sbin/mkfs.exfat", "/usr/sbin/mkfs.btrfs", mdadmTool} {
		f.file(p, "")
	}
	f.run, f.claim = f.program, f.open
	f.hold = func(string) (func(), error) { return func() {}, nil }
	f.nvme = func(string) ([]byte, error) { return nil, errors.New("no") }
	f.wait = func(time.Duration) { f.links() }
	f.chown = func(p string, uid, gid int) error {
		f.chowns = append(f.chowns, fmt.Sprintf("%s %d:%d", strings.TrimPrefix(p, f.root), uid, gid))
		return nil
	}
	f.table()
	return f
}

func (f *fakeStore) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}
func (f *fakeStore) dir(p string) { f.t.Helper(); f.must(os.MkdirAll(f.path(p), 0o755)) }
func (f *fakeStore) file(p, content string) {
	f.t.Helper()
	f.dir(path.Dir(p))
	f.must(os.WriteFile(f.path(p), []byte(content), 0o644))
}

// device adds a block device at a place of /sys/devices.
func (f *fakeStore) device(at, name string, size uint64) {
	f.t.Helper()
	f.minor++
	p := "/sys/devices/" + at + "/" + name
	f.file(p+"/size", fmt.Sprintln(size/512))
	f.dir(p + "/holders")
	number := fmt.Sprintf("8:%d", f.minor)
	f.file(p+"/dev", number+"\n")
	for _, link := range []string{"/sys/class/block/" + name, "/sys/dev/block/" + number} {
		f.must(os.Symlink(f.path(p), f.path(link)))
	}
	f.file("/dev/"+name, "")
}

func (f *fakeStore) drive(at, name string, size uint64) {
	f.t.Helper()
	f.device(at, name, size)
	p := "/sys/devices/" + at + "/" + name
	f.must(os.Symlink(f.path(p), f.path("/sys/block/"+name)))
	f.file(p+"/diskseq", fmt.Sprintln(f.minor+100))
	f.dir(p + "/slaves")
	f.file(p+"/removable", "0\n")
}

func (f *fakeStore) place(name string) string {
	p, err := os.Readlink(f.path("/sys/class/block/" + name))
	f.must(err)
	return strings.TrimPrefix(p, f.root)
}

func (f *fakeStore) part(drive, name string, size uint64) {
	f.t.Helper()
	f.device(strings.TrimPrefix(f.place(drive), "/sys/devices/"), name, size)
	f.file(f.place(name)+"/partition", "1\n")
}

// over puts a device on top of others: a mirror or a mapped device.
func (f *fakeStore) over(name string, size uint64, below ...string) {
	f.t.Helper()
	f.drive("virtual/block", name, size)
	for _, b := range below {
		f.file(f.place(name)+"/slaves/"+b, "")
		f.file(f.place(b)+"/holders/"+name, "")
	}
}

func (f *fakeStore) md(name string, degraded int, below ...string) {
	f.t.Helper()
	f.over(name, 8*gb, below...)
	for k, v := range map[string]string{"raid_disks": "2", "level": "raid1", "degraded": fmt.Sprint(degraded), "array_state": "clean", "component_size": fmt.Sprint(8 * gb / 1024)} {
		f.file(f.place(name)+"/md/"+k, v+"\n")
	}
	for _, b := range below {
		f.file(f.place(name)+"/md/dev-"+b+"/offset", "2048\n")
		f.sigs[b] = "ID_FS_TYPE=linux_raid_member\nID_FS_USAGE=raid\nID_FS_UUID=" + uuidR + "\nID_FS_LABEL_ENC=any:oarfish-daten\n"
	}
}

func (f *fakeStore) mountAt(name, point, fsType string) {
	f.t.Helper()
	number := strings.TrimSpace(f.text(f.place(name) + "/dev"))
	f.mounts = append(f.mounts, fmt.Sprintf("%d 1 %s / %s rw - %s /dev/%s rw", 30+len(f.mounts), number, point, fsType, name))
	f.table()
}

func (f *fakeStore) table() { f.file("/proc/self/mountinfo", strings.Join(f.mounts, "\n")+"\n") }

func signed(fsType, uuid, label string) string {
	return "ID_FS_TYPE=" + fsType + "\nID_FS_USAGE=filesystem\nID_FS_UUID=" + uuid + "\nID_FS_LABEL_ENC=" + label + "\n"
}

// card is the usual system: an SD card with / and a boot partition.
func (f *fakeStore) card() {
	f.t.Helper()
	f.drive("platform/soc/mmc_host/mmc0", "mmcblk0", 32*gb)
	f.part("mmcblk0", "mmcblk0p1", gb/2)
	f.part("mmcblk0", "mmcblk0p2", 31*gb)
	f.mountAt("mmcblk0p2", "/", "ext4")
	f.mountAt("mmcblk0p1", "/boot/firmware", "vfat")
}

func (f *fakeStore) nvmes() {
	f.t.Helper()
	f.drive("platform/pcie/nvme/nvme0", "nvme0n1", 16*gb)
	f.drive("platform/pcie/nvme/nvme1", "nvme1n1", 16*gb)
}

func (f *fakeStore) open(name string) (string, bool, error) {
	if f.sigs[name] == "?" {
		return "", false, errors.New("input/output error")
	}
	for _, n := range append([]string{name}, (&lookup{h: f.storageHost}).partitions(name)...) {
		if len(f.names("/sys/class/block/"+n+"/holders")) > 0 || slices.ContainsFunc(f.mounts, func(m string) bool { return strings.Contains(m, " /dev/"+n+" ") }) {
			return "", true, errors.New("busy")
		}
	}
	if s := f.seqs[name]; s != "" {
		return s, false, nil
	}
	return f.text("/sys/block/" + name + "/diskseq"), false, nil
}

func (f *fakeStore) program(_ context.Context, program string, args []string, stdin string) ([]byte, int, error) {
	last := path.Base(args[len(args)-1])
	if program == blkidTool {
		switch s := f.sigs[last]; s {
		case "":
			return nil, 2, nil
		case "?":
			return nil, 2, errors.New("exit")
		default:
			return []byte(s), 0, nil
		}
	}
	f.calls = append(f.calls, strings.Join(append([]string{path.Base(program)}, args...), " "))
	if program == journalTool {
		return []byte(f.journal), 0, nil
	}
	if f.fail != "" && strings.Contains(f.calls[len(f.calls)-1], f.fail) {
		return nil, 1, nil
	}
	switch program {
	case wipefsTool:
		delete(f.sigs, last)
	case sfdiskTool:
		if !strings.HasPrefix(stdin, "label: gpt\ntype=") {
			f.t.Errorf("sfdisk reads %q", stdin)
		}
		f.sigs[last] = "ID_PART_TABLE_TYPE=gpt\n"
		p := last + "1"
		if strings.HasPrefix(last, "nvme") {
			p = last + "p1"
		}
		if !f.noTable && !f.exists("/sys/class/block/"+p) {
			f.part(last, p, partitionOf(16*gb, 512))
		}
		delete(f.sigs, p)
	case mdadmTool:
		switch args[0] {
		case "--create":
			var members []string
			for _, a := range args {
				if m := path.Base(a); strings.HasPrefix(a, "/dev/") && !strings.HasPrefix(m, "md") {
					members = append(members, m)
				}
			}
			f.md(path.Base(args[1]), 0, members...)
		case "--manage":
			if args[3] == "--add" {
				f.file(f.place(path.Base(args[1]))+"/slaves/"+last, "")
			}
		case "--stop":
			f.must(os.RemoveAll(f.path(f.place(last) + "/md")))
			for _, s := range f.names(f.place(last) + "/slaves") {
				f.must(os.RemoveAll(f.path(f.place(s) + "/holders")))
			}
		case "--zero-superblock":
			delete(f.sigs, last)
		}
	case systemctl:
		name, _ := strings.CutPrefix(strings.TrimSuffix(last, ".mount"), "mnt-")
		switch args[0] {
		case "start":
			if u, ok := f.readUnit(name); ok {
				for dev, s := range f.sigs {
					if strings.Contains(s, u.uuid) {
						f.dir("/mnt/" + name)
						f.mountAt(dev, "/mnt/"+name, u.fsType)
					}
				}
			}
		case "stop":
			if !f.inUse {
				f.mounts = slices.DeleteFunc(f.mounts, func(m string) bool { return strings.Contains(m, " /mnt/"+name+" ") })
				f.table()
			}
		}
	default:
		if strings.HasPrefix(path.Base(program), "mkfs.") {
			uuid := uuidB
			if strings.HasPrefix(last, "nvme1") {
				uuid = uuidA
			}
			f.sigs[last] = signed(strings.TrimPrefix(path.Base(program), "mkfs."), uuid, "daten")
		}
	}
	return nil, 0, nil
}

func (f *fakeStore) find(name string) drive {
	f.t.Helper()
	l := f.look(nil)
	i := slices.IndexFunc(l.Drives, func(d drive) bool { return d.Name == name })
	if i < 0 {
		f.t.Fatalf("no drive %s in %+v", name, l.Drives)
	}
	return l.Drives[i]
}

// ST-3, ORB-STO-009: whatever the system starts from is the system's, however
// it lies on the drives; when that cannot be found, nothing is offered.
func TestStorageSystemDrive(t *testing.T) {
	for name, c := range map[string]struct {
		build func(f *fakeStore)
		want  map[string]string // the state of each drive
	}{
		"SD card": {func(f *fakeStore) { f.card(); f.nvmes() }, map[string]string{"mmcblk0": "system", "nvme0n1": "empty", "nvme1n1": "empty"}},
		"USB drive": {func(f *fakeStore) {
			f.drive("platform/usb1/1-1/host0", "sda", 64*gb)
			f.part("sda", "sda1", 60*gb)
			f.mountAt("sda1", "/", "ext4")
			f.nvmes()
		}, map[string]string{"sda": "system", "nvme0n1": "empty"}},
		"NVMe drive": {func(f *fakeStore) {
			f.nvmes()
			f.part("nvme0n1", "nvme0n1p2", 10*gb)
			f.mountAt("nvme0n1p2", "/", "ext4")
		}, map[string]string{"nvme0n1": "system", "nvme1n1": "empty"}},
		"mirror": {func(f *fakeStore) {
			f.nvmes()
			f.part("nvme0n1", "nvme0n1p1", 9*gb)
			f.part("nvme1n1", "nvme1n1p1", 9*gb)
			f.md("md0", 0, "nvme0n1p1", "nvme1n1p1")
			f.mountAt("md0", "/", "ext4")
			f.drive("platform/usb1/1-1/host0", "sda", gb)
		}, map[string]string{"nvme0n1": "system", "nvme1n1": "system", "sda": "empty"}},
		"mapped device": {func(f *fakeStore) {
			f.nvmes()
			f.part("nvme0n1", "nvme0n1p3", 9*gb)
			f.over("dm-0", 9*gb, "nvme0n1p3")
			f.mountAt("dm-0", "/", "ext4")
		}, map[string]string{"nvme0n1": "system", "nvme1n1": "empty"}},
		"swap on another drive": {func(f *fakeStore) {
			f.card()
			f.nvmes()
			f.part("nvme0n1", "nvme0n1p1", gb)
			f.file("/proc/swaps", "Filename\tType\tSize\tUsed\tPriority\n/dev/nvme0n1p1 partition 1 0 -2\n")
		}, map[string]string{"mmcblk0": "system", "nvme0n1": "system", "nvme1n1": "empty"}},
		"swap in a file on another drive": {func(f *fakeStore) {
			f.card()
			f.nvmes()
			f.part("nvme0n1", "nvme0n1p1", gb)
			f.mountAt("nvme0n1p1", "/mnt/x", "ext4")
			f.file("/proc/swaps", "Filename\tType\tSize\tUsed\tPriority\n/mnt/x/swap file 1 0 -2\n")
		}, map[string]string{"nvme0n1": "system", "nvme1n1": "empty"}},
		"home and var on other drives": {func(f *fakeStore) {
			f.card()
			f.nvmes()
			f.mountAt("nvme0n1", "/home", "ext4")
			f.mountAt("nvme1n1", "/var/lib/docker", "ext4")
		}, map[string]string{"nvme0n1": "system", "nvme1n1": "system"}},
		"btrfs over two drives": {func(f *fakeStore) {
			f.nvmes()
			f.drive("platform/usb1/1-1/host0", "sda", gb)
			f.file("/sys/fs/btrfs/"+uuidA+"/devices/nvme0n1", "")
			f.file("/sys/fs/btrfs/"+uuidA+"/devices/nvme1n1", "")
			f.mounts = append(f.mounts, "30 1 0:27 /@ / rw - btrfs /dev/nvme0n1 rw")
			f.table()
		}, map[string]string{"nvme0n1": "system", "nvme1n1": "system", "sda": "empty"}},
		"unknown root": {func(f *fakeStore) {
			f.nvmes()
			f.mounts = append(f.mounts, "30 1 0:27 / / rw - overlay overlay rw")
			f.table()
		}, map[string]string{"nvme0n1": "busy", "nvme1n1": "busy"}},
		"no mount table": {func(f *fakeStore) { f.nvmes(); os.Remove(f.path("/proc/self/mountinfo")) }, map[string]string{"nvme0n1": "busy"}},
		"unknown swap": {func(f *fakeStore) {
			f.card()
			f.nvmes()
			f.file("/proc/swaps", "Filename\tType\tSize\tUsed\tPriority\n/dev/mapper/gone partition 1 0 -2\n")
		}, map[string]string{"mmcblk0": "system", "nvme0n1": "busy"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeStore(t)
			c.build(f)
			for n, want := range c.want {
				d := f.find(n)
				if d.State != want {
					t.Errorf("%s is %s (%s), want %s", n, d.State, d.Reason, want)
				}
				if want == "busy" && d.Reason != reasonNoRoot {
					t.Errorf("%s: reason %q", n, d.Reason)
				}
				if want == "empty" {
					continue
				}
				// And no operation touches it.
				q := storageRequest{Stage: stagePrepare, Drives: []storageTarget{{Name: n, ID: d.ID}}, Name: "daten", FS: "ext4", Erase: true}
				if refusal, _ := f.change(opStorageFormat, q); refusal != refusalDriveSystem || len(f.calls) != 0 {
					t.Errorf("format of %s: %s, ran %v", n, refusal, f.calls)
				}
			}
		})
	}
}

// ST-2, ORB-STO-005: every kind and any number of drives.
func TestStorageKindsAndCounts(t *testing.T) {
	f := newFakeStore(t)
	f.card()
	f.file("/sys/devices/platform/soc/mmc_host/mmc0/mmcblk0/device/type", "SD\n")
	f.file("/sys/devices/platform/soc/mmc_host/mmc0/mmcblk0/device/name", "TEST1\n")
	f.nvmes()
	f.file("/sys/devices/platform/pcie/nvme/nvme0/nvme0n1/device/model", "Test Drive 1  \x01\n")
	f.file("/sys/devices/platform/pcie/nvme/nvme0/nvme0n1/device/device/current_link_speed", "5.0 GT/s PCIe\n")
	f.file("/sys/devices/platform/pcie/nvme/nvme0/nvme0n1/device/device/current_link_width", "1\n")
	f.drive("platform/usb1/1-1/host0/target0", "sda", gb)
	f.file("/sys/devices/platform/usb1/1-1/speed", "5000\n")
	f.drive("pci0/ata1/host1", "sdb", gb)
	f.drive("platform/soc/mmc_host/mmc1", "mmcblk1", gb)
	f.file("/sys/devices/platform/soc/mmc_host/mmc1/mmcblk1/device/type", "MMC\n")
	f.drive("pci0/virtio1", "vda", gb)
	f.drive("somewhere", "sdc", 0) // a card reader without a card
	f.over("loop3", gb)
	want := map[string][2]string{"mmcblk0": {"sd", ""}, "nvme0n1": {"nvme", "PCIe 5.0 GT/s x1"}, "nvme1n1": {"nvme", ""}, "sda": {"usb", "USB 5000 Mbit/s"},
		"sdb": {"sata", ""}, "mmcblk1": {"emmc", ""}, "vda": {"virtual", ""}, "sdc": {"unknown", ""}}
	l := f.look(nil)
	if len(l.Drives) != len(want) || l.Drives[0].Name != "mmcblk0" {
		t.Fatalf("%d drives, first %s", len(l.Drives), l.Drives[0].Name)
	}
	ids := map[string]bool{}
	for _, d := range l.Drives {
		if w := want[d.Name]; d.Kind != w[0] || d.Link != w[1] {
			t.Errorf("%s: %s, %q", d.Name, d.Kind, d.Link)
		}
		ids[d.ID] = true
	}
	if len(ids) != len(want) {
		t.Error("two drives have one id")
	}
	if d := f.find("nvme0n1"); d.Model != "Test Drive 1" {
		t.Errorf("model %q", d.Model)
	}
	if d := f.find("sdc"); d.State != driveFailed || d.Reason != reasonNoMedium {
		t.Errorf("reader without a card: %s", d.State)
	}
	for i := range maxDrives {
		f.drive("many", "sd"+string(rune('d'+i)), gb)
	}
	if l := f.look(nil); len(l.Drives) != maxDrives || l.More != len(want) || l.Drives[0].State != driveSystem {
		t.Errorf("%d drives, %d more", len(l.Drives), l.More)
	}
}

// The states of a drive that is not the system's.
func TestStorageStates(t *testing.T) {
	for name, c := range map[string]struct {
		prep          func(f *fakeStore)
		state, reason string
	}{
		"empty":          {func(*fakeStore) {}, driveEmpty, ""},
		"an empty table": {func(f *fakeStore) { f.sigs["nvme0n1"] = "ID_PART_TABLE_TYPE=gpt\n" }, driveOther, ""},
		"a file system":  {func(f *fakeStore) { f.sigs["nvme0n1"] = signed("ext4", uuidA, "daten") }, driveAvailable, ""},
		"on a partition": {func(f *fakeStore) {
			f.part("nvme0n1", "nvme0n1p1", gb)
			f.sigs["nvme0n1p1"] = signed("ntfs", "0123456789ABCDEF", "win")
		}, driveAvailable, ""},
		"encrypted":     {func(f *fakeStore) { f.sigs["nvme0n1"] = "ID_FS_TYPE=crypto_LUKS\nID_FS_USAGE=crypto\n" }, driveOther, ""},
		"contradicting": {func(f *fakeStore) { f.sigs["nvme0n1"] = "ID_FS_AMBIVALENT=a b\n" }, driveOther, ""},
		"mounted by hand": {func(f *fakeStore) {
			f.sigs["nvme0n1"] = signed("ext4", uuidA, "")
			f.mountAt("nvme0n1", "/mnt/daten", "ext4")
		}, driveBusy, reasonMounted},
		"a mirror's":            {func(f *fakeStore) { f.part("nvme0n1", "nvme0n1p1", gb); f.md("md127", 1, "nvme0n1p1") }, driveInArray, ""},
		"below a mapped device": {func(f *fakeStore) { f.over("dm-3", gb, "nvme0n1") }, driveBusy, reasonHeld},
		"read-only":             {func(f *fakeStore) { f.file("/sys/devices/platform/pcie/nvme/nvme0/nvme0n1/ro", "1\n") }, driveFailed, reasonReadOnly},
		"does not answer":       {func(f *fakeStore) { f.sigs["nvme0n1"] = "?" }, driveFailed, reasonUnreadable},
		"mounted by Oarfish": {func(f *fakeStore) {
			f.sigs["nvme0n1"] = signed("ext4", uuidA, "")
			f.file(unitPath("daten"), mountUnit{name: "daten", uuid: uuidA, fsType: "ext4"}.text())
			f.mountAt("nvme0n1", "/mnt/daten", "ext4")
		}, driveMounted, ""},
	} {
		f := newFakeStore(t)
		f.card()
		f.nvmes()
		before := f.find("nvme0n1").ID
		c.prep(f)
		d := f.find("nvme0n1")
		if d.State != c.state || d.Reason != c.reason {
			t.Errorf("%s: %s %s, want %s %s", name, d.State, d.Reason, c.state, c.reason)
		}
		if name != "empty" && d.ID == before {
			t.Errorf("%s: the id did not change", name)
		}
	}
}

func target(d drive) storageTarget { return storageTarget{Name: d.Name, ID: d.ID, Seq: d.seq} }

// both runs a change the way the broker does.
func (f *fakeStore) both(op string, q storageRequest) (string, *storageMade) {
	f.t.Helper()
	q.Stage = stagePrepare
	for _, d := range q.Drives {
		q.Allowed = append(q.Allowed, d.Name)
	}
	if q.Array != nil {
		q.Allowed = append(q.Allowed, q.Array.Name)
	}
	if refusal, _ := f.change(op, q); refusal != refusalNone {
		return refusal, nil
	}
	q.Stage, q.Allowed = stageFinish, nil
	for i := range q.Drives {
		q.Drives[i].Part = (&lookup{h: f.storageHost}).partitions(q.Drives[i].Name)[0]
	}
	if op == opStorageArrayCreate {
		q.Array = &storageTarget{Name: "md64"}
	}
	return f.change(op, q)
}

// ORB-STO-008, ORB-STO-012: format writes the table, the file system and the
// mount unit with fixed arguments.
func TestStorageFormat(t *testing.T) {
	f := newFakeStore(t)
	f.card()
	f.nvmes()
	refusal, made := f.both(opStorageFormat, storageRequest{Drives: []storageTarget{target(f.find("nvme0n1"))}, Name: "daten", FS: "ext4"})
	if refusal != refusalNone || made == nil || *made != (storageMade{Name: "daten", UUID: uuidB}) {
		t.Fatalf("%s %+v", refusal, made)
	}
	want := []string{
		"wipefs --all --quiet /dev/nvme0n1",
		"sfdisk --quiet --wipe always --wipe-partitions always /dev/nvme0n1",
		"mkfs.ext4 -F -q -L daten -E root_owner=1000:1000 /dev/nvme0n1p1",
		"systemctl enable --quiet --no-reload mnt-daten.mount", "systemctl daemon-reload", "systemctl start mnt-daten.mount",
	}
	if !slices.Equal(f.calls, want) {
		t.Errorf("calls\n%s", strings.Join(f.calls, "\n"))
	}
	unit, _ := os.ReadFile(f.path(unitPath("daten")))
	if string(unit) != "# Written by Oarfish (page Speicher). Changed by hand, it is no longer managed there.\n[Unit]\nDescription=Oarfish volume daten\n\n"+
		"[Mount]\nWhat=/dev/disk/by-uuid/"+uuidB+"\nWhere=/mnt/daten\nType=ext4\nOptions=nofail,nodev,nosuid,noatime\n\n[Install]\nWantedBy=local-fs.target\n" {
		t.Errorf("unit\n%s", unit)
	}
	d := f.find("nvme0n1")
	if d.State != driveMounted || len(d.Volumes) != 1 || !d.Volumes[0].Unit {
		t.Errorf("afterwards %+v", d)
	}

	// exFAT knows no owner; Btrfs gets it after mounting.
	refusal, _ = f.both(opStorageFormat, storageRequest{Drives: []storageTarget{target(f.find("nvme1n1"))}, Name: "stick", FS: "btrfs"})
	if refusal != refusalNone || !slices.Equal(f.chowns, []string{"/mnt/stick 1000:1000"}) {
		t.Errorf("btrfs: %s, %v", refusal, f.chowns)
	}
	if u := (mountUnit{name: "stick", uuid: "ABCD-1234", fsType: "exfat", uid: 1000, gid: 1000}).text(); !strings.Contains(u, "noatime,uid=1000,gid=1000,fmask=0133,dmask=0022\n") {
		t.Errorf("unit of exFAT\n%s", u)
	}
}

// What is refused writes nothing at all.
func TestStorageFormatRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		prep func(f *fakeStore, q *storageRequest)
		want string
	}{
		"another id":        {func(_ *fakeStore, q *storageRequest) { q.Drives[0].ID = strings.Repeat("0", 32) }, refusalDriveChanged},
		"written meanwhile": {func(f *fakeStore, _ *storageRequest) { f.sigs["nvme0n1"] = signed("ext4", uuidA, "") }, refusalDriveChanged},
		"another drive":     {func(f *fakeStore, _ *storageRequest) { f.seqs["nvme0n1"] = "999" }, refusalDriveChanged},
		"mounted meanwhile": {func(f *fakeStore, _ *storageRequest) { f.mountAt("nvme0n1", "/mnt/x", "ext4") }, refusalDriveChanged},
		"data, no erase": {func(f *fakeStore, q *storageRequest) {
			f.sigs["nvme0n1"] = signed("ext4", uuidA, "")
			q.Drives[0].ID = f.find("nvme0n1").ID
		}, refusalDriveNotEmpty},
		"too small": {func(f *fakeStore, q *storageRequest) {
			f.file(f.place("nvme0n1")+"/size", "2048\n")
			q.Drives[0].ID = f.find("nvme0n1").ID
		}, refusalDriveTooSmall},
		"no such drive":        {func(_ *fakeStore, q *storageRequest) { q.Drives[0].Name = "loop0" }, refusalDriveUnknown},
		"a bad name":           {func(_ *fakeStore, q *storageRequest) { q.Name = "../x" }, refusalVolumeName},
		"a unit of that name":  {func(f *fakeStore, _ *storageRequest) { f.file(unitPath("daten"), "") }, refusalNameTaken},
		"a folder with files":  {func(f *fakeStore, _ *storageRequest) { f.file("/mnt/daten/x", "") }, refusalNameTaken},
		"a link as the folder": {func(f *fakeStore, _ *storageRequest) { f.must(os.Symlink("/etc", f.path("/mnt/daten"))) }, refusalNameTaken},
		"no program":           {func(_ *fakeStore, q *storageRequest) { q.FS = "xfs" }, refusalFilesystem},
		"an update":            {func(f *fakeStore, _ *storageRequest) { f.updateDir = "/up"; f.file("/up/state.json", "{") }, refusalOSBusy},
	} {
		f := newFakeStore(t)
		f.card()
		f.nvmes()
		q := storageRequest{Drives: []storageTarget{target(f.find("nvme0n1"))}, Name: "daten", FS: "ext4"}
		c.prep(f, &q)
		if refusal, _ := f.both(opStorageFormat, q); refusal != c.want || len(f.calls) != 0 {
			t.Errorf("%s: %s, want %s; ran %v", name, refusal, c.want, f.calls)
		}
	}
	// A program that fails ends the change, and a unit that does not mount
	// does not stay.
	for _, fail := range []string{"wipefs", "sfdisk", "mkfs.ext4", "systemctl start"} {
		f := newFakeStore(t)
		f.card()
		f.nvmes()
		q := storageRequest{Drives: []storageTarget{target(f.find("nvme0n1"))}, Name: "daten", FS: "ext4"}
		f.fail = fail
		if refusal, made := f.both(opStorageFormat, q); refusal != refusalStorageFailed || made != nil {
			t.Errorf("%s fails: %s", fail, refusal)
		}
		if f.exists(unitPath("daten")) || f.exists("/mnt/daten") {
			t.Errorf("%s fails: a unit or a folder stays", fail)
		}
	}
	f := newFakeStore(t)
	f.card()
	f.nvmes()
	f.noTable = true
	if refusal, _ := f.both(opStorageFormat, storageRequest{Drives: []storageTarget{target(f.find("nvme0n1"))}, Name: "daten", FS: "ext4"}); refusal != refusalStorageFailed {
		t.Errorf("no partition: %s", refusal)
	}
}

// The numbers of two NVMe drives of one model, read from a device: the second
// one has to be large enough to replace the first.
func TestStoragePartitionLength(t *testing.T) {
	const sector, drive, partition = 512, 250069680, 250066944
	const component, offset = 124966912 * 1024, 133120 * sector
	if got := partitionOf(drive*sector, sector); got != partition*sector || got < component+offset {
		t.Errorf("partition of %d sectors, want %d", got/sector, partition)
	}
	if got := partitionOf(drive*sector-1<<20, sector); got >= component+offset {
		t.Errorf("a smaller drive has %d sectors", got/sector)
	}
	// A whole number of MiB loses two; blocks of 4096 bytes keep more.
	if got := partitionOf(256<<20, 0); got != 254<<20 {
		t.Errorf("256 MiB: %d", got)
	}
	if a, b := partitionOf(10<<20+17<<10, 512), partitionOf(10<<20+17<<10, 4096); a != 9<<20 || b != 8<<20 {
		t.Errorf("blocks: %d and %d", a, b)
	}
	if got := partitionOf(1<<20, 512); got != 0 {
		t.Errorf("no room: %d", got)
	}
}

// ORB-STO-010: the mirror, a lost drive, the new one, and the end of it.
func TestStorageMirror(t *testing.T) {
	f := newFakeStore(t)
	f.card()
	f.nvmes()
	q := storageRequest{Drives: []storageTarget{target(f.find("nvme0n1")), target(f.find("nvme1n1"))}, Name: "daten", FS: "ext4", Level: "raid1"}
	refusal, made := f.both(opStorageArrayCreate, q)
	if refusal != refusalNone || made == nil || *made != (storageMade{Name: "daten", UUID: uuidB, Array: uuidR}) {
		t.Fatalf("%s %+v\n%s", refusal, made, strings.Join(f.calls, "\n"))
	}
	if want := "mdadm --create /dev/md64 --run --quiet --level=1 --raid-devices=2 --metadata=1.2 --bitmap=internal --homehost=any --name=oarfish-daten /dev/nvme0n1p1 /dev/nvme1n1p1"; !slices.Contains(f.calls, want) {
		t.Errorf("calls\n%s", strings.Join(f.calls, "\n"))
	}
	l := f.look(nil)
	if len(l.Arrays) != 1 || l.Arrays[0].Label != "oarfish-daten" || !slices.Equal(l.Arrays[0].Members, []string{"nvme0n1", "nvme1n1"}) || l.Arrays[0].Volume == nil || l.Arrays[0].Volume.Mount != "/mnt/daten" {
		t.Fatalf("arrays %+v", l.Arrays)
	}
	add := func(size uint64) string {
		f.drive("platform/usb1/1-1/host0", "sda", size)
		a := f.look(nil).Arrays[0]
		r, _ := f.both(opStorageArrayAdd, storageRequest{Drives: []storageTarget{target(f.find("sda"))}, Array: &storageTarget{Name: "md64", ID: a.ID}, UUID: uuidR})
		return r
	}
	if r := add(16 * gb); r != refusalAlreadyInState {
		t.Errorf("a whole mirror: %s", r)
	}
	f.file(f.place("md64")+"/md/degraded", "1\n")
	f.calls = nil
	a := f.look(nil).Arrays[0]
	f.file(f.place("sda")+"/size", fmt.Sprintln(4*gb/512))
	r, _ := f.both(opStorageArrayAdd, storageRequest{Drives: []storageTarget{target(f.find("sda"))}, Array: &storageTarget{Name: "md64", ID: a.ID}, UUID: uuidR})
	if r != refusalArrayTooSmall || len(f.calls) != 0 {
		t.Errorf("a smaller drive: %s, ran %v", r, f.calls)
	}
	f.file(f.place("sda")+"/size", fmt.Sprintln(16*gb/512))
	r, _ = f.both(opStorageArrayAdd, storageRequest{Drives: []storageTarget{target(f.find("sda"))}, Array: &storageTarget{Name: "md64", ID: a.ID}, UUID: uuidR})
	if r != refusalNone || !slices.Contains(f.calls, "mdadm --manage /dev/md64 --quiet --add /dev/sda1") {
		t.Errorf("a new drive: %s, ran %v", r, f.calls)
	}

	// Dissolving: refused while a file is open, then everything goes.
	a = f.look(nil).Arrays[0]
	remove := storageRequest{Array: &storageTarget{Name: "md64", ID: a.ID}, UUID: uuidR, Allowed: []string{"md64", "nvme0n1", "nvme1n1", "sda"}}
	f.inUse = true
	if r, _ := f.change(opStorageArrayRemove, remove); r != refusalVolumeInUse || !f.exists(unitPath("daten")) {
		t.Errorf("in use: %s", r)
	}
	f.inUse = false
	f.calls = nil
	if r, _ := f.change(opStorageArrayRemove, remove); r != refusalNone || f.exists(unitPath("daten")) || f.exists("/mnt/daten") {
		t.Fatalf("remove: %s", r)
	}
	if !slices.Contains(f.calls, "mdadm --stop --quiet /dev/md64") || !slices.Contains(f.calls, "mdadm --zero-superblock --quiet /dev/nvme1n1p1") || !slices.Contains(f.calls, "wipefs --all --quiet /dev/nvme0n1") {
		t.Errorf("calls\n%s", strings.Join(f.calls, "\n"))
	}
	// A mirror whose id or UUID is another is left alone.
	f.calls = nil
	if r, _ := f.change(opStorageArrayRemove, remove); r != refusalDriveUnknown || len(f.calls) != 0 {
		t.Errorf("gone: %s", r)
	}
	// Creating fails half way: the marks are taken back.
	f = newFakeStore(t)
	f.card()
	f.nvmes()
	q.Drives = []storageTarget{target(f.find("nvme0n1")), target(f.find("nvme1n1"))}
	f.fail = "mkfs.ext4"
	if r, _ := f.both(opStorageArrayCreate, q); r != refusalStorageFailed || !slices.Contains(f.calls, "mdadm --zero-superblock --quiet /dev/nvme0n1p1") {
		t.Errorf("mkfs fails: %s\n%s", r, strings.Join(f.calls, "\n"))
	}
}

// ORB-STO-011: an existing file system is mounted without being written, and
// unmounted only when the mount is Oarfish's and unused.
func TestStorageMount(t *testing.T) {
	f := newFakeStore(t)
	f.card()
	f.drive("platform/usb1/1-1/host0", "sda", gb)
	f.part("sda", "sda1", gb)
	f.sigs["sda1"] = signed("ntfs", "0123456789ABCDEF", "Fotos")
	v := f.find("sda").Volumes[0]
	q := storageRequest{Volume: &storageTarget{Name: "sda1", ID: v.ID}, Name: "fotos", UUID: v.UUID, Allowed: []string{"sda"}}
	refusal, made := f.change(opStorageMount, q)
	if refusal != refusalNone || made == nil || made.UUID != "0123456789ABCDEF" {
		t.Fatalf("%s %+v", refusal, made)
	}
	for _, c := range f.calls {
		if !strings.HasPrefix(c, "systemctl ") {
			t.Errorf("mounting ran %s", c)
		}
	}
	if u, ok := f.readUnit("fotos"); !ok || u.fsType != "ntfs3" || u.uid != 1000 {
		t.Errorf("unit %+v", u)
	}
	if refusal, _ := f.change(opStorageMount, q); refusal != refusalDriveChanged {
		t.Errorf("the old id: %s", refusal)
	}
	q.Volume.ID = f.find("sda").Volumes[0].ID
	f.inUse = true
	if refusal, _ := f.change(opStorageUnmount, q); refusal != refusalVolumeInUse || !f.exists(unitPath("fotos")) {
		t.Errorf("in use: %s", refusal)
	}
	f.inUse = false
	// A unit that somebody changed is not Oarfish's any more.
	good, _ := os.ReadFile(f.path(unitPath("fotos")))
	f.file(unitPath("fotos"), string(good)+"# mine\n")
	if refusal, _ := f.change(opStorageUnmount, q); refusal != refusalDriveBusy {
		t.Errorf("a changed unit: %s", refusal)
	}
	f.file(unitPath("fotos"), string(good))
	if refusal, _ := f.change(opStorageUnmount, q); refusal != refusalNone || f.exists(unitPath("fotos")) || f.exists("/mnt/fotos") {
		t.Errorf("unmount: %s", refusal)
	}
}

// systemd would wait 90 seconds for a link that never comes.
func TestStorageMountNeedsTheLink(t *testing.T) {
	f := newFakeStore(t)
	f.card()
	f.nvmes()
	f.sigs["nvme0n1"] = signed("ext4", uuidA, "")
	f.noLinks = true
	v := f.find("nvme0n1").Volumes[0]
	q := storageRequest{Volume: &storageTarget{Name: "nvme0n1", ID: v.ID}, Name: "daten", UUID: v.UUID, Allowed: []string{"nvme0n1"}}
	if refusal, _ := f.change(opStorageMount, q); refusal != refusalStorageFailed || slices.Contains(f.calls, "systemctl start mnt-daten.mount") || f.exists(unitPath("daten")) {
		t.Errorf("%s, ran %v", refusal, f.calls)
	}
}

// What the system can do is found, not compiled in.
func TestStorageAbilities(t *testing.T) {
	f := newFakeStore(t)
	l := f.look(nil)
	if !slices.Equal(l.Formats, []string{"ext4", "exfat", "btrfs"}) || l.RAID != "ready" || l.SMART != "missing" || !l.Owner {
		t.Errorf("%+v", l)
	}
	f.file("/etc/passwd", "a:x:1000:1000::/home/a:/bin/bash\nb:x:1001:1001::/home/b:/bin/sh\n")
	f.must(os.Remove(f.path(mdadmTool)))
	f.file(smartTool, "")
	f.file("/proc/filesystems", "\text4\n")
	f.file("/proc/sys/kernel/osrelease", "6.12.0-test\n")
	f.file("/lib/modules/6.12.0-test/modules.dep", "kernel/fs/exfat/exfat.ko.xz:\n")
	l = f.look(nil)
	if !slices.Equal(l.Formats, []string{"ext4", "exfat"}) || l.RAID != "missing" || l.SMART != "ready" || l.Owner {
		t.Errorf("%+v", l)
	}
	f.must(os.Remove(f.path("/sys/module/raid1")))
	if l = f.look(nil); l.RAID != "unsupported" {
		t.Errorf("raid %s", l.RAID)
	}
}

// page is a health page with the given bytes.
func healthPage(set map[int]byte) []byte {
	b := make([]byte, 512)
	b[1], b[2], b[3], b[4], b[5] = 0x37, 0x01, 100, 10, 5 // 311 K, spare 100 of 10, used 5
	b[48], b[112], b[128] = 2, 7, 9
	for i, v := range set {
		b[i] = v
	}
	return b
}

// ORB-STO-006: the values of a drive as it reports them, and none otherwise.
func TestStorageHealthNVMe(t *testing.T) {
	r, ok := decodeNVMe(healthPage(nil))
	if !ok || r.Warning || *r.Celsius != 38 || *r.LifePercent != 95 || *r.SparePercent != 100 || *r.WrittenBytes != 1024000 || *r.Starts != 7 || *r.Hours != 9 || *r.MediaErrors != 0 {
		t.Fatalf("%v %+v", ok, r)
	}
	for name, set := range map[string]map[int]byte{"a warning bit": {0: 4}, "spare below its limit": {3: 9}, "life used up": {5: 90}, "media errors": {160: 1}, "far beyond": {5: 255}} {
		if r, ok := decodeNVMe(healthPage(set)); !ok || !r.Warning {
			t.Errorf("%s: no warning", name)
		}
	}
	for name, b := range map[string][]byte{"zeros": make([]byte, 512), "short": make([]byte, 511), "ones": []byte(strings.Repeat("\xff", 512))} {
		if _, ok := decodeNVMe(b); ok {
			t.Errorf("%s: taken", name)
		}
	}
	big := map[int]byte{}
	for i := range 16 {
		big[48+i] = 0xff
	}
	if r, _ := decodeNVMe(healthPage(big)); *r.WrittenBytes != maxCounter {
		t.Errorf("written %d", *r.WrittenBytes)
	}
}

func TestStorageHealthSmart(t *testing.T) {
	good := `{"serial_number":"SECRET","smart_status":{"passed":true},"temperature":{"current":31},"power_on_time":{"hours":12},"power_cycle_count":3,` +
		`"ata_smart_attributes":{"table":[{"id":5,"raw":{"value":0}},{"id":197,"raw":{"value":0}}]}}`
	r, ok := parseSmart([]byte(good))
	if !ok || r.Warning || r.LifePercent != nil || *r.Celsius != 31 || *r.Hours != 12 || *r.MediaErrors != 0 {
		t.Fatalf("%v %+v", ok, r)
	}
	for name, s := range map[string]string{
		"failed":            strings.Replace(good, "true", "false", 1),
		"pending sectors":   strings.Replace(good, `197,"raw":{"value":0}`, `197,"raw":{"value":8}`, 1),
		"used life from 90": strings.Replace(good, `"power_cycle_count"`, `"endurance_used":{"current_percent":92},"power_cycle_count"`, 1),
	} {
		if r, ok := parseSmart([]byte(s)); !ok || !r.Warning {
			t.Errorf("%s: no warning", name)
		}
	}
	for _, s := range []string{"", "{}", `{"smart_status":{}}`, `{"smart_status":{"passed":"yes"}}`} {
		if _, ok := parseSmart([]byte(s)); ok {
			t.Errorf("%q was taken", s)
		}
	}
	// The worker asks the kinds it can, and an SD card not at all.
	f := newFakeStore(t)
	f.card()
	f.nvmes()
	f.drive("platform/usb1/1-1/host0", "sda", gb)
	f.file(smartTool, "")
	var ran []string
	f.run = func(_ context.Context, program string, args []string, _ string) ([]byte, int, error) {
		ran = append(ran, strings.Join(args, " "))
		if slices.Contains(args, "--device=sat") {
			return []byte(good), 4, nil
		}
		return []byte(`{}`), 1, nil
	}
	f.nvme = func(n string) ([]byte, error) {
		if n == "nvme1n1" {
			return nil, errors.New("refused")
		}
		return healthPage(nil), nil
	}
	h := f.health()
	if len(h) != 2 || h[0].Name != "nvme0n1" || h[1].Name != "sda" || len(ran) != 2 {
		t.Errorf("%+v, ran %v", h, ran)
	}
}

// The two packages: only what is compiled in, and only when nothing is removed.
func TestStorageOnlyAdds(t *testing.T) {
	inst := func(p string) string { return "Inst " + p + " (4.4-1 Debian:13/stable [arm64])\n" }
	for name, c := range map[string]struct {
		out  string
		want bool
	}{
		"the package":       {inst("mdadm") + "Conf mdadm (4.4-1 Debian:13/stable [arm64])\n", true},
		"with a dependency": {inst("libx") + inst("mdadm"), true},
		"another package":   {inst("nginx"), false},
		"nothing":           {"", false},
		"an upgrade":        {"Inst mdadm [4.3-1] (4.4-1 Debian:13/stable [arm64])\n", false},
		"a removal":         {inst("mdadm") + "Remv initramfs-tools [1.0] [x ]\n", false},
		"too many":          {inst("mdadm") + strings.Repeat(inst("x"), maxPlanPackages), false},
	} {
		if got := onlyAdds([]byte(c.out), "mdadm"); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if len(storageTools) != 4 {
		t.Error("another tool")
	}
}

func FuzzParseMountTable(f *testing.F) {
	f.Add([]byte("30 1 8:2 / / rw,relatime shared:1 - ext4 /dev/sda2 rw\n36 30 0:27 / /mnt/a\\040b rw - btrfs /dev/sdb rw\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, m := range parseMountTable(data) {
			isSystemPlace(m.point)
		}
	})
}

func FuzzParseProbe(f *testing.F) {
	f.Add([]byte(signed("ext4", uuidA, `a\x20b\xff`)))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, ok := parseProbe(data)
		if ok && (s.uuid != "" && !uuidPattern.MatchString(s.uuid) || len([]rune(s.label)) > 32 || len(s.fsType) > 32) {
			t.Errorf("%+v", s)
		}
	})
}

func FuzzHealth(f *testing.F) {
	f.Add(healthPage(nil))
	f.Add([]byte(`{"smart_status":{"passed":true}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, parse := range []func([]byte) (driveHealth, bool){decodeNVMe, parseSmart} {
			if r, ok := parse(data); ok && (r.LifePercent != nil && *r.LifePercent > 100 || r.Celsius != nil && *r.Celsius > 200) {
				t.Errorf("%+v", r)
			}
		}
	})
}

// FuzzReadUnit: only a text that Oarfish writes counts as its unit.
func FuzzReadUnit(f *testing.F) {
	f.Add(mountUnit{name: "daten", uuid: uuidA, fsType: "exfat", uid: 1000, gid: 1000}.text())
	dir := f.TempDir()
	h := storageHost{root: dir}
	if err := os.MkdirAll(filepath.Join(dir, unitDir), 0o755); err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if err := os.WriteFile(h.path(unitPath("daten")), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if u, ok := h.readUnit("daten"); ok && u.text() != text {
			t.Errorf("%q counts as Oarfish's", text)
		}
	})
}

// ADR 0018 A3: a new file system on the mirror, and the data check.
func TestStorageArrayFormatAndCheck(t *testing.T) {
	f := newFakeStore(t)
	f.card()
	f.nvmes()
	q := storageRequest{Drives: []storageTarget{target(f.find("nvme0n1")), target(f.find("nvme1n1"))}, Name: "daten", FS: "ext4", Level: "raid1"}
	if refusal, _ := f.both(opStorageArrayCreate, q); refusal != refusalNone {
		t.Fatal(refusal)
	}
	request := func() storageRequest {
		a := f.look(nil).Arrays[0]
		return storageRequest{Array: &storageTarget{Name: "md64", ID: a.ID}, UUID: uuidR, Allowed: []string{"md64", "nvme0n1", "nvme1n1"}, Name: "neu", FS: "btrfs", Erase: true}
	}
	for name, c := range map[string]struct {
		prep func(*storageRequest)
		want string
	}{
		"without erase": {func(q *storageRequest) { q.Erase = false }, refusalDriveNotEmpty},
		"exfat":         {func(q *storageRequest) { q.FS = "exfat" }, refusalFilesystem},
		"a bad name":    {func(q *storageRequest) { q.Name = "Neu" }, refusalVolumeName},
		"another array": {func(q *storageRequest) { q.UUID = uuidA }, refusalDriveChanged},
		"a name in use": {func(q *storageRequest) { f.dir("/mnt/belegt"); f.file("/mnt/belegt/x", ""); q.Name = "belegt" }, refusalNameTaken},
		"an open file":  {func(q *storageRequest) { f.inUse = true }, refusalVolumeInUse},
	} {
		q := request()
		c.prep(&q)
		f.calls = nil
		refusal, _ := f.change(opStorageArrayFormat, q)
		if refusal != c.want || slices.ContainsFunc(f.calls, func(s string) bool { return strings.HasPrefix(s, "wipefs") || strings.HasPrefix(s, "mkfs") }) {
			t.Errorf("%s: %s, want %s; ran %v", name, refusal, c.want, f.calls)
		}
		f.inUse = false
	}
	f.calls = nil
	refusal, made := f.change(opStorageArrayFormat, request())
	if refusal != refusalNone || made == nil || made.Name != "neu" || made.Array != uuidR || f.exists(unitPath("daten")) || !f.exists(unitPath("neu")) {
		t.Fatalf("format: %s %+v\n%s", refusal, made, strings.Join(f.calls, "\n"))
	}
	if !slices.Contains(f.calls, "wipefs --all --quiet /dev/md64") || slices.ContainsFunc(f.calls, func(s string) bool { return strings.HasPrefix(s, "mdadm") }) {
		t.Errorf("calls\n%s", strings.Join(f.calls, "\n"))
	}

	control := f.place("md64") + "/md/sync_action"
	check := func(op, now, want, after string) {
		t.Helper()
		f.file(control, now+"\n")
		if refusal, _ := f.change(op, request()); refusal != want || f.text(control) != after {
			t.Errorf("%s while %s: %s, sync_action %s; want %s, %s", op, now, refusal, f.text(control), want, after)
		}
	}
	check(opStorageArrayCheck, "idle", refusalNone, "check")
	check(opStorageArrayCheck, "check", refusalAlreadyInState, "check")
	check(opStorageArrayCheck, "resync", refusalDriveBusy, "resync")
	check(opStorageArrayCheckStop, "check", refusalNone, "idle")
	check(opStorageArrayCheckStop, "resync", refusalAlreadyInState, "resync")
	f.file(f.place("md64")+"/md/degraded", "1\n")
	check(opStorageArrayCheck, "idle", refusalArray, "idle")
	f.file(f.place("md64")+"/md/degraded", "0\n")

	// The last check: only when the kernel's last action was one and it is over.
	f.file(journalTool, "")
	f.journal = "1798200000.123456 host kernel: md: md64: data-check done.\n"
	f.file(f.place("md64")+"/md/mismatch_cnt", "128\n")
	f.file(f.place("md64")+"/md/last_sync_action", "resync\n")
	if c := f.look(nil).Arrays[0].Check; c != nil {
		t.Errorf("after a resync: %+v", c)
	}
	f.file(f.place("md64")+"/md/last_sync_action", "check\n")
	if c := f.look(nil).Arrays[0].Check; c == nil || *c != (arrayCheck{At: 1798200000, Done: true, Errors: 128}) {
		t.Errorf("done: %+v", c)
	}
	f.journal = "1798200000.1 host kernel: md: md64: check interrupted.\n"
	if c := f.look(nil).Arrays[0].Check; c == nil || c.Done {
		t.Errorf("interrupted: %+v", c)
	}
	f.journal = ""
	if c := f.look(nil).Arrays[0].Check; c != nil {
		t.Errorf("no line: %+v", c)
	}
}

// TestFaults (ADR 0018 A4): the kernel's lines about drives, oldest first, each
// with its drive; the name of the hardware and unrelated lines are left out.
func TestFaults(t *testing.T) {
	f := newFakeStore(t)
	f.card()
	f.nvmes()
	if got := f.look(nil).Faults; got != nil {
		t.Errorf("without the program: %+v", got)
	}
	f.file(journalTool, "")
	f.journal = strings.Join([]string{
		"1798222124.4 myhost kernel: EXT4-fs warning (device md127): htree_dirblock_to_tree:1051: inode #2: comm ls: error -5 reading directory block",
		"1798222100.1 myhost kernel: I/O error, dev sda1, sector 2048 op 0x0:(READ)",
		"1798222099.1 myhost kernel: I/O error, dev mmcblk0p2, sector 2048 op 0x0:(READ)",
		"1798222091.7 myhost kernel: md/raid1:md127: Disk failure on nvme1n1p1, disabling device.",
		"                           md/raid1:md127: Operation continuing on 1 devices.",
		"1798222091.6 myhost kernel: nvme nvme0: Disabling device after reset failure: -19",
		"1798222090.6 myhost kernel: nvme nvme1: controller is down; will reset: CSTS=0xffffffff\x1b[31m, PCI_STATUS=0xffff",
		"1798222000.1 myhost kernel: something else",
	}, "\n") + "\n"
	got := f.look(nil).Faults
	want := []storageFault{
		{1798222090, faultDown, "nvme1n1", "nvme nvme1: controller is down; will reset: CSTS=0xffffffff[31m, PCI_STATUS=0xffff"},
		{1798222091, faultLost, "nvme0n1", "nvme nvme0: Disabling device after reset failure: -19"},
		{1798222091, faultArray, "md127", "md/raid1:md127: Disk failure on nvme1n1p1, disabling device."},
		{1798222099, faultIO, "mmcblk0", "I/O error, dev mmcblk0p2, sector 2048 op 0x0:(READ)"},
		{1798222100, faultIO, "sda", "I/O error, dev sda1, sector 2048 op 0x0:(READ)"},
		{1798222124, faultFS, "md127", "EXT4-fs warning (device md127): htree_dirblock_to_tree:1051: inode #2: comm ls: error -5 reading directory block"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	// The look before a change asks nothing about faults.
	if got := f.look([]string{"nvme0n1"}).Faults; got != nil {
		t.Errorf("limited look: %+v", got)
	}

	// Thousands of failed accesses do not push the cause out.
	f.journal = strings.Repeat("1798222100.1 myhost kernel: I/O error, dev sda, sector 1 op 0x0:(READ)\n", faultLines-1) + "1798222091.6 myhost kernel: nvme nvme0: Disabling device after reset failure: -19\n"
	f.calls = nil
	got = f.look(nil).Faults
	if len(got) != maxFaults || got[0].Kind != faultLost {
		t.Errorf("many: %d, first %+v", len(got), got[0])
	}
	if n := strings.Count(strings.Join(f.calls, "\n"), "--grep=nvme"); n != 2 {
		t.Errorf("%d questions to the journal", n)
	}
}
