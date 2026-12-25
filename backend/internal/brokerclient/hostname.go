package brokerclient

import (
	"context"
	"time"

	"github.com/swingstate/oarfish/backend/internal/hostname"
)

// The device name (ADR 0014 A9, ONB2). Three operations of the core, none of a
// plugin. A broker of an earlier component set does not have them: Status
// lists the operations of the broker that runs.
const (
	OpHostnameSet     = "system.hostname_set"
	OpHostnameRevert  = "system.hostname_revert"
	OpHostnameConfirm = "system.hostname_confirm"
)

// The codes of the three operations beside the common ones.
const (
	CodeHostnameInvalid     Code = "hostname_invalid"
	CodeHostnamePending     Code = "hostname_pending"
	CodeHostnameUnsupported Code = "hostname_unsupported"
	CodeHostnameFailed      Code = "hostname_failed"
)

// HostnameCodes are the codes the broker may answer to the three operations.
var HostnameCodes = []Code{CodeSuccess, CodeBadRequest, CodeBusy, CodeRateLimited, CodeAlreadyInState, CodeAdminRequired,
	CodeTimeout, CodeInternal, CodeOperationUnknown, CodeEndedWithoutResult, CodeResultInvalid,
	CodeHostnameInvalid, CodeHostnamePending, CodeHostnameUnsupported, CodeHostnameFailed}

var hostnameCodeSet = setOf(HostnameCodes)

// HostnameDeadline bounds one of the three operations: the worker has 15 s
// for the system's program, and the broker waits for the worker's result.
const HostnameDeadline = 40 * time.Second

// HostnameAPI is what the core needs of the broker to change the device name.
type HostnameAPI interface {
	Available() bool
	Status(ctx context.Context, cid string) (Status, Code)
	HostnameSet(ctx context.Context, name, grant, cid string) (Code, int)
	HostnameRevert(ctx context.Context, cid string) Code
	HostnameConfirm(ctx context.Context, cid string) Code
}

var _ HostnameAPI = (*Client)(nil)

// HostnameSet sends system.hostname_set with the grant of the administration
// mode. A name that does not pass the rule is not sent. The second value is
// retry_after_s with rate_limited.
func (c *Client) HostnameSet(ctx context.Context, name, grant, cid string) (Code, int) {
	if !validCorrelationID(cid) || !ValidGrant(grant) {
		return CodeInternal, 0
	}
	if !hostname.Valid(name) {
		return CodeHostnameInvalid, 0
	}
	b, ok := line(struct {
		head
		Grant string `json:"grant"`
		Name  string `json:"name"`
	}{head{protocolVersion, OpHostnameSet, cid}, grant, name})
	if !ok {
		return CodeInternal, 0
	}
	return c.hostnameExchange(ctx, b)
}

// HostnameRevert sends system.hostname_revert: the name from before the last
// system.hostname_set comes back. It is the core's own and carries no grant.
func (c *Client) HostnameRevert(ctx context.Context, cid string) Code {
	return c.hostnameBare(ctx, OpHostnameRevert, cid)
}

// HostnameConfirm sends system.hostname_confirm: the broker forgets the name
// from before.
func (c *Client) HostnameConfirm(ctx context.Context, cid string) Code {
	return c.hostnameBare(ctx, OpHostnameConfirm, cid)
}

func (c *Client) hostnameBare(ctx context.Context, op, cid string) Code {
	if !validCorrelationID(cid) {
		return CodeInternal
	}
	b, ok := line(head{protocolVersion, op, cid})
	if !ok {
		return CodeInternal
	}
	code, _ := c.hostnameExchange(ctx, b)
	return code
}

func (c *Client) hostnameExchange(ctx context.Context, b []byte) (Code, int) {
	raw, code := c.exchange(ctx, HostnameDeadline, b)
	if code != "" {
		return code, 0
	}
	return decodeHostnameAnswer(raw)
}

// decodeHostnameAnswer is the strict decoder: exactly v (the literal 1), code
// (a word of HostnameCodes) and retry_after_s (a whole number of at least 1,
// with rate_limited and only then). The answer never carries a name.
func decodeHostnameAnswer(raw []byte) (Code, int) { return decodeShortAnswer(raw, hostnameCodeSet) }

// decodeShortAnswer reads an answer of exactly v, code and retry_after_s.
func decodeShortAnswer(raw []byte, codes map[Code]bool) (Code, int) {
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return CodeInternal, 0
	}
	got, ok := codeIn(m, codes)
	if !ok {
		return CodeInternal, 0
	}
	retry, has := m["retry_after_s"]
	if has != (got == CodeRateLimited) {
		return CodeInternal, 0
	}
	n := 0
	if has {
		if n, ok = wholeNumber(retry); !ok || n < 1 {
			return CodeInternal, 0
		}
	}
	return got, n
}
