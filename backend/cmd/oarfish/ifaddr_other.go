//go:build !linux

package main

import "net/netip"

// interfaceIPv4 is Linux only.
func interfaceIPv4(string) (netip.Addr, bool) { return netip.Addr{}, false }
