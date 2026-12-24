package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A broker of a replaced component set ends without waiting for the idle time,
// but not while an operation runs.
func TestSuperseded(t *testing.T) {
	link := filepath.Join(t.TempDir(), "active")
	if err := os.Symlink("1.0.0", link); err != nil {
		t.Fatal(err)
	}
	o, _, _ := testOptions(t, &fakeSys{})
	o.activeLink = link
	b := newBroker(o, 1, &journal{w: o.journal})
	s := newServer(o, 1, false, b)
	s.touch()
	if s.superseded() || s.mayExit() {
		t.Fatal("ends although nothing changed")
	}
	os.Remove(link)
	if s.superseded() {
		t.Fatal("a missing link ended it")
	}
	if err := os.Symlink("2.0.0", link); err != nil {
		t.Fatal(err)
	}
	b.begin()
	if s.mayExit() {
		t.Fatal("ends while an operation runs")
	}
	b.end()
	b.takeRateSlot()
	if !s.mayExit() {
		t.Fatal("stays although its set was replaced")
	}
}
