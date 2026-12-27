package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppFolders(t *testing.T) {
	root := t.TempDir()
	h := packageHost{root: root}
	for _, d := range []string{"/srv", "/mnt/daten", "/proc/self"} {
		if err := os.MkdirAll(root+d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	table := "30 22 259:1 / /mnt/daten rw - ext4 /dev/nvme0n1 rw\n31 22 8:1 / /mnt/stick rw - exfat /dev/sda1 rw\n"
	if err := os.WriteFile(root+"/proc/self/mountinfo", []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	uid, gid := os.Geteuid(), os.Getegid()
	for _, place := range []string{"", "daten"} {
		got, refusal := h.appFolders(place, "syncthing", []string{"config", "sync"}, uid, gid)
		want := map[string]string{"": "/srv", "daten": "/mnt/daten"}[place] + "/oarfish-apps/syncthing"
		if refusal != refusalNone || got != want {
			t.Fatalf("%q: %q %q", place, got, refusal)
		}
		if _, err := os.Stat(root + want + "/sync"); err != nil {
			t.Fatal(err)
		}
		// Once more: what is there is taken.
		if _, refusal := h.appFolders(place, "syncthing", []string{"config", "sync"}, uid, gid); refusal != refusalNone {
			t.Fatal("again:", refusal)
		}
	}
	// Whether a place works is asked before a download, and leaves nothing.
	for _, place := range []string{"", "daten"} {
		if !h.placeUsable(place, uid, gid) {
			t.Errorf("%q is not usable", place)
		}
	}
	if _, err := os.Stat(root + "/mnt/daten/oarfish-apps/" + probeFolder); !os.IsNotExist(err) {
		t.Error("the check left its folder:", err)
	}
	for _, place := range []string{"fehlt", "stick", "../srv"} {
		if h.placeUsable(place, uid, gid) {
			t.Errorf("%q is usable", place)
		}
	}
	// A drive that is not mounted, one without owners, another name's form.
	for _, place := range []string{"fehlt", "stick", "../srv"} {
		if _, refusal := h.appFolders(place, "syncthing", nil, uid, gid); refusal != refusalFolder {
			t.Errorf("%q was accepted", place)
		}
	}
	// A link in the place of a folder is not followed.
	away := t.TempDir()
	if err := os.Symlink(away, filepath.Join(root, "mnt/daten/oarfish-apps/other")); err != nil {
		t.Fatal(err)
	}
	if _, refusal := h.appFolders("daten", "other", []string{"data"}, uid, gid); refusal != refusalFolder {
		t.Error("a link was followed")
	}
	if names, _ := os.ReadDir(away); len(names) != 0 {
		t.Error("something was made behind the link")
	}
	// A folder of another account is not taken.
	if _, refusal := h.appFolders("daten", "syncthing", nil, uid+1, gid); refusal != refusalFolder {
		t.Error("another owner was accepted")
	}
}
