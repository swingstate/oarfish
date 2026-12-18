package brokerclient

import "context"

// Sign-in and control of Tailscale (ADR 0016 T2, T3; G9.2). The operations have
// no argument: a request carries the grant of the administration mode and the
// plugin.

// TailscaleAction is one of the four operations.
type TailscaleAction string

// The actions.
const (
	TailscaleLogin  TailscaleAction = "login_start"
	TailscaleUp     TailscaleAction = "up"
	TailscaleDown   TailscaleAction = "down"
	TailscaleLogout TailscaleAction = "logout"
)

// ControlAPI is what the core needs of the broker to sign in and out, connect
// and disconnect.
type ControlAPI interface {
	Available() bool
	TailscaleControl(ctx context.Context, action TailscaleAction, grant, cid string) Code
}

var _ ControlAPI = (*Client)(nil)

// TailscaleControl sends one of the four operations.
func (c *Client) TailscaleControl(ctx context.Context, action TailscaleAction, grant, cid string) Code {
	switch action {
	case TailscaleLogin, TailscaleUp, TailscaleDown, TailscaleLogout:
	default:
		return CodeInternal
	}
	if !validCorrelationID(cid) || !ValidGrant(grant) {
		return CodeInternal
	}
	b, ok := line(struct {
		head
		Grant  string `json:"grant"`
		Plugin string `json:"plugin"`
	}{head{protocolVersion, "tailscale." + string(action), cid}, grant, tailscalePlugin})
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
	got, ok := codeIn(m, tailscaleCodeSet)
	if !ok {
		return CodeInternal
	}
	return got
}
