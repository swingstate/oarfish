package brokerclient

import "context"

// JournalQuery is what the broker is asked for (ADR 0027): the closed
// arguments of one read. The search text is not among them; it goes to the
// worker on the socket.
type JournalQuery struct {
	Since    string // "15m", "1h", "boot"
	Priority string // "all", "notice", "warning", "error"
	Unit     string // "", "kernel" or a unit name
	Before   string // a cursor, to go on
}

// JournalAPI starts the worker of journal.read, which then connects to the
// service's socket.
type JournalAPI interface {
	JournalRead(ctx context.Context, q JournalQuery, cid string) Code
}

var _ JournalAPI = (*Client)(nil)

var journalCodeSet = setOf([]Code{CodeAccepted, CodeBadRequest, CodeBusy, CodeRateLimited, CodeInternal})

// JournalRead asks for the worker; accepted means it was started. A broker
// that does not know the operation answers bad_request.
func (c *Client) JournalRead(ctx context.Context, q JournalQuery, cid string) Code {
	if !validCorrelationID(cid) {
		return CodeBadRequest
	}
	b, ok := line(map[string]any{"v": protocolVersion, "op": "journal.read", "correlation_id": cid,
		"since": q.Since, "priority": q.Priority, "unit": q.Unit, "before": q.Before})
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
	code, ok = codeIn(m, journalCodeSet)
	if !ok {
		return CodeInternal
	}
	return code
}
