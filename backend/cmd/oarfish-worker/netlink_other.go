//go:build !linux

package main

import "net/netip"

// The device runs Linux; elsewhere the program only builds for its tests, and
// the addresses and rules are unknown.
func systemAddresses() ([]netip.Addr, bool) { return nil, false }

func systemRules() ([]uint32, bool) { return nil, false }
