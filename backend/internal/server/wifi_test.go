package server

import (
	"context"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

type fakeWifi struct {
	code  brokerclient.Code
	calls int
}

func (f *fakeWifi) Wifi(context.Context, string) ([]brokerclient.WifiNetwork, brokerclient.Code) {
	f.calls++
	if f.code != brokerclient.CodeSuccess {
		return nil, f.code
	}
	return []brokerclient.WifiNetwork{{Interface: "wlan0", SSID: "Home"}}, f.code
}

func TestWifiCacheKeepsAnAnswerAndFailsSoft(t *testing.T) {
	f := &fakeWifi{code: brokerclient.CodeBusy}
	now := time.Unix(1000, 0)
	c := &wifiCache{reader: f, newID: func() string { return "0123456789abcdef" }, now: func() time.Time { return now }}
	if got := c.read(context.Background()); got == nil || len(got) != 0 {
		t.Fatalf("a failed read gave %v", got)
	}
	f.code = brokerclient.CodeSuccess
	for range 2 {
		if got := c.read(context.Background()); len(got) != 1 || got[0].SSID != "Home" {
			t.Fatalf("got %v", got)
		}
	}
	now = now.Add(wifiKept)
	c.read(context.Background())
	if f.calls != 3 {
		t.Errorf("%d reads, want 3", f.calls)
	}
}
