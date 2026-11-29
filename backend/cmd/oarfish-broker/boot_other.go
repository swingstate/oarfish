//go:build !linux

package main

import (
	"errors"
	"time"
)

// The broker is a Linux program. Other systems only compile it so that vet and
// the tests run on a development machine; the tests inject the clock.
func bootTime() (time.Duration, error) {
	return 0, errors.New("CLOCK_BOOTTIME is only available on Linux")
}
