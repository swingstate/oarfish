package brokerclient

import "context"

// BackupAPI is what the service needs of the broker to make a backup (ADR
// 0022): the start of the worker, which then connects to the service's socket.
type BackupAPI interface {
	BackupCreate(ctx context.Context, grant, cid string) Code
}

var _ BackupAPI = (*Client)(nil)

var backupCodeSet = setOf([]Code{CodeAccepted, CodeAdminRequired, CodeBadRequest, CodeBusy, CodeRateLimited, CodeInternal})

// BackupCreate asks for the worker of backup.create; accepted means it was
// started.
func (c *Client) BackupCreate(ctx context.Context, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) {
		return CodeBadRequest
	}
	b, ok := line(map[string]any{"v": protocolVersion, "op": "backup.create", "correlation_id": cid, "grant": grant})
	if !ok {
		return CodeInternal
	}
	raw, code := c.exchange(ctx, StorageDeadline, b)
	if code != "" {
		return code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return CodeInternal
	}
	code, ok = codeIn(m, backupCodeSet)
	if !ok {
		return CodeInternal
	}
	return code
}
