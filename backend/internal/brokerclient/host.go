package brokerclient

import (
	"context"
	"encoding/json"
	"net/netip"
	"regexp"
	"slices"
	"unicode"
	"unicode/utf8"
)

// The host ledger and the operations of Tailscale (ADR 0015 P10 H3, ADR 0016
// T2; G9.1). The ledger is the broker's record of what Oarfish set up or was
// allowed to use; the core only reads it. Nothing of a request is a name of a
// program, a unit or a path.

const (
	opHostLedger      = "host.ledger"
	opTailscaleStatus = "tailscale.status"
	opTailscaleUse    = "tailscale.use"
	opTailscaleAdopt  = "tailscale.adopt"

	// tailscalePlugin is the plugin both operations are made for.
	tailscalePlugin = "tailscale"
)

// The codes of these operations beyond those of the plugin operations.
const (
	CodeEndedWithoutResult         Code = "ended_without_result"
	CodeResultInvalid              Code = "result_invalid"
	CodeHostChanged                Code = "host_changed"
	CodeHostUnknown                Code = "host_unknown"
	CodeHostUseNotConfirmed        Code = "host_use_not_confirmed"
	CodeTailscaleNotInstalled      Code = "tailscale_not_installed"
	CodeTailscaleDaemonUnreachable Code = "tailscale_daemon_unreachable"
	CodeTailscaleOutputInvalid     Code = "tailscale_output_invalid"
	CodeTailscaleCLIFailed         Code = "tailscale_cli_failed"
	CodeTailscaleState             Code = "tailscale_state"
	CodeTailscaleLoginURLInvalid   Code = "tailscale_login_url_invalid"
)

// TailscaleCodes is the closed set of an answer to the operations of
// Tailscale.
var TailscaleCodes = []Code{
	CodeSuccess, CodeBadRequest, CodeBusy, CodeRateLimited, CodeAlreadyInState, CodePluginsDisabled, CodePluginUnknown,
	CodePluginInactive, CodeCapabilityNotGranted, CodePlatformNotAllowed, CodeAdminRequired, CodeJobFailed, CodeTimeout,
	CodeInternal, CodeOperationUnknown, CodeEndedWithoutResult, CodeResultInvalid, CodeHostChanged, CodeHostUnknown,
	CodeHostUseNotConfirmed, CodeTailscaleNotInstalled, CodeTailscaleDaemonUnreachable, CodeTailscaleOutputInvalid,
	CodeTailscaleCLIFailed, CodeTailscaleState, CodeTailscaleLoginURLInvalid, CodeHostNotManaged, CodeOSBusy,
}

var tailscaleCodeSet = setOf(TailscaleCodes)

// loginURLForm is the only login address accepted from the broker.
var loginURLForm = regexp.MustCompile(`^https://login\.tailscale\.com/a/[A-Za-z0-9]{12,32}$`)

// LedgerRow is one entry of host.ledger, without what the core does not use.
type LedgerRow struct {
	Kind   string
	Ref    string
	State  string // managed or in_use
	Plugin string
}

// TailscaleStatus is the answer of tailscale.status: the fields of ADR 0016
// T4. State is the daemon's own word.
type TailscaleStatus struct {
	State     string   `json:"state"`
	Tailnet   string   `json:"tailnet"`
	Node      string   `json:"node"`
	Addresses []string `json:"addresses"`
	Version   string   `json:"version"`
	Health    []string `json:"health"`
	// LoginURL is the address of an open login, empty without one. It is
	// shown to the signed-in person only and is never logged or handed to a
	// plugin (ADR 0016 T3).
	LoginURL string `json:"login_url"`
	// Offline: the daemon runs, but the tailnet does not see the node. The
	// broker leaves it out when false.
	Offline bool `json:"offline"`
}

// HostAPI is what the core needs of the broker for a host object.
type HostAPI interface {
	Available() bool
	HostLedger(ctx context.Context, cid string) ([]LedgerRow, Code)
	// TailscaleStatus reads the daemon's state; the second value is
	// success or the refusal.
	TailscaleStatus(ctx context.Context, cid string) (TailscaleStatus, Code)
	// TailscaleUse records the confirmed use of a foreign Tailscale. It needs
	// the grant of the administration mode.
	TailscaleUse(ctx context.Context, preflight, grant, cid string) Answer
	// TailscaleAdopt takes a foreign Tailscale over, used or not. It needs the
	// grant of the administration mode.
	TailscaleAdopt(ctx context.Context, preflight, grant, cid string) Answer
}

var _ HostAPI = (*Client)(nil)

// HostLedger reads the ledger.
func (c *Client) HostLedger(ctx context.Context, cid string) ([]LedgerRow, Code) {
	if !validCorrelationID(cid) {
		return nil, CodeInternal
	}
	b, ok := line(head{protocolVersion, opHostLedger, cid})
	if !ok {
		return nil, CodeInternal
	}
	raw, code := c.exchange(ctx, StatusDeadline, b)
	if code != "" {
		return nil, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "ledger"})
	if !ok || string(m["v"]) != "1" {
		return nil, CodeInternal
	}
	got, ok := codeIn(m, tailscaleCodeSet)
	if !ok || got == CodeSuccess && m["ledger"] == nil {
		return nil, CodeInternal
	}
	if got != CodeSuccess {
		return nil, got
	}
	var raws []json.RawMessage
	if json.Unmarshal(m["ledger"], &raws) != nil || len(raws) > 64 {
		return nil, CodeInternal
	}
	rows := make([]LedgerRow, 0, len(raws))
	for _, r := range raws {
		rm, ok := strictMembers(r, []string{"kind", "ref", "state", "cid", "plugin", "time"})
		if !ok || len(rm) != 6 {
			return nil, CodeInternal
		}
		var row LedgerRow
		for _, f := range []struct {
			key string
			dst *string
		}{{"kind", &row.Kind}, {"ref", &row.Ref}, {"state", &row.State}, {"plugin", &row.Plugin}} {
			if json.Unmarshal(rm[f.key], f.dst) != nil || len(*f.dst) > 32 {
				return nil, CodeInternal
			}
		}
		if row.State != "managed" && row.State != "in_use" {
			return nil, CodeInternal
		}
		rows = append(rows, row)
	}
	return rows, CodeSuccess
}

// TailscaleStatus sends tailscale.status.
func (c *Client) TailscaleStatus(ctx context.Context, cid string) (TailscaleStatus, Code) {
	var none TailscaleStatus
	if !validCorrelationID(cid) {
		return none, CodeInternal
	}
	b, ok := line(struct {
		head
		Plugin string `json:"plugin"`
	}{head{protocolVersion, opTailscaleStatus, cid}, tailscalePlugin})
	if !ok {
		return none, CodeInternal
	}
	raw, code := c.exchange(ctx, PluginDeadline, b)
	if code != "" {
		return none, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", "tailscale"})
	if !ok || string(m["v"]) != "1" {
		return none, CodeInternal
	}
	got, ok := codeIn(m, tailscaleCodeSet)
	if !ok {
		return none, CodeInternal
	}
	_, has := m["tailscale"]
	if has != (got == CodeSuccess) {
		return none, CodeInternal
	}
	if got != CodeSuccess {
		return none, got
	}
	s, ok := decodeTailscale(m["tailscale"])
	if !ok {
		return none, CodeInternal
	}
	return s, CodeSuccess
}

// decodeTailscale checks the member tailscale again: the bounds of the broker.
func decodeTailscale(raw json.RawMessage) (TailscaleStatus, bool) {
	var s TailscaleStatus
	m, ok := strictMembers(raw, []string{"state", "tailnet", "node", "addresses", "version", "health", "login_url", "offline"})
	want := 7
	if _, has := m["offline"]; has {
		want++
	}
	if !ok || len(m) != want || json.Unmarshal(raw, &s) != nil {
		return TailscaleStatus{}, false
	}
	text := func(v string, most int) bool {
		return utf8.ValidString(v) && utf8.RuneCountInString(v) <= most && !slices.ContainsFunc([]rune(v), unicode.IsControl)
	}
	if !text(s.State, 32) || !text(s.Tailnet, 128) || !text(s.Node, 63) || !text(s.Version, 32) ||
		s.Addresses == nil || len(s.Addresses) > 4 || s.Health == nil || len(s.Health) > 4 ||
		s.LoginURL != "" && (s.State != "NeedsLogin" || !loginURLForm.MatchString(s.LoginURL)) {
		return TailscaleStatus{}, false
	}
	for _, a := range s.Addresses {
		if _, err := netip.ParseAddr(a); err != nil {
			return TailscaleStatus{}, false
		}
	}
	for _, h := range s.Health {
		if !text(h, 200) {
			return TailscaleStatus{}, false
		}
	}
	return s, true
}

// TailscaleUse sends tailscale.use.
func (c *Client) TailscaleUse(ctx context.Context, preflight, grant, cid string) Answer {
	return c.confirmed(ctx, opTailscaleUse, preflight, grant, cid)
}

// TailscaleAdopt sends tailscale.adopt.
func (c *Client) TailscaleAdopt(ctx context.Context, preflight, grant, cid string) Answer {
	return c.confirmed(ctx, opTailscaleAdopt, preflight, grant, cid)
}

// confirmed sends an operation the person confirmed for the facts preflight
// names.
func (c *Client) confirmed(ctx context.Context, op, preflight, grant, cid string) Answer {
	if !validCorrelationID(cid) || !ValidGrant(grant) || len(preflight) != 64 || !isLowerHex(preflight) {
		return Answer{Code: CodeInternal}
	}
	b, ok := line(struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Preflight string `json:"preflight"`
	}{head{protocolVersion, op, cid}, grant, tailscalePlugin, preflight})
	if !ok {
		return Answer{Code: CodeInternal}
	}
	raw, code := c.exchange(ctx, PluginDeadline, b)
	if code != "" {
		return Answer{Code: code}
	}
	m, ok := strictMembers(raw, []string{"v", "code", "host_state", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return Answer{Code: CodeInternal}
	}
	got, ok := codeIn(m, tailscaleCodeSet)
	if !ok {
		return Answer{Code: CodeInternal}
	}
	return Answer{Code: got}
}
