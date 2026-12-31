package brokerclient

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
)

// The package operations of Tailscale (ADR 0016 T2, T5; G9.2). A package
// operation outlives a request: its start answers accepted, and the caller
// asks OperationStatus with the same correlation id. A request carries ids of
// 64 hexadecimal digits and nothing that names anything.

const (
	opPackagePlan     = "tailscale.plan"
	opPackageInstall  = "tailscale.install"
	opPackageRemove   = "tailscale.remove"
	opPackagePurge    = "tailscale.purge"
	opOperationStatus = "op.status"

	// The engine operations of the containers plugin (ADR 0019 C4, A1): the
	// same shape as the three above, keyed by an engine id of a closed list.
	opEnginePlan    = "containers.engine_plan"
	opEngineInstall = "containers.engine_install"
	opEngineRemove  = "containers.engine_remove"
	opMemorySwitch  = "containers.memory_switch_on"
	containersID    = "containers"
)

// Engines is the closed list of engines Oarfish may install (ADR 0019 A1).
// The MVP holds Podman only; a request for another is refused here and by the
// broker.
var Engines = []string{"podman"}

// The codes of the package operations beyond those above.
const (
	CodeHostForeignPresent   Code = "host_foreign_present"
	CodeHostNotManaged       Code = "host_not_managed"
	CodeHostPortInUse        Code = "host_port_in_use"
	CodeHostProviderConflict Code = "host_provider_conflict"
	CodeOSBusy               Code = "os_busy"
	CodePackageSourceUnknown Code = "package_source_unknown"
	CodeSourceUnreachable    Code = "source_unreachable"
	CodePackageKeyMismatch   Code = "package_key_mismatch"
	CodeNotEnoughSpace       Code = "not_enough_space"
	CodePlanChanged          Code = "plan_changed"
	CodePackageInstallFailed Code = "package_install_failed"
	CodePartial              Code = "partial"
	CodeOperationNotFound    Code = "operation_not_found"
)

// PackageCodes is the closed set of an answer to the package operations and of
// the result of one.
var PackageCodes = []Code{
	CodeSuccess, CodeAccepted, CodeBadRequest, CodeBusy, CodeRateLimited, CodeAlreadyInState, CodePluginsDisabled, CodePluginUnknown,
	CodePluginInactive, CodeCapabilityNotGranted, CodePlatformNotAllowed, CodeAdminRequired, CodeJobFailed, CodeTimeout,
	CodeInternal, CodeOperationUnknown, CodeEndedWithoutResult, CodeResultInvalid, CodeHostChanged, CodeHostUnknown,
	CodeHostForeignPresent, CodeHostNotManaged, CodeHostPortInUse, CodeHostProviderConflict, CodeOSBusy,
	CodePackageSourceUnknown, CodeSourceUnreachable, CodePackageKeyMismatch, CodeNotEnoughSpace, CodePlanChanged,
	CodePackageInstallFailed, CodePartial, CodeOperationNotFound, CodeOSNeedsSystem, CodeOSBroken, CodeOSNoFallback, CodeOSBootBack,
}

var packageCodeSet = setOf(PackageCodes)

// PackageAction is one of the three package operations.
type PackageAction string

// The actions.
const (
	PackagePlanAction    PackageAction = "plan"
	PackageInstallAction PackageAction = "install"
	PackageRemoveAction  PackageAction = "remove"
	// PackagePurgeAction removes a Tailscale completely, whoever set it up.
	PackagePurgeAction PackageAction = "purge"
	// PackageMemoryAction turns the memory controller on for a managed engine
	// (ADR 0019 A4); it needs a start of the hardware to take effect.
	PackageMemoryAction PackageAction = "memory"
)

// PlanPackage is one package of a plan.
type PlanPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Upgrade bool   `json:"upgrade"`
}

// PackagePlan is what an installation would add.
type PackagePlan struct {
	ID            string        `json:"id"`
	Distribution  string        `json:"distribution"`
	Packages      []PlanPackage `json:"packages"`
	DownloadBytes uint64        `json:"download_bytes"`
	InstalledKiB  uint64        `json:"installed_kib"`
	FreeBytes     uint64        `json:"free_bytes"`
}

// Operation is the step or the end of a package operation. For a followed
// publish operation (PUB2) it carries the publish state once it ended with
// success — among them the provisioning URI of a setup or a switch on, shown
// once and in no record or journal line.
type Operation struct {
	Name    string        `json:"name"`
	Done    bool          `json:"done"`
	Phase   string        `json:"phase"`
	Step    int           `json:"step"`
	Steps   int           `json:"steps"`
	Result  Code          `json:"result,omitempty"`
	Plan    *PackagePlan  `json:"plan,omitempty"`
	Publish *PublishState `json:"publish,omitempty"`
}

// PackageAPI is what the core needs of the broker to install and remove the
// package.
type PackageAPI interface {
	Available() bool
	TailscalePackage(ctx context.Context, action PackageAction, plan, preflight, grant, cid string) Code
	// EnginePackage starts a package operation for a container engine of
	// Engines; purge does not exist for an engine.
	EnginePackage(ctx context.Context, engine string, action PackageAction, plan, preflight, grant, cid string) Code
	OperationStatus(ctx context.Context, operation, cid string) (Operation, Code)
}

var _ PackageAPI = (*Client)(nil)

// TailscalePackage starts a package operation; accepted means it runs, and cid
// names it from then on.
func (c *Client) TailscalePackage(ctx context.Context, action PackageAction, plan, preflight, grant, cid string) Code {
	id := func(s string) bool { return len(s) == 64 && isLowerHex(s) }
	if !validCorrelationID(cid) || !ValidGrant(grant) {
		return CodeInternal
	}
	body := struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Plan      string `json:"plan,omitempty"`
		Preflight string `json:"preflight,omitempty"`
	}{Grant: grant, Plugin: tailscalePlugin}
	switch {
	case action == PackagePlanAction && plan == "" && preflight == "":
		body.head = head{protocolVersion, opPackagePlan, cid}
	case action == PackageInstallAction && id(plan) && id(preflight):
		body.head, body.Plan, body.Preflight = head{protocolVersion, opPackageInstall, cid}, plan, preflight
	case action == PackageRemoveAction && plan == "" && id(preflight):
		body.head, body.Preflight = head{protocolVersion, opPackageRemove, cid}, preflight
	case action == PackagePurgeAction && plan == "" && id(preflight):
		body.head, body.Preflight = head{protocolVersion, opPackagePurge, cid}, preflight
	default:
		return CodeInternal
	}
	return c.packageExchange(ctx, body)
}

// EnginePackage starts the plan, the installation or the removal of a
// container engine.
func (c *Client) EnginePackage(ctx context.Context, engine string, action PackageAction, plan, preflight, grant, cid string) Code {
	id := func(s string) bool { return len(s) == 64 && isLowerHex(s) }
	if !validCorrelationID(cid) || !ValidGrant(grant) || !slices.Contains(Engines, engine) {
		return CodeInternal
	}
	body := struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Plan      string `json:"plan,omitempty"`
		Preflight string `json:"preflight,omitempty"`
	}{Grant: grant, Plugin: containersID, Engine: engine}
	switch {
	case action == PackagePlanAction && plan == "" && preflight == "":
		body.head = head{protocolVersion, opEnginePlan, cid}
	case action == PackageInstallAction && id(plan) && id(preflight):
		body.head, body.Plan, body.Preflight = head{protocolVersion, opEngineInstall, cid}, plan, preflight
	case action == PackageRemoveAction && plan == "" && id(preflight):
		body.head, body.Preflight = head{protocolVersion, opEngineRemove, cid}, preflight
	case action == PackageMemoryAction && plan == "" && id(preflight):
		body.head, body.Preflight = head{protocolVersion, opMemorySwitch, cid}, preflight
	default:
		return CodeInternal
	}
	return c.packageExchange(ctx, body)
}

// packageExchange sends the request of a package operation and reads the code
// of the answer.
func (c *Client) packageExchange(ctx context.Context, body any) Code {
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
	got, ok := codeIn(m, packageCodeSet)
	if !ok || got == CodeSuccess {
		return CodeInternal
	}
	return got
}

// OperationStatus asks for the step or the end of the operation that was
// started with the correlation id operation.
func (c *Client) OperationStatus(ctx context.Context, operation, cid string) (Operation, Code) {
	var none Operation
	if !validCorrelationID(cid) || !validCorrelationID(operation) {
		return none, CodeInternal
	}
	b, ok := line(struct {
		head
		Operation string `json:"operation"`
	}{head{protocolVersion, opOperationStatus, cid}, operation})
	if !ok {
		return none, CodeInternal
	}
	raw, code := c.exchange(ctx, StatusDeadline, b)
	if code != "" {
		return none, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "operation"})
	if !ok || string(m["v"]) != "1" {
		return none, CodeInternal
	}
	got, ok := codeIn(m, packageCodeSet)
	if !ok || (m["operation"] != nil) != (got == CodeSuccess) {
		return none, CodeInternal
	}
	if got != CodeSuccess {
		return none, got
	}
	op, ok := decodeOperation(m["operation"])
	if !ok {
		return none, CodeInternal
	}
	return op, CodeSuccess
}

var (
	operationNames = []string{opPackagePlan, opPackageInstall, opPackageRemove, opPackagePurge, opEnginePlan, opEngineInstall, opEngineRemove, opMemorySwitch,
		"storage.mount", "storage.unmount", "storage.format", "storage.array_create", "storage.array_add", "storage.array_remove", "storage.tool_install", "containers.deploy", "containers.update", "containers.update_back", "containers.update_forget", "containers.remove_data", "containers.own_create", opOSRefresh, opOSApply, opOSRepair,
		OpPublishSetup, OpPublishOn, OpPublishUnlock, OpPublishUpdate, OpPublishSecond, OpPublishSecondConfirm}
	// publishOperationNames are the followed publish operations (PUB2): they
	// have no phases, so their steps are zero.
	publishOperationNames = []string{OpPublishSetup, OpPublishOn, OpPublishUnlock, OpPublishUpdate, OpPublishSecond, OpPublishSecondConfirm}
	// publishResultOps are the followed publish operations whose success
	// answers a publish state (PUB2).
	publishResultOps = []string{OpPublishSetup, OpPublishSecond, OpPublishSecondConfirm}
	phaseWords       = []string{"", "checking", "refreshing", "planning", "installing", "verifying", "removing", "writing",
		"mounting", "unmounting", "preparing", "formatting", "creating", "adding", "dissolving", "downloading", "copying", "starting"}
	packageName    = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,63}$`)
	packageVersion = regexp.MustCompile(`^[A-Za-z0-9.+:~-]{1,64}$`)
	distribution   = regexp.MustCompile(`^[a-z]{1,16} [a-z]{1,16}$`)
)

// decodeOperation checks the member operation again: the bounds of the broker.
func decodeOperation(raw json.RawMessage) (Operation, bool) {
	var o Operation
	m, ok := strictMembers(raw, []string{"name", "done", "phase", "step", "steps", "result", "plan", "publish"})
	if !ok || m["name"] == nil || m["done"] == nil || json.Unmarshal(raw, &o) != nil {
		return Operation{}, false
	}
	publishOp := slices.Contains(publishOperationNames, o.Name)
	stepsOK := o.Steps >= 1 && o.Steps <= 8
	if publishOp {
		stepsOK = o.Steps == 0 && o.Step == 0 && o.Phase == ""
	}
	if !slices.Contains(operationNames, o.Name) || !slices.Contains(phaseWords, o.Phase) || !stepsOK ||
		o.Step < 0 || o.Step > o.Steps || o.Done != (o.Result != "") || o.Done && !packageCodeSet[o.Result] && !storageCodeSet[o.Result] && !containerCodeSet[o.Result] && !publishCodeSet[o.Result] {
		return Operation{}, false
	}
	if (o.Plan != nil) != (o.Done && (o.Name == opPackagePlan || o.Name == opEnginePlan) && o.Result == CodeSuccess) {
		return Operation{}, false
	}
	if (o.Publish != nil) != (o.Done && o.Result == CodeSuccess && slices.Contains(publishResultOps, o.Name)) {
		return Operation{}, false
	}
	if o.Publish != nil {
		if _, ok := decodePublishState(m["publish"]); !ok {
			return Operation{}, false
		}
	}
	if p := o.Plan; p != nil {
		pm, ok := strictMembers(m["plan"], []string{"id", "distribution", "packages", "download_bytes", "installed_kib", "free_bytes"})
		if !ok || len(pm) != 6 || len(p.ID) != 64 || !isLowerHex(p.ID) || !distribution.MatchString(p.Distribution) ||
			len(p.Packages) < 1 || len(p.Packages) > 16 {
			return Operation{}, false
		}
		for _, pk := range p.Packages {
			if !packageName.MatchString(pk.Name) || !packageVersion.MatchString(pk.Version) {
				return Operation{}, false
			}
		}
	}
	return o, true
}
