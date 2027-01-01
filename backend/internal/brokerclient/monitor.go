package brokerclient

import "context"

// The history of the plugin monitor on a drive (ADR 0031 M13).
const (
	opMonitorPlaceSet     = "monitor.place_set"
	opMonitorHistoryStore = "monitor.history_store"

	CodePlaceUnusable Code = "place_unusable"
	CodePlaceTaken    Code = "place_taken"
)

var monitorCodeSet = map[Code]bool{CodeSuccess: true, CodeAdminRequired: true, CodePluginInactive: true, CodeCapabilityNotGranted: true, CodePluginsDisabled: true,
	CodeBusy: true, CodeRateLimited: true, CodeBadRequest: true, CodeInternal: true, CodeResultInvalid: true, CodeTimeout: true, CodePlaceUnusable: true, CodePlaceTaken: true}

// MonitorPlaceSet chooses where the history is kept; drive and folder "" are
// the system drive.
func (c *Client) MonitorPlaceSet(ctx context.Context, drive, folder, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) {
		return CodeInternal
	}
	return c.monitorExchange(ctx, struct {
		head
		Grant  string `json:"grant"`
		Drive  string `json:"drive"`
		Folder string `json:"folder"`
	}{head{protocolVersion, opMonitorPlaceSet, cid}, grant, drive, folder})
}

// MonitorStore has the history copied to the chosen drive.
func (c *Client) MonitorStore(ctx context.Context, cid string) Code {
	if !validCorrelationID(cid) {
		return CodeInternal
	}
	return c.monitorExchange(ctx, head{protocolVersion, opMonitorHistoryStore, cid})
}

func (c *Client) monitorExchange(ctx context.Context, body any) Code {
	b, ok := line(body)
	if !ok {
		return CodeInternal
	}
	raw, code := c.exchange(ctx, PluginDeadline, b)
	if code != "" {
		return code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return CodeInternal
	}
	got, ok := codeIn(m, monitorCodeSet)
	if !ok {
		return CodeInternal
	}
	return got
}
