package brokerclient

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// The operations of publishing apps (ADR 0030 V7; PUB1 root side, PUB2 service
// side). Every request names the plugin "publish" that holds the capability
// publish.manage; no request carries a port, an address, a path, an image or
// a line of configuration. The credentials of the extra login (the password,
// the one-time code of a confirmation) travel in the request to the broker
// over its root-only socket and from there in the memory-backed file of the
// fixed rule (D-C183); they are never logged or recorded.
//
// The operations that take longer than one request (setup, on, unlock,
// update, second, secondconfirm) answer accepted and run detached;
// OperationStatus follows them with the same correlation id, as the deploys
// do (PUB2).

const (
	OpPublishStatus        = "publish.status"
	OpPublishSetup         = "publish.setup"
	OpPublishAdd           = "publish.add"
	OpPublishChange        = "publish.change"
	OpPublishRemove        = "publish.remove"
	OpPublishOff           = "publish.off"
	OpPublishOn            = "publish.on"
	OpPublishUnlock        = "publish.unlock"
	OpPublishUpdate        = "publish.update"
	OpPublishSecond        = "publish.second"
	OpPublishSecondConfirm = "publish.secondconfirm"

	// publishPlugin is the plugin every publish operation is made for.
	publishPlugin = "publish"
)

// PublishOps is the closed list of the publish operations.
var PublishOps = []string{
	OpPublishStatus, OpPublishSetup, OpPublishAdd, OpPublishChange, OpPublishRemove, OpPublishOff,
	OpPublishOn, OpPublishUnlock, OpPublishUpdate, OpPublishSecond, OpPublishSecondConfirm,
}

// PublishFollowed are the operations that answer accepted and are followed
// with OperationStatus (PUB2).
var PublishFollowed = []string{
	OpPublishSetup, OpPublishOn, OpPublishUnlock, OpPublishUpdate, OpPublishSecond, OpPublishSecondConfirm,
}

// The codes of the publish operations beyond the common ones (ADR 0030 V5,
// V6, V7, V11; D-C185, D-C186, D-C188).
const (
	CodePublishNameInvalid   Code = "publish_name_invalid"
	CodePublishPasswordWeak  Code = "publish_password_weak"
	CodePublishPasswordSame  Code = "publish_password_same"
	CodePublishAppNever      Code = "publish_app_never"
	CodePublishLoginForced   Code = "publish_login_forced"
	CodePublishNotSetup      Code = "publish_not_setup"
	CodePublishAlreadySetup  Code = "publish_already_setup"
	CodePublishNameTaken     Code = "publish_name_taken"
	CodePublishNotPublished  Code = "publish_not_published"
	CodePublishAppUnknown    Code = "publish_app_unknown"
	CodePublishAppNotUp      Code = "publish_app_not_up"
	CodePublishMemoryLow     Code = "publish_memory_low"
	CodePublishEngineMissing Code = "publish_engine_missing"
	CodePublishFailed        Code = "publish_failed"
	CodePublishOff           Code = "publish_off"
	CodePublishPasswordWrong Code = "publish_password_wrong"
	CodePublishCodeInvalid   Code = "publish_code_invalid"
	CodePublishSecondPending Code = "publish_second_pending"
)

// PublishCodes is the closed set of an answer to a publish operation and of
// the result of a followed one: the common codes, the refusals of V5 to V7
// and D-C185, and the raw words the worker can answer (D-C188 item 4) — the
// engine words, the folder and memory words, and the words of the image pull.
var PublishCodes = []Code{
	CodeSuccess, CodeAccepted, CodeBadRequest, CodeBusy, CodeRateLimited, CodeAlreadyInState, CodePluginsDisabled,
	CodePluginUnknown, CodePluginInactive, CodeCapabilityNotGranted, CodePlatformNotAllowed, CodeAdminRequired,
	CodeJobFailed, CodeTimeout, CodeInternal, CodeOperationUnknown, CodeEndedWithoutResult, CodeResultInvalid,
	CodeHostChanged, CodeHostUnknown, CodeHostNotManaged, CodeOSBusy,
	CodePublishNameInvalid, CodePublishPasswordWeak, CodePublishPasswordSame, CodePublishAppNever, CodePublishLoginForced,
	CodePublishNotSetup, CodePublishAlreadySetup, CodePublishNameTaken, CodePublishNotPublished, CodePublishAppUnknown,
	CodePublishAppNotUp, CodePublishMemoryLow, CodePublishEngineMissing, CodePublishFailed, CodePublishOff,
	CodePublishPasswordWrong, CodePublishCodeInvalid, CodePublishSecondPending,
	CodeEngineMissing, CodeEngineFailed, CodeEngineOutput, CodeImageDownload, CodeNoMemoryLimit, CodeAppFolder,
	CodeNotEnoughSpace,
	"image_rate_limited", "image_auth_required", "image_login_failed", "image_not_found", "image_arch_mismatch",
	"registry_unreachable", "registry_tls",
}

var publishCodeSet = setOf(PublishCodes)

// PublishComponent is the state of one of the two hidden containers (V1,
// V11): whether it runs, and whether its image is the one this version of
// Oarfish names.
type PublishComponent struct {
	Running bool `json:"running"`
	Pinned  bool `json:"pinned"`
}

// PublishApp is one published app (V7, V11): its binding and whether the
// worker sees its container on its port. Class is filled by the broker from
// its table of V5.
type PublishApp struct {
	App   string `json:"app"`
	Sub   string `json:"sub"`
	Login string `json:"login"`
	Class string `json:"class"`
	Up    bool   `json:"up"`
}

// PublishState is the answer of publish.status and of a followed operation
// that ended with success (V7). The provisioning URI of the second factor
// travels in the answer of a setup or a switch on only: it is shown once and
// is in no record or journal line.
type PublishState struct {
	Setup        bool              `json:"setup"`
	Base         string            `json:"base,omitempty"`
	User         string            `json:"user,omitempty"`
	Second       bool              `json:"second"`
	Off          bool              `json:"off"`
	Pending      bool              `json:"pending"`
	Proxy        PublishComponent  `json:"proxy"`
	Login        PublishComponent  `json:"login"`
	Apps         []PublishApp      `json:"apps"`
	Classes      map[string]string `json:"classes,omitempty"`
	Provisioning string            `json:"provisioning,omitempty"`
}

// The forms of the answer, as the broker checks them (V6, V7).
var (
	publishBaseForm = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	publishSubForm  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	publishUserForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,63}$`)
	publishAppForm  = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,63}$`)
)

// valid checks the form of a publish state the broker answered.
func (s PublishState) valid() bool {
	if !s.Setup && (s.Base != "" || s.User != "" || s.Second || s.Off || s.Pending || len(s.Apps) > 0 || s.Provisioning != "") {
		return false
	}
	if s.Setup && (!publishBaseForm.MatchString(s.Base) || !publishUserForm.MatchString(s.User)) {
		return false
	}
	if len(s.Apps) > 64 {
		return false
	}
	seen := map[string]bool{}
	for _, a := range s.Apps {
		if !publishSubForm.MatchString(a.Sub) || a.Sub == "auth" || seen[a.Sub] {
			return false
		}
		seen[a.Sub] = true
		if a.Login != "app" && a.Login != "extra" {
			return false
		}
		if a.Class != "" && a.Class != "own" && a.Class != "own-open" && a.Class != "forced" {
			return false
		}
	}
	if s.Provisioning != "" && (len(s.Provisioning) > 512 || !strings.HasPrefix(s.Provisioning, "otpauth://totp/")) {
		return false
	}
	if len(s.Classes) > 64 {
		return false
	}
	for app, class := range s.Classes {
		if !publishAppForm.MatchString(app) {
			return false
		}
		switch class {
		case "own", "own-open", "forced", "never":
		default:
			return false
		}
	}
	return true
}

// PublishArgs is what a publish operation takes beyond the grant and the
// correlation id. The forms are checked by the broker, which names what is
// wrong; the client only bounds the lengths.
type PublishArgs struct {
	Base     string
	User     string
	Password string
	App      string
	Sub      string
	Login    string
	Code     string
	Second   bool
}

// PublishAPI is what the core needs of the broker for publishing.
// *Client implements it.
type PublishAPI interface {
	Available() bool
	PublishStatus(ctx context.Context, cid string) (PublishState, Code)
	Publish(ctx context.Context, op string, args PublishArgs, grant, cid string) Code
	OperationStatus(ctx context.Context, operation, cid string) (Operation, Code)
}

var _ PublishAPI = (*Client)(nil)

// PublishStatus asks for the state of publishing (V7). It reads with the
// session; no grant.
func (c *Client) PublishStatus(ctx context.Context, cid string) (PublishState, Code) {
	var none PublishState
	if !validCorrelationID(cid) {
		return none, CodeInternal
	}
	b, ok := line(struct {
		head
		Plugin string `json:"plugin"`
	}{head{protocolVersion, OpPublishStatus, cid}, publishPlugin})
	if !ok {
		return none, CodeInternal
	}
	raw, code := c.exchange(ctx, PluginDeadline, b)
	if code != "" {
		return none, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "publish", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return none, CodeInternal
	}
	got, ok := codeIn(m, publishCodeSet)
	// A read never runs detached: accepted is not an answer to it.
	if !ok || got == CodeAccepted || (m["publish"] != nil) != (got == CodeSuccess) {
		return none, CodeInternal
	}
	if got != CodeSuccess {
		return none, got
	}
	st, ok := decodePublishState(m["publish"])
	if !ok {
		return none, CodeInternal
	}
	return st, CodeSuccess
}

// Publish starts one changing operation of publishing. accepted means it runs
// detached and OperationStatus follows it with cid; success means it ended
// inside this request. The grant is the proof of the administration mode.
func (c *Client) Publish(ctx context.Context, op string, args PublishArgs, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !slices.Contains(PublishOps, op) || op == OpPublishStatus {
		return CodeInternal
	}
	if len(args.Base) > 1024 || len(args.User) > 1024 || len(args.Password) > 512 || len(args.App) > 1024 ||
		len(args.Sub) > 1024 || len(args.Login) > 1024 || len(args.Code) > 1024 {
		return CodeInternal
	}
	body := struct {
		head
		Grant    string `json:"grant"`
		Plugin   string `json:"plugin"`
		Base     string `json:"base,omitempty"`
		User     string `json:"user,omitempty"`
		Password string `json:"password,omitempty"`
		App      string `json:"app,omitempty"`
		Sub      string `json:"sub,omitempty"`
		Login    string `json:"login,omitempty"`
		Code     string `json:"code,omitempty"`
		Second   *bool  `json:"second,omitempty"`
	}{Grant: grant, Plugin: publishPlugin}
	body.head = head{protocolVersion, op, cid}
	// Every member of the operation's set goes, also an empty one: the
	// broker refuses a missing member.
	switch op {
	case OpPublishSetup:
		body.Base, body.User, body.Password = args.Base, args.User, args.Password
		body.Second = &args.Second
	case OpPublishAdd:
		body.App, body.Sub, body.Login = args.App, args.Sub, args.Login
	case OpPublishChange:
		body.App, body.Login = args.App, args.Login
	case OpPublishRemove:
		body.App = args.App
	case OpPublishSecond:
		body.Password = args.Password
		body.Second = &args.Second
	case OpPublishSecondConfirm:
		body.Password, body.Code = args.Password, args.Code
	case OpPublishOff, OpPublishOn, OpPublishUnlock, OpPublishUpdate:
	default:
		return CodeInternal
	}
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
	got, ok := codeIn(m, publishCodeSet)
	if !ok {
		return CodeInternal
	}
	return got
}

// decodePublishState checks the member publish again: the bounds of the
// broker.
func decodePublishState(raw json.RawMessage) (PublishState, bool) {
	var s PublishState
	m, ok := strictMembers(raw, []string{"setup", "base", "user", "second", "off", "pending", "proxy", "login", "apps", "classes", "provisioning"})
	if !ok || m["setup"] == nil || m["second"] == nil || m["off"] == nil || m["pending"] == nil || m["proxy"] == nil || m["login"] == nil || m["apps"] == nil || m["classes"] == nil {
		return PublishState{}, false
	}
	if json.Unmarshal(raw, &s) != nil || !s.valid() {
		return PublishState{}, false
	}
	for _, member := range []string{"proxy", "login"} {
		cm, ok := strictMembers(m[member], []string{"running", "pinned"})
		if !ok || len(cm) != 2 {
			return PublishState{}, false
		}
	}
	if s.Apps != nil {
		var raws []json.RawMessage
		if json.Unmarshal(m["apps"], &raws) != nil || len(raws) != len(s.Apps) {
			return PublishState{}, false
		}
		for _, rawApp := range raws {
			am, ok := strictMembers(rawApp, []string{"app", "sub", "login", "class", "up"})
			if !ok || len(am) != 5 {
				return PublishState{}, false
			}
		}
	}
	return s, true
}
