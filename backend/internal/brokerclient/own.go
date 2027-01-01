package brokerclient

import (
	"context"
	"encoding/json"
	"slices"
)

// Own containers and the sign-ins at registries (ADR 0023 D, E). The three
// operations that carry what a person wrote only start here; package ownsvc has
// the rest.
const (
	OwnPlan     = "containers.own_plan"
	OwnFolders  = "containers.own_folders"
	OwnSettings = "containers.own_settings"
	RegistrySet = "containers.registry_set"

	CodeUpdateRolledBack Code = "update_rolled_back"
	CodeUpdateFailed     Code = "update_failed"

	CodeRegistryUnknown Code = "registry_unknown"
	CodePlanUnknown     Code = "plan_unknown"

	maxRegistryRows = 8
)

// ImageCodes say why an image did not come or a plan cannot run.
var ImageCodes = []Code{"image_rate_limited", "image_auth_required", "image_login_failed", "image_not_found", "image_arch_mismatch",
	"registry_unreachable", "registry_tls", CodePlanUnknown, "folder_not_readable", "folder_not_writable", CodeRegistryUnknown}

// OwnCodes are the refusals of the worker on the socket.
var OwnCodes = append([]Code{CodeBadRequest, "registry_limit", CodeEngineMissing, CodeEngineOutput, CodeEngineFailed, CodeNoMemoryLimit,
	CodeImageDownload, CodeAppFolder, CodeHardwareSmall, CodeNotEnoughSpace, CodeHostPortInUse, CodeAlreadyInState, CodeContainerGone}, ImageCodes...)

// Registry is one sign-in; the token is never read back.
type Registry struct {
	ID       string `json:"id"`
	Registry string `json:"registry"`
	User     string `json:"user"`
}

// OwnAPI is what the core needs of the broker for own containers.
type OwnAPI interface {
	OwnStart(ctx context.Context, op, grant, cid string) Code
	OwnCreate(ctx context.Context, plan, grant, cid string) Code
	RegistryList(ctx context.Context, cid string) ([]Registry, Code)
	RegistryRemove(ctx context.Context, id, grant, cid string) Code
}

var _ OwnAPI = (*Client)(nil)

type ownRequest struct {
	head
	Grant  string `json:"grant"`
	Plugin string `json:"plugin"`
	Engine string `json:"engine"`
	Plan   string `json:"plan,omitempty"`
	ID     string `json:"id,omitempty"`
}

// OwnStart starts the worker that waits for its input on the socket.
func (c *Client) OwnStart(ctx context.Context, op, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || op != OwnPlan && op != OwnFolders && op != OwnSettings && op != RegistrySet {
		return CodeInternal
	}
	return c.outcome(ctx, ownRequest{head: head{protocolVersion, op, cid}, Grant: grant, Plugin: containersID, Engine: "podman"})
}

// OwnCreate runs a plan. Like a deploy, CodeAccepted means that it runs.
func (c *Client) OwnCreate(ctx context.Context, plan, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || len(plan) != 64 || !isLowerHex(plan) {
		return CodeInternal
	}
	return c.outcome(ctx, ownRequest{head: head{protocolVersion, "containers.own_create", cid}, Grant: grant, Plugin: containersID, Engine: "podman", Plan: plan})
}

// RegistryList asks for the sign-ins.
func (c *Client) RegistryList(ctx context.Context, cid string) ([]Registry, Code) {
	raw, code := c.readContainers(ctx, "containers.registry_list", "podman", "registries", cid)
	if code != CodeSuccess {
		return nil, code
	}
	var l []Registry
	if json.Unmarshal(raw, &l) != nil || l == nil || len(l) > maxRegistryRows ||
		slices.ContainsFunc(l, func(r Registry) bool { return !ValidRegistryID(r.ID) }) {
		return nil, CodeInternal
	}
	return l, CodeSuccess
}

// ValidRegistryID: 32 lowercase hexadecimal digits.
func ValidRegistryID(id string) bool { return len(id) == 32 && isLowerHex(id) }

// RegistryRemove forgets a sign-in.
func (c *Client) RegistryRemove(ctx context.Context, id, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !ValidRegistryID(id) {
		return CodeInternal
	}
	return c.outcome(ctx, ownRequest{head: head{protocolVersion, "containers.registry_remove", cid}, Grant: grant, Plugin: containersID, Engine: "podman", ID: id})
}
