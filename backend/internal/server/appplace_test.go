package server

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppPlace(t *testing.T) {
	dir := t.TempDir()
	p := NewAppPlace(dir)
	if _, chosen := p.AppPlace(); chosen {
		t.Fatal("chosen before a choice")
	}
	for _, place := range []string{"daten", ""} {
		if err := p.SetAppPlace(place); err != nil {
			t.Fatal(err)
		}
		if got, chosen := p.AppPlace(); !chosen || got != place {
			t.Fatal(got, chosen)
		}
	}
	if p.SetAppPlace("../x") == nil {
		t.Fatal("a path was saved")
	}
	// Anything else in the file is no choice.
	if err := os.WriteFile(filepath.Join(dir, appPlaceFile), []byte("volume ../x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, chosen := p.AppPlace(); chosen {
		t.Fatal("a path was read")
	}
}

func TestAppLimits(t *testing.T) {
	p := NewAppPlace(t.TempDir())
	if l, f := p.AppLimits(); l != 5 || f != 2 {
		t.Fatalf("defaults %d %d", l, f)
	}
	if err := p.SetAppLimits(50, 10); err != nil {
		t.Fatal(err)
	}
	if l, f := p.AppLimits(); l != 50 || f != 10 {
		t.Errorf("%d %d", l, f)
	}
	if p.SetAppLimits(7, 2) == nil {
		t.Error("an open value was accepted")
	}
}
