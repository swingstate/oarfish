package main

import (
	"encoding/binary"
	"syscall"
)

// genlExchange sends one request and collects the payloads of the answers: one
// for a plain request, all of them up to the end mark for a dump.
func genlExchange(fd int, request []byte, dump bool) [][]byte {
	if syscall.Sendto(fd, request, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}) != nil {
		return nil
	}
	var out [][]byte
	buf := make([]byte, 16<<10)
	for range 32 {
		n, _, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil {
			return nil
		}
		messages, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return nil
		}
		for _, m := range messages {
			switch m.Header.Type {
			case syscall.NLMSG_DONE:
				return out
			case syscall.NLMSG_ERROR:
				return nil
			}
			out = append(out, append([]byte(nil), m.Data...))
		}
		if !dump {
			return out
		}
	}
	return nil
}

// nl80211Interfaces answers the messages of all wireless interfaces.
func nl80211Interfaces() [][]byte {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_GENERIC)
	if err != nil {
		return nil
	}
	defer syscall.Close(fd)
	if syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 5}) != nil {
		return nil
	}
	family := genlExchange(fd, genlRequest(genlIDCtrl, syscall.NLM_F_REQUEST, ctrlCmdGetFamily, ctrlAttrFamilyName, []byte("nl80211\x00")), false)
	if len(family) != 1 || len(family[0]) < genlHeaderBytes {
		return nil
	}
	id := attributes(family[0][genlHeaderBytes:])[ctrlAttrFamilyID]
	if len(id) != 2 {
		return nil
	}
	return genlExchange(fd, genlRequest(binary.NativeEndian.Uint16(id), syscall.NLM_F_REQUEST|syscall.NLM_F_DUMP, nl80211CmdGetInterface, 0, nil), true)
}
