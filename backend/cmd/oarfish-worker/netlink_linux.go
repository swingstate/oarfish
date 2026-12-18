package main

// The addresses and the policy rules, read from the kernel.

import (
	"encoding/binary"
	"net/netip"
	"syscall"
)

const (
	ruleHeaderBytes = 12 // struct fib_rule_hdr
	rulePriority    = 6  // FRA_PRIORITY
)

// systemAddresses answers the addresses of all interfaces, of both families.
func systemAddresses() ([]netip.Addr, bool) {
	data, err := syscall.NetlinkRIB(syscall.RTM_GETADDR, syscall.AF_UNSPEC)
	if err != nil {
		return nil, false
	}
	messages, err := syscall.ParseNetlinkMessage(data)
	if err != nil {
		return nil, false
	}
	var out []netip.Addr
	for _, m := range messages {
		if m.Header.Type != syscall.RTM_NEWADDR {
			continue
		}
		attrs, err := syscall.ParseNetlinkRouteAttr(&m)
		if err != nil {
			return nil, false
		}
		for _, a := range attrs {
			if a.Attr.Type != syscall.IFA_ADDRESS && a.Attr.Type != syscall.IFA_LOCAL {
				continue
			}
			if ip, ok := netip.AddrFromSlice(a.Value); ok {
				out = append(out, ip.Unmap())
			}
		}
	}
	return out, true
}

// systemRules answers the priorities of all policy rules of both families.
func systemRules() ([]uint32, bool) {
	data, err := syscall.NetlinkRIB(syscall.RTM_GETRULE, syscall.AF_UNSPEC)
	if err != nil {
		return nil, false
	}
	messages, err := syscall.ParseNetlinkMessage(data)
	if err != nil {
		return nil, false
	}
	var out []uint32
	for _, m := range messages {
		if m.Header.Type != syscall.RTM_NEWRULE {
			continue
		}
		if p, ok := priorityOf(m.Data); ok {
			out = append(out, p)
		}
	}
	return out, true
}

// priorityOf reads the attribute FRA_PRIORITY of one rule message; a rule
// without it has the priority 0.
func priorityOf(data []byte) (uint32, bool) {
	if len(data) < ruleHeaderBytes {
		return 0, false
	}
	for rest := data[ruleHeaderBytes:]; len(rest) >= syscall.SizeofRtAttr; {
		length := int(binary.NativeEndian.Uint16(rest))
		kind := binary.NativeEndian.Uint16(rest[2:])
		if length < syscall.SizeofRtAttr || length > len(rest) {
			return 0, false
		}
		if kind == rulePriority && length == syscall.SizeofRtAttr+4 {
			return binary.NativeEndian.Uint32(rest[syscall.SizeofRtAttr:]), true
		}
		rest = rest[min((length+3)&^3, len(rest)):]
	}
	return 0, true
}
