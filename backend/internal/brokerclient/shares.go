package brokerclient

import (
	"context"
	"regexp"
	"slices"
)

// The network shares of the broker (ADR 0020).

// Share is one share. The password is not part of it and is never read back.
type Share struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Host    string `json:"host"`
	Share   string `json:"share"`
	User    string `json:"user,omitempty"`
	Mounted bool   `json:"mounted,omitempty"`
}

// ShareAction is add, remove, mount or unmount.
type ShareAction string

const (
	ShareAdd     ShareAction = "add"
	ShareRemove  ShareAction = "remove"
	ShareMount   ShareAction = "mount"
	ShareUnmount ShareAction = "unmount"
)

// ShareRequest is one change. Add takes what a person types, the others the id.
type ShareRequest struct {
	Action   ShareAction
	ID       string
	Name     string
	Kind     string
	Host     string
	Share    string
	User     string
	Password string // never logged
	// Plugin is who asks: Backup for a restore, empty for Files.
	Plugin string
}

// SharesAPI is what the service needs of the broker for network shares.
type SharesAPI interface {
	// Shares reads the list for a plugin; empty is Files.
	Shares(ctx context.Context, plugin, cid string) ([]Share, Code)
	ShareChange(ctx context.Context, q ShareRequest, grant, cid string) (code Code, retryAfterS int)
}

var _ SharesAPI = (*Client)(nil)

// ShareCodes are the codes a share operation may end with.
var ShareCodes = []Code{CodeSuccess, CodeAdminRequired, CodeBadRequest, CodeBusy, CodeRateLimited, CodeInternal, "os_busy", "partial",
	"timeout", "ended_without_result", "result_invalid", "job_failed", "name_taken", "name_invalid", "volume_in_use",
	"share_host_not_allowed", "share_unreachable", "share_mount_failed", "share_tool_missing", "share_unknown", "share_failed",
	CodePluginInactive, CodePluginsDisabled, CodePluginUnknown, CodeCapabilityNotGranted, CodePlatformNotAllowed}

var shareCodeSet = setOf(ShareCodes)

var shareName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)

func (s Share) valid() bool {
	return storageID(s.ID) && shareName.MatchString(s.Name) && (s.Kind == "smb" || s.Kind == "nfs") &&
		s.Host != "" && shown(s.Host, 253) && shown(s.Share, 1024) && shown(s.User, 64)
}

// Shares reads the list.
func (c *Client) Shares(ctx context.Context, plugin, cid string) ([]Share, Code) {
	b, ok := line(struct {
		head
		Plugin string `json:"plugin,omitempty"`
	}{head{protocolVersion, "shares.list", cid}, plugin})
	if !ok || !validCorrelationID(cid) {
		return nil, CodeInternal
	}
	raw, code := c.exchangeUpTo(ctx, StorageDeadline, b, maxStorageAnswer)
	if code != "" {
		return nil, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", "shares"})
	if !ok || string(m["v"]) != "1" {
		return nil, CodeInternal
	}
	code, ok = codeIn(m, shareCodeSet)
	if !ok || (m["shares"] != nil) != (code == CodeSuccess) {
		return nil, CodeInternal
	}
	if code != CodeSuccess {
		return nil, code
	}
	var out []Share
	if !decodeStrict(m["shares"], &out) || out == nil || len(out) > 8 || slices.ContainsFunc(out, func(s Share) bool { return !s.valid() }) {
		return nil, CodeInternal
	}
	return out, CodeSuccess
}

// ShareChange runs a change and answers when it has ended.
func (c *Client) ShareChange(ctx context.Context, q ShareRequest, grant, cid string) (Code, int) {
	if !validCorrelationID(cid) || !ValidGrant(grant) {
		return CodeBadRequest, 0
	}
	m := map[string]any{"v": protocolVersion, "op": "shares." + string(q.Action), "correlation_id": cid, "grant": grant}
	if q.Plugin != "" {
		m["plugin"] = q.Plugin
	}
	switch q.Action {
	case ShareAdd:
		m["name"], m["kind"], m["host"], m["share"], m["user"], m["password"] = q.Name, q.Kind, q.Host, q.Share, q.User, q.Password
	case ShareRemove, ShareMount, ShareUnmount:
		if !storageID(q.ID) {
			return CodeBadRequest, 0
		}
		m["id"] = q.ID
	default:
		return CodeBadRequest, 0
	}
	b, ok := line(m)
	if !ok {
		return CodeBadRequest, 0
	}
	raw, code := c.exchange(ctx, StorageDeadline, b)
	if code != "" {
		return code, 0
	}
	a, ok := strictMembers(raw, []string{"v", "code", "retry_after_s"})
	if !ok || string(a["v"]) != "1" {
		return CodeInternal, 0
	}
	code, ok = codeIn(a, shareCodeSet)
	if !ok || (a["retry_after_s"] != nil) != (code == CodeRateLimited) {
		return CodeInternal, 0
	}
	retry := 0
	if code == CodeRateLimited {
		if retry, ok = wholeNumber(a["retry_after_s"]); !ok || retry < 1 {
			return CodeInternal, 0
		}
	}
	return code, retry
}
