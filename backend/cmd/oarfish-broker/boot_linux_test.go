package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The grants and the 180 s rule count in CLOCK_BOOTTIME (ADR 0014 S3, S8).
// Every other test replaces the clock; this one reads the production one.
// /proc/uptime is the kernel's CLOCK_BOOTTIME. golang.org/x/sys/unix is not
// imported: the architecture rule allows argon2 only from golang.org/x.
func TestProductionClockIsClockBoottime(t *testing.T) {
	// A machine that never slept reads the same as CLOCK_MONOTONIC, so the
	// number of <linux/time.h> is checked besides the value.
	if clockBoottime != 7 {
		t.Fatalf("clock id %d, want CLOCK_BOOTTIME (7)", clockBoottime)
	}
	got, err := productionOptions().boot()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		t.Skip("no /proc/uptime")
	}
	up, err := strconv.ParseFloat(strings.Fields(string(raw))[0], 64)
	if err != nil {
		t.Fatal(err)
	}
	if d := got - time.Duration(up*float64(time.Second)); d < -2*time.Second || d > 2*time.Second {
		t.Fatalf("the production clock is %v from /proc/uptime", d)
	}
}
