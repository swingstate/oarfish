//go:build !linux

package main

import (
	"errors"
	"net/netip"
)

func dialShare(netip.Addr, uint16) error { return errors.New("linux only") }
