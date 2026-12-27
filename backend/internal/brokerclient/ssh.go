package brokerclient

import (
	"context"
	"slices"
)

// SSH access at the broker (ADR 0028 W7).

// SSHAction is the part of the operation name after "ssh.".
type SSHAction string

const (
	SSHState       SSHAction = "state"
	SSHInstall     SSHAction = "install"
	SSHEnable      SSHAction = "enable"
	SSHDisable     SSHAction = "disable"
	SSHPasswordSet SSHAction = "password_set"
)

// Op is the name of the operation in the catalogue.
func (a SSHAction) Op() string { return "ssh." + string(a) }

// SSHActions are all operations; a component set has all of them or none.
var SSHActions = []SSHAction{SSHState, SSHInstall, SSHEnable, SSHDisable, SSHPasswordSet}

// SSHRequest is one request. Login, "on" or "off", is the password sign-in
// wanted (install, password_set); Password is the administrator's, asked again
// for install, enable and allowing passwords.
type SSHRequest struct {
	Action   SSHAction
	Login    string
	Password string // never logged
}

// SSH is what the hardware says about SSH access.
type SSH struct {
	Installed  bool   `json:"installed"`
	Running    bool   `json:"running"`
	Boot       bool   `json:"boot"`
	Password   string `json:"password"` // on, off or unknown
	Key        bool   `json:"key"`
	Installing bool   `json:"installing"`
	Failed     Code   `json:"failed,omitempty"`
}

// SSHAPI is what the service needs of the broker for SSH access.
type SSHAPI interface {
	Available() bool
	Status(ctx context.Context, cid string) (Status, Code)
	SSH(ctx context.Context, q SSHRequest, grant, cid string) (s *SSH, code Code, retryAfterS int)
}

var _ SSHAPI = (*Client)(nil)

// SSHCodes are the codes an operation on SSH access may end with.
var SSHCodes = []Code{CodeSuccess, "accepted", CodeAdminRequired, CodeBadRequest, CodeBusy, CodeRateLimited, CodeInternal, CodeWrongPassword, CodeNotEnrolled, CodeOpenRateLimited, "password_required",
	"already_in_state", "os_busy", "partial", "timeout", "ended_without_result", "result_invalid", "job_failed",
	"ssh_not_installed", "ssh_config_invalid", "ssh_config_overridden", "ssh_no_key", "ssh_failed",
	"host_unknown", "source_unreachable", "not_enough_space", "package_install_failed"}

var sshCodeSet = setOf(SSHCodes)

func (s *SSH) valid() bool {
	return (s.Password == "on" || s.Password == "off" || s.Password == "unknown") && (s.Failed == "" || slices.Contains(SSHCodes, s.Failed))
}

// SSH runs one operation. An installation is answered with "accepted" and no
// state; every other success carries the state.
func (c *Client) SSH(ctx context.Context, q SSHRequest, grant, cid string) (*SSH, Code, int) {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !slices.Contains(SSHActions, q.Action) {
		return nil, CodeBadRequest, 0
	}
	m := map[string]any{"v": protocolVersion, "op": q.Action.Op(), "correlation_id": cid, "grant": grant}
	login := q.Action == SSHInstall || q.Action == SSHPasswordSet
	if login != (q.Login == "on" || q.Login == "off") {
		return nil, CodeBadRequest, 0
	}
	if login {
		m["ssh_password"] = q.Login
	}
	switch q.Action {
	case SSHInstall, SSHEnable:
		if q.Password == "" {
			return nil, "password_required", 0
		}
		m["password"] = q.Password
	case SSHPasswordSet:
		m["password"] = q.Password
	}
	b, ok := line(m)
	if !ok {
		return nil, CodeBadRequest, 0
	}
	raw, code := c.exchangeUpTo(ctx, StorageDeadline, b, maxStorageAnswer)
	if code != "" {
		return nil, code, 0
	}
	r, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", "ssh"})
	if !ok || string(r["v"]) != "1" {
		return nil, CodeInternal, 0
	}
	code, ok = codeIn(r, sshCodeSet)
	if !ok || (r["retry_after_s"] != nil) != (code == CodeRateLimited) {
		return nil, CodeInternal, 0
	}
	if code == CodeRateLimited {
		retry, ok := wholeNumber(r["retry_after_s"])
		if !ok || retry < 1 {
			return nil, CodeInternal, 0
		}
		return nil, code, retry
	}
	if code != CodeSuccess {
		return nil, code, 0
	}
	out := &SSH{}
	if r["ssh"] == nil || !decodeStrict(r["ssh"], out) || !out.valid() {
		return nil, CodeInternal, 0
	}
	return out, code, 0
}
