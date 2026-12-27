package main

import (
	"encoding/binary"
	"testing"
)

func nlAttr(kind uint16, value []byte) []byte {
	n := 4 + len(value)
	b := binary.NativeEndian.AppendUint16(nil, uint16(n))
	b = binary.NativeEndian.AppendUint16(b, kind)
	b = append(b, value...)
	return append(b, make([]byte, (4-n%4)%4)...)
}

func TestWifiOfReadsNameAndNetwork(t *testing.T) {
	msg := func(ssid string) []byte {
		b := []byte{7, 1, 0, 0}
		b = append(b, nlAttr(nl80211AttrIfname, []byte("wlan0\x00"))...)
		return append(b, nlAttr(nl80211AttrSSID, []byte(ssid))...)
	}
	w, ok := wifiOf(msg("Heimnetz ü"))
	if !ok || w != (wifiNetwork{Interface: "wlan0", SSID: "Heimnetz ü"}) {
		t.Fatalf("got %+v %v", w, ok)
	}
	for _, bad := range []string{"", "a\x00b", "\xff\xfe", "line\nbreak", "123456789012345678901234567890123"} {
		if _, ok := wifiOf(msg(bad)); ok {
			t.Errorf("%q was taken", bad)
		}
	}
	for _, short := range [][]byte{nil, {1}, {7, 1, 0, 0, 200, 0, 4, 0}} {
		if _, ok := wifiOf(short); ok {
			t.Errorf("%v was taken", short)
		}
	}
}
