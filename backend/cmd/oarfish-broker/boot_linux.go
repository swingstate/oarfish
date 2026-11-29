//go:build linux

package main

import (
	"syscall"
	"time"
	"unsafe"
)

// clockBoottime is CLOCK_BOOTTIME of <linux/time.h>; package syscall does not
// export it.
const clockBoottime = 7

// bootTime is the time since boot, including time spent suspended, from
// clock_gettime(2) through the standard library. Grants and the 180 s rule
// count in this clock, not in the wall clock, which may be wrong until it is
// set (ADR 0014 S3, S8).
func bootTime() (time.Duration, error) {
	var ts syscall.Timespec
	_, _, errno := syscall.Syscall(syscall.SYS_CLOCK_GETTIME, clockBoottime, uintptr(unsafe.Pointer(&ts)), 0)
	if errno != 0 {
		return 0, errno
	}
	return time.Duration(ts.Sec)*time.Second + time.Duration(ts.Nsec), nil
}
