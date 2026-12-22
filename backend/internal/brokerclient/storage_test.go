package brokerclient

import (
	"strings"
	"testing"
)

var (
	storageA = strings.Repeat("a", 32)
	storageB = strings.Repeat("b", 32)
)

func TestStorageRequestShapes(t *testing.T) {
	grant := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		q    StorageRequest
		want string // the members after the four common ones, sorted; "" is refused
	}{
		"mount":        {StorageRequest{Action: StorageMount, ID: storageA, Name: "daten"}, `"id":"` + storageA + `","name":"daten"`},
		"unmount":      {StorageRequest{Action: StorageUnmount, ID: storageA}, `"id":"` + storageA + `"`},
		"format":       {StorageRequest{Action: StorageFormat, Drives: []string{storageA}, Name: "daten", FS: "ext4", Erase: true}, `"drives":["` + storageA + `"],"erase":true,"fs":"ext4"`},
		"mirror":       {StorageRequest{Action: StorageArrayCreate, Drives: []string{storageA, storageB}, Name: "daten", FS: "ext4", Level: "raid1"}, `"level":"raid1"`},
		"add":          {StorageRequest{Action: StorageArrayAdd, ID: storageA, Drives: []string{storageB}}, `"drives":["` + storageB + `"],"erase":false`},
		"dissolve":     {StorageRequest{Action: StorageArrayRemove, ID: storageA}, `"op":"storage.array_remove"`},
		"tool":         {StorageRequest{Action: StorageToolInstall, Tool: "smart"}, `"tool":"smart"`},
		"a path":       {StorageRequest{Action: StorageFormat, Drives: []string{"/dev/sda"}, Name: "daten", FS: "ext4"}, ""},
		"one member":   {StorageRequest{Action: StorageArrayCreate, Drives: []string{storageA}, Name: "daten", FS: "ext4", Level: "raid1"}, ""},
		"RAID 0":       {StorageRequest{Action: StorageArrayCreate, Drives: []string{storageA, storageB}, Name: "daten", FS: "ext4", Level: "raid0"}, ""},
		"FAT":          {StorageRequest{Action: StorageFormat, Drives: []string{storageA}, Name: "daten", FS: "vfat"}, ""},
		"another tool": {StorageRequest{Action: StorageToolInstall, Tool: "nginx"}, ""},
		"no action":    {StorageRequest{Action: "drives"}, ""},
	} {
		b, ok := storageRequest(c.q, grant, filesCID)
		if ok != (c.want != "") || !strings.Contains(string(b), c.want) {
			t.Errorf("%s: %v %s", name, ok, b)
		}
	}
	if _, ok := storageRequest(StorageRequest{Action: StorageUnmount, ID: storageA}, "", filesCID); ok {
		t.Error("sent without a grant")
	}
}

const goodStorage = `{"drives":[{"id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","name":"nvme0n1","kind":"nvme","model":"Test Drive","size":5,"removable":false,"link":"","state":"empty","reason":"","content":[],"array":"","volumes":[]}],` +
	`"more":0,"arrays":[],"formats":["ext4"],"raid":"ready","smart":"ready","owner":true}`

func TestDecodeStorage(t *testing.T) {
	if l, ok := decodeStorageList([]byte(goodStorage)); !ok || l.Drives[0].Name != "nvme0n1" {
		t.Fatalf("%v %+v", ok, l)
	}
	for name, s := range map[string]string{
		"another name":    strings.Replace(goodStorage, "nvme0n1", "../sda", 1),
		"a control sign":  strings.Replace(goodStorage, "Test Drive", `Test\u0007`, 1),
		"a UUID":          strings.Replace(goodStorage, `"more":0`, `"more":0,"uuid":"x"`, 1),
		"another format":  strings.Replace(goodStorage, `["ext4"]`, `["ntfs"]`, 1),
		"no drives":       strings.Replace(goodStorage, `"drives"`, `"arrays"`, 1),
		"something after": goodStorage + "{}",
	} {
		if _, ok := decodeStorageList([]byte(s)); ok {
			t.Errorf("%s was taken", name)
		}
	}
	if h, ok := decodeStorageHealth([]byte(`[{"name":"nvme0n1","warning":false,"life_percent":95}]`)); !ok || *h[0].LifePercent != 95 || h[0].Hours != nil {
		t.Errorf("%v %+v", ok, h)
	}
	for _, s := range []string{`null`, `[{"name":"x y"}]`, `[{"name":"sda","life_percent":101}]`, `[{"name":"sda","serial":"x"}]`} {
		if _, ok := decodeStorageHealth([]byte(s)); ok {
			t.Errorf("%s was taken", s)
		}
	}
	o, ok := decodeOperation([]byte(`{"name":"storage.format","done":false,"phase":"formatting","step":2,"steps":2}`))
	if !ok || o.Phase != "formatting" {
		t.Errorf("operation %v %+v", ok, o)
	}
	if _, ok := decodeOperation([]byte(`{"name":"storage.format","done":true,"phase":"","step":2,"steps":2,"result":"volume_in_use"}`)); !ok {
		t.Error("the end of an operation was refused")
	}
}

func FuzzDecodeStorage(f *testing.F) {
	f.Add([]byte(goodStorage))
	f.Fuzz(func(t *testing.T, data []byte) {
		if l, ok := decodeStorageList(data); ok && len(l.Drives) > 16 {
			t.Error("too many drives")
		}
		decodeStorageHealth(data)
	})
}
