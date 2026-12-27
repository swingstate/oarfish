package main

import (
	"strings"
	"testing"
)

func TestWifiResultRules(t *testing.T) {
	result := func(member string) []byte {
		return []byte(`{"v":1,"correlation_id":"` + testCID + `","op":"network.wifi","class":"netread","code":"success","catalogue_version":35,"worker_version":"worker-34","refusal":"none"` + member + "}\n")
	}
	got, err := decodeResult(result(`,"wifi":[{"interface":"wlan0","ssid":"Home"}]`), testCID, opNetworkWifi, classNetRead)
	if err != nil || got.Wifi == nil || len(*got.Wifi) != 1 || (*got.Wifi)[0] != (wifiNetwork{"wlan0", "Home"}) {
		t.Fatalf("got %+v %v", got.Wifi, err)
	}
	if _, err := decodeResult(result(`,"wifi":[]`), testCID, opNetworkWifi, classNetRead); err != nil {
		t.Errorf("an empty list was refused: %v", err)
	}
	for _, bad := range []string{"", `,"wifi":null`, `,"wifi":[{"interface":"wlan0","ssid":""}]`,
		`,"wifi":[{"interface":"wlan0","ssid":"a\nb"}]`, `,"wifi":[{"interface":"wlan0","ssid":"` + strings.Repeat("a", 33) + `"}]`} {
		if _, err := decodeResult(result(bad), testCID, opNetworkWifi, classNetRead); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
