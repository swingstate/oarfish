package main

// network.wifi (ORB-NET-002): the name of the network each wireless interface
// is connected to, from nl80211. Two read requests to the kernel, no program,
// no write, and no hardware address in the answer.

import (
	"encoding/binary"
	"unicode"
	"unicode/utf8"
)

const (
	opNetworkWifi = "network.wifi"
	maxWifi       = 8

	genlHeaderBytes = 4 // struct genlmsghdr

	genlIDCtrl         = 16
	ctrlCmdGetFamily   = 3
	ctrlAttrFamilyID   = 1
	ctrlAttrFamilyName = 2

	nl80211CmdGetInterface = 5
	nl80211AttrIfname      = 4
	nl80211AttrSSID        = 52

	attrTypeMask = 0x3fff
)

type wifiNetwork struct {
	Interface string `json:"interface"`
	SSID      string `json:"ssid"`
}

// wifiNetworks answers the list, empty when there is no wireless device, no
// connection or no answer. Only tests replace it.
var wifiNetworks = func() []wifiNetwork {
	out := []wifiNetwork{}
	for _, payload := range nl80211Interfaces() {
		if w, ok := wifiOf(payload); ok && len(out) < maxWifi {
			out = append(out, w)
		}
	}
	return out
}

// attributes splits netlink attributes; a broken one ends the list.
func attributes(data []byte) map[uint16][]byte {
	out := map[uint16][]byte{}
	for len(data) >= 4 {
		length := int(binary.NativeEndian.Uint16(data))
		if length < 4 || length > len(data) {
			break
		}
		out[binary.NativeEndian.Uint16(data[2:])&attrTypeMask] = data[4:length]
		data = data[min((length+3)&^3, len(data)):]
	}
	return out
}

// wifiOf reads one interface message (generic netlink header and attributes).
// A name of a network is up to 32 bytes of anything; one that is not readable
// text is left out.
func wifiOf(payload []byte) (wifiNetwork, bool) {
	if len(payload) < genlHeaderBytes {
		return wifiNetwork{}, false
	}
	a := attributes(payload[genlHeaderBytes:])
	name := a[nl80211AttrIfname]
	if n := len(name); n > 0 && name[n-1] == 0 {
		name = name[:n-1]
	}
	w := wifiNetwork{Interface: string(name), SSID: string(a[nl80211AttrSSID])}
	return w, readable(w.Interface, 15) && readable(w.SSID, 32)
}

func readable(s string, most int) bool {
	if s == "" || len(s) > most || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// genlRequest is one request: netlink header, generic netlink header, at most
// one attribute.
func genlRequest(family uint16, flags uint16, cmd byte, attr uint16, value []byte) []byte {
	b := make([]byte, 16+genlHeaderBytes)
	binary.NativeEndian.PutUint16(b[4:], family)
	binary.NativeEndian.PutUint16(b[6:], flags)
	binary.NativeEndian.PutUint32(b[8:], 1) // sequence
	b[16], b[17] = cmd, 1
	if value != nil {
		n := 4 + len(value)
		b = binary.NativeEndian.AppendUint16(b, uint16(n))
		b = binary.NativeEndian.AppendUint16(b, attr)
		b = append(b, value...)
		b = append(b, make([]byte, (4-n%4)%4)...)
	}
	binary.NativeEndian.PutUint32(b, uint32(len(b)))
	return b
}
