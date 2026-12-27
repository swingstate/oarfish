package brokerclient

import (
	"context"
	"slices"
)

// WifiNetwork is a wireless interface and the name of the network it is
// connected to (ORB-NET-002).
type WifiNetwork struct {
	Interface string `json:"interface"`
	SSID      string `json:"ssid"`
}

func (w WifiNetwork) valid() bool {
	return w.Interface != "" && shown(w.Interface, 15) && w.SSID != "" && shown(w.SSID, 32)
}

var wifiCodeSet = setOf([]Code{CodeSuccess, CodeBadRequest, CodeBusy, CodeRateLimited, CodeInternal,
	"timeout", "ended_without_result", "result_invalid", "job_failed"})

// Wifi reads the names of the connected networks. A broker that does not know
// the operation answers bad_request.
func (c *Client) Wifi(ctx context.Context, cid string) ([]WifiNetwork, Code) {
	if !validCorrelationID(cid) {
		return nil, CodeBadRequest
	}
	b, ok := line(head{protocolVersion, "network.wifi", cid})
	if !ok {
		return nil, CodeInternal
	}
	raw, code := c.exchange(ctx, StorageDeadline, b)
	if code != "" {
		return nil, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", "wifi"})
	if !ok || string(m["v"]) != "1" {
		return nil, CodeInternal
	}
	code, ok = codeIn(m, wifiCodeSet)
	if !ok || (m["wifi"] != nil) != (code == CodeSuccess) {
		return nil, CodeInternal
	}
	if code != CodeSuccess {
		return nil, code
	}
	var out []WifiNetwork
	if !decodeStrict(m["wifi"], &out) || out == nil || len(out) > 8 || slices.ContainsFunc(out, func(w WifiNetwork) bool { return !w.valid() }) {
		return nil, CodeInternal
	}
	return out, CodeSuccess
}
