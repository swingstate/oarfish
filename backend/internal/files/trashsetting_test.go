package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheTrashSettingIsKeptAndDefaultsToKeeping(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "files.json")
	s := NewTrashSetting(path)
	if s.Percent() != DefaultTrashPercent {
		t.Fatal("no file is the default")
	}
	if err := s.Set(0); err != nil || NewTrashSetting(path).Percent() != 0 {
		t.Fatalf("0 is kept: %v", err)
	}
	if s.Set(21) == nil || s.Percent() != 0 {
		t.Fatal("out of range was kept")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil || s.Percent() != DefaultTrashPercent {
		t.Fatal("a broken file is the default")
	}
}
