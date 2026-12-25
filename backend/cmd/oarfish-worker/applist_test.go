package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/applist"
	"github.com/swingstate/oarfish/backend/internal/relverify"
)

// Signatures and numbers are tested in internal/appstore; this is the reading
// of the downloaded files and the templates without a stored list.
func TestAppListAcceptReadsWithoutFollowing(t *testing.T) {
	down, store := t.TempDir(), t.TempDir()
	h := appListHost{downloads: down, store: store, keys: func() *relverify.KeyList { return nil }}
	if got := h.accept(); got != refusalAppListMissing {
		t.Fatalf("nothing downloaded: %s", got)
	}
	elsewhere := filepath.Join(t.TempDir(), "apps.json")
	for name, b := range map[string][]byte{elsewhere: applist.FloorBytes(), filepath.Join(down, "apps.json.sig"): []byte("x")} {
		if err := os.WriteFile(name, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(down, "apps.json")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	if got := h.accept(); got != refusalAppListMissing {
		t.Fatalf("a link: %s", got)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	newer := []byte(`{"schema_version":1,"list_number":9999,"apps":[]}`)
	if err := os.WriteFile(link, newer, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.accept(); got != refusalAppListInvalid && got != refusalAppListSignature {
		t.Fatalf("an unsigned list: %s", got)
	}
}

func TestAppTemplatesWithoutStoredList(t *testing.T) {
	h := appListHost{store: filepath.Join(t.TempDir(), "absent"), keys: func() *relverify.KeyList { return nil }}
	got := h.templates()
	if len(got) != len(templatesOf(floorList())) {
		t.Fatalf("%d templates", len(got))
	}
	for id, tpl := range got {
		if tpl.blocked {
			t.Errorf("%s is blocked", id)
		}
	}
}
