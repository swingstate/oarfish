package main

import (
	"os"
	"path/filepath"
	"testing"
)

// monitorTree is a fake root with the history of the service and two mounted
// drives.
func monitorTree(t *testing.T) (monitorStore, string) {
	t.Helper()
	root := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"proc/self", "src", "mnt/daten", "mnt/backup", "mnt/plain"} {
		must(os.MkdirAll(filepath.Join(root, d), 0o755))
	}
	must(os.WriteFile(filepath.Join(root, "proc/self/mountinfo"), []byte(
		"30 1 8:1 / /mnt/daten rw,relatime shared:1 - ext4 /dev/sda1 rw\n"+
			"31 1 8:2 / /mnt/backup rw,relatime shared:2 - ext4 /dev/sdb1 rw\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, "src/h.json"), []byte(`{"schema":1,"days":{"2027-01-01":{"temp":51}}}`), 0o644))
	return monitorStore{h: packageHost{root: root}, source: "/src/h.json"}, root
}

func TestMonitorHistoryOnADrive(t *testing.T) {
	s, root := monitorTree(t)
	work := monitorWork{Drive: "daten", Folder: "oarfish-monitoring"}
	file := filepath.Join(root, "mnt/daten/oarfish-monitoring", monitorFile)
	if got := s.run(opMonitorPlaceSet, work); got != refusalNone {
		t.Fatal(got)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != `{"schema":1,"days":{"2027-01-01":{"temp":51}}}`+"\n" {
		t.Fatalf("%q %v", data, err)
	}
	// Another place: the file and the empty folder before go.
	next := monitorWork{Drive: "backup", Folder: "verlauf", OldDrive: "daten", OldFolder: "oarfish-monitoring"}
	if got := s.run(opMonitorPlaceSet, next); got != refusalNone {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Errorf("the old folder stayed: %v", err)
	}
	// The history was switched off: the copy goes too.
	if err := os.Remove(filepath.Join(root, "src/h.json")); err != nil {
		t.Fatal(err)
	}
	if got := s.run(opMonitorHistoryStore, monitorWork{Drive: "backup", Folder: "verlauf"}); got != refusalNone {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(root, "mnt/backup/verlauf", monitorFile)); !os.IsNotExist(err) {
		t.Errorf("the copy stayed: %v", err)
	}
}

func TestMonitorRefusesWhatIsNotItsOwn(t *testing.T) {
	s, root := monitorTree(t)
	// No mounted drive, no write: it would fill the system drive.
	if got := s.run(opMonitorPlaceSet, monitorWork{Drive: "plain", Folder: "x"}); got != refusalPlaceUnusable {
		t.Errorf("not mounted: %s", got)
	}
	if err := os.Symlink(root+"/src", filepath.Join(root, "mnt/daten/link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "mnt/daten/open"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "mnt/daten/open"), 0o777); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"link", "open"} {
		if got := s.run(opMonitorPlaceSet, monitorWork{Drive: "daten", Folder: folder}); got != refusalPlaceTaken {
			t.Errorf("%s: %s", folder, got)
		}
	}
	// What is not the history is not copied.
	if err := os.WriteFile(filepath.Join(root, "src/h.json"), []byte(`{"secret":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := s.run(opMonitorPlaceSet, monitorWork{Drive: "daten", Folder: "x"}); got != refusalPlaceUnusable {
		t.Errorf("foreign content: %s", got)
	}
	for _, w := range []monitorWork{{}, {Drive: "daten"}, {Drive: "daten", Folder: "../x"}, {Drive: "a/b", Folder: "x"}} {
		if w.valid(opMonitorPlaceSet) {
			t.Errorf("%+v taken", w)
		}
	}
}
