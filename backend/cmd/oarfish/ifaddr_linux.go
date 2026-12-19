//go:build linux

package main

import (
	"net/netip"
	"syscall"
	"unsafe"
)

// interfaceIPv4 asks the kernel for the IPv4 address of one interface with the
// ioctl SIOCGIFADDR. It needs no netlink socket, which the service's unit does
// not allow.
func interfaceIPv4(name string) (netip.Addr, bool) {
	// struct ifreq: the name of 16 bytes, then a union of which the address
	// (struct sockaddr_in: family, port, address) is one member.
	var req struct {
		name   [16]byte
		family uint16
		port   uint16
		addr   [4]byte
		_      [16]byte
	}
	if len(name) == 0 || len(name) >= len(req.name) {
		return netip.Addr{}, false
	}
	copy(req.name[:], name)
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return netip.Addr{}, false
	}
	defer syscall.Close(fd)
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.SIOCGIFADDR, uintptr(unsafe.Pointer(&req))); errno != 0 || req.family != syscall.AF_INET {
		return netip.Addr{}, false
	}
	return netip.AddrFrom4(req.addr), true
}
