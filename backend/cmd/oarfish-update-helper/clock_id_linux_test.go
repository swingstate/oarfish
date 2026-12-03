package main

import "testing"

// The value is compared with /proc/uptime in clock_linux_test.go. A machine that
// never slept reads the same as CLOCK_MONOTONIC there, so the number of
// <linux/time.h> is checked as well.
func TestClockIDIsClockBoottime(t *testing.T) {
	if clockBoottime != 7 {
		t.Fatalf("clock id %d, want CLOCK_BOOTTIME (7)", clockBoottime)
	}
}
