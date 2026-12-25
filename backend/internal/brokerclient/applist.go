package brokerclient

import "context"

// The app list (ADR 0023 A2). A broker of an earlier component set does not
// have the operation and answers operation_unknown.
const OpAppsListAccept = "apps.list_accept"

// The refusals of an accept.
const (
	CodeAppListMissing   Code = "app_list_missing"
	CodeAppListInvalid   Code = "app_list_invalid"
	CodeAppListSignature Code = "app_list_signature"
	CodeAppListOld       Code = "app_list_old"
	CodeAppListConflict  Code = "app_list_conflict"
)

// AppListCodes are the codes the broker may answer to the operation.
var AppListCodes = []Code{CodeSuccess, CodeBadRequest, CodeBusy, CodeRateLimited, CodeTimeout, CodeInternal,
	CodeOperationUnknown, CodeEndedWithoutResult, CodeResultInvalid, "host_unknown",
	CodeAppListMissing, CodeAppListInvalid, CodeAppListSignature, CodeAppListOld, CodeAppListConflict}

var appListCodeSet = setOf(AppListCodes)

// AppListAccept sends apps.list_accept: the root side verifies what the service
// downloaded and keeps it. The second value is retry_after_s with rate_limited.
func (c *Client) AppListAccept(ctx context.Context, cid string) (Code, int) {
	if !validCorrelationID(cid) {
		return CodeInternal, 0
	}
	b, ok := line(head{protocolVersion, OpAppsListAccept, cid})
	if !ok {
		return CodeInternal, 0
	}
	raw, code := c.exchange(ctx, HostnameDeadline, b)
	if code != "" {
		return code, 0
	}
	return decodeShortAnswer(raw, appListCodeSet)
}
