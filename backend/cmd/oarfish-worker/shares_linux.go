package main

import (
	"net/netip"
	"syscall"
)

// dialShare tries the port of a server: connected or not within 3 seconds.
func dialShare(a netip.Addr, port uint16) error {
	family := syscall.AF_INET
	var to syscall.Sockaddr
	if a.Is4() {
		to = &syscall.SockaddrInet4{Port: int(port), Addr: a.As4()}
	} else {
		family, to = syscall.AF_INET6, &syscall.SockaddrInet6{Port: int(port), Addr: a.As16()}
	}
	fd, err := syscall.Socket(family, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	// On Linux the send timeout bounds connect too.
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_SNDTIMEO, &syscall.Timeval{Sec: 3}); err != nil {
		return err
	}
	return syscall.Connect(fd, to)
}
