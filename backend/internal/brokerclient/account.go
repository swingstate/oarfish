package brokerclient

import (
	"context"
	"regexp"
	"slices"
	"strings"
)

// The user of the hardware at the broker (ADR 0021): the link of the
// administrator with one Linux user, and the SSH keys of that user.

// AccountAction is the part of the operation name after "account.".
type AccountAction string

const (
	AccountLinked    AccountAction = "linked"
	AccountUsers     AccountAction = "users"
	AccountLink      AccountAction = "link"
	AccountCreate    AccountAction = "create"
	AccountUnlink    AccountAction = "unlink"
	AccountKeys      AccountAction = "keys"
	AccountKeyAdd    AccountAction = "key_add"
	AccountKeyRemove AccountAction = "key_remove"
)

// Op is the name of the operation in the catalogue.
func (a AccountAction) Op() string { return "account." + string(a) }

// AccountActions are all operations; a component set has all of them or none.
var AccountActions = []AccountAction{AccountLinked, AccountUsers, AccountLink, AccountCreate, AccountUnlink, AccountKeys, AccountKeyAdd, AccountKeyRemove}

// AccountRequest is one request. Link and create take the name, a new key the
// line of its public part and the password, a removal the other two.
type AccountRequest struct {
	Action      AccountAction
	Name        string
	Key         string
	Password    string // never logged
	Fingerprint string
	Revision    string
}

// AccountKey is one key of the linked user.
type AccountKey struct {
	Kind        string `json:"kind"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment"`
	Options     bool   `json:"options,omitempty"`
	Added       bool   `json:"added,omitempty"`
}

// AccountSSH is what the SSH server of the hardware does for that user.
type AccountSSH struct {
	Standard bool `json:"standard"`
	Password bool `json:"password"`
	Limited  bool `json:"limited"`
	Running  bool `json:"running"`
}

// Account is an answer. Name is the linked user; for users it is the name of a
// create that was cut short.
type Account struct {
	Name     string       `json:"name,omitempty"`
	Made     bool         `json:"made,omitempty"`
	Users    []string     `json:"users,omitempty"`
	Password bool         `json:"password,omitempty"`
	Keys     []AccountKey `json:"keys,omitempty"`
	Revision string       `json:"revision,omitempty"`
	Other    bool         `json:"other,omitempty"`
	SSH      *AccountSSH  `json:"ssh,omitempty"`
}

// AccountAPI is what the service needs of the broker for the user of the hardware.
type AccountAPI interface {
	Available() bool
	Status(ctx context.Context, cid string) (Status, Code)
	Account(ctx context.Context, q AccountRequest, grant, cid string) (a *Account, code Code, retryAfterS int)
}

var _ AccountAPI = (*Client)(nil)

// AccountCodes are the codes an operation on the user may end with.
var AccountCodes = []Code{CodeSuccess, CodeAdminRequired, CodeBadRequest, CodeBusy, CodeRateLimited, CodeInternal, CodeWrongPassword, CodeNotEnrolled, CodeOpenRateLimited, "password_required",
	"os_busy", "partial", "timeout", "ended_without_result", "result_invalid", "job_failed", "already_in_state",
	"account_name_invalid", "account_name_taken", "account_user_unknown", "account_linked", "account_not_linked", "account_create_failed",
	"account_home_unsafe", "account_key_invalid", "account_key_weak", "account_keys_changed", "account_keys_full", "account_key_unknown",
	"account_ssh_unsupported", "account_failed"}

var (
	accountCodeSet  = setOf(AccountCodes)
	accountUserForm = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}$`)
	fingerprintForm = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)
	revisionForm    = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

func (a *Account) valid(action AccountAction) bool {
	if a.Name != "" && !accountUserForm.MatchString(a.Name) || len(a.Users) > 32 || len(a.Keys) > 50 {
		return false
	}
	if slices.ContainsFunc(a.Users, func(u string) bool { return !accountUserForm.MatchString(u) }) ||
		slices.ContainsFunc(a.Keys, func(k AccountKey) bool {
			return k.Kind == "" || !shown(k.Kind, 64) || !shown(k.Comment, 64) || !fingerprintForm.MatchString(k.Fingerprint)
		}) {
		return false
	}
	keys := strings.HasPrefix(string(action), "key")
	return keys == (a.SSH != nil) && keys == revisionForm.MatchString(a.Revision)
}

// Account runs one operation and answers when it has ended.
func (c *Client) Account(ctx context.Context, q AccountRequest, grant, cid string) (*Account, Code, int) {
	if !validCorrelationID(cid) || q.Action != AccountLinked && !ValidGrant(grant) {
		return nil, CodeBadRequest, 0
	}
	m := map[string]any{"v": protocolVersion, "op": q.Action.Op(), "correlation_id": cid}
	if q.Action != AccountLinked {
		m["grant"] = grant
	}
	switch q.Action {
	case AccountLinked, AccountUsers, AccountUnlink, AccountKeys:
	case AccountLink, AccountCreate:
		if !accountUserForm.MatchString(q.Name) {
			return nil, "account_name_invalid", 0
		}
		m["name"] = q.Name
	case AccountKeyAdd:
		m["key"], m["password"] = q.Key, q.Password
	case AccountKeyRemove:
		if !fingerprintForm.MatchString(q.Fingerprint) || !revisionForm.MatchString(q.Revision) {
			return nil, CodeBadRequest, 0
		}
		m["fingerprint"], m["revision"] = q.Fingerprint, q.Revision
	default:
		return nil, CodeBadRequest, 0
	}
	b, ok := line(m)
	if !ok {
		return nil, CodeBadRequest, 0
	}
	raw, code := c.exchangeUpTo(ctx, StorageDeadline, b, maxStorageAnswer)
	if code != "" {
		return nil, code, 0
	}
	r, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", "account"})
	if !ok || string(r["v"]) != "1" {
		return nil, CodeInternal, 0
	}
	code, ok = codeIn(r, accountCodeSet)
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
	out := &Account{}
	if q.Action == AccountUnlink {
		return out, code, 0
	}
	if r["account"] == nil || !decodeStrict(r["account"], out) || !out.valid(q.Action) {
		return nil, CodeInternal, 0
	}
	return out, code, 0
}
