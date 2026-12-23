package brokerclient

import (
	"context"
	"encoding/json"
	"slices"
	"time"
)

// The operations on the containers of an engine (ADR 0019 C4).
const (
	CodeEngineMissing Code = "engine_not_installed"
	CodeEngineOutput  Code = "engine_output_invalid"
	CodeEngineFailed  Code = "engine_cli_failed"
	CodeContainerGone Code = "container_gone"

	containersDeadline = 60 * time.Second
	maxContainerRows   = 64
)

// ContainerEngines are the engines whose containers can be read: Podman, and
// a Docker the person confirmed to use.
var ContainerEngines = []string{"podman", "docker"}

// ContainerSteps is the closed list of steps on a container.
var ContainerSteps = []string{"start", "stop", "restart"}

var containerCodeSet = setOf(append([]Code{CodeEngineMissing, CodeEngineOutput, CodeEngineFailed, CodeContainerGone, CodeHostUseNotConfirmed, CodeHostChanged}, PackageCodes...))

// Container is one container of an engine. Name and image are untrusted text.
type Container struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
	State string `json:"state"`
}

// ContainerList is what the broker answers to containers.list.
type ContainerList struct {
	Rows []Container `json:"rows"`
	More bool        `json:"more"`
}

// ContainerAPI is what the core needs of the broker for the containers.
type ContainerAPI interface {
	Available() bool
	ContainerList(ctx context.Context, engine, cid string) (ContainerList, Code)
	ContainerStep(ctx context.Context, engine, step, id, grant, cid string) Code
	ContainerUse(ctx context.Context, preflight, grant, cid string) Code
}

var _ ContainerAPI = (*Client)(nil)

// ValidContainerID: 64 lowercase hexadecimal digits.
func ValidContainerID(id string) bool { return len(id) == 64 && isLowerHex(id) }

// ContainerList asks for the containers of an engine.
func (c *Client) ContainerList(ctx context.Context, engine, cid string) (ContainerList, Code) {
	var none ContainerList
	if !validCorrelationID(cid) || !slices.Contains(ContainerEngines, engine) {
		return none, CodeInternal
	}
	raw, code := c.containers(ctx, struct {
		head
		Plugin string `json:"plugin"`
		Engine string `json:"engine"`
	}{head{protocolVersion, "containers.list", cid}, containersID, engine})
	if code != "" {
		return none, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", "containers"})
	if !ok || string(m["v"]) != "1" {
		return none, CodeInternal
	}
	got, ok := codeIn(m, containerCodeSet)
	if !ok || (m["containers"] != nil) != (got == CodeSuccess) {
		return none, CodeInternal
	}
	if got != CodeSuccess {
		return none, got
	}
	var l ContainerList
	if json.Unmarshal(m["containers"], &l) != nil || l.Rows == nil || len(l.Rows) > maxContainerRows ||
		slices.ContainsFunc(l.Rows, func(r Container) bool { return !ValidContainerID(r.ID) }) {
		return none, CodeInternal
	}
	return l, CodeSuccess
}

// ContainerStep starts, stops or restarts one container.
func (c *Client) ContainerStep(ctx context.Context, engine, step, id, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !slices.Contains(ContainerEngines, engine) || !slices.Contains(ContainerSteps, step) || !ValidContainerID(id) {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Container string `json:"container"`
	}{head{protocolVersion, "containers." + step, cid}, grant, containersID, engine, id})
}

// outcome sends a request whose answer is a code alone.
func (c *Client) outcome(ctx context.Context, body any) Code {
	raw, code := c.containers(ctx, body)
	if code != "" {
		return code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return CodeInternal
	}
	got, ok := codeIn(m, containerCodeSet)
	if !ok {
		return CodeInternal
	}
	return got
}

// ContainerUse records the confirmed use of a Docker that was there before.
func (c *Client) ContainerUse(ctx context.Context, preflight, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || len(preflight) != 64 || !isLowerHex(preflight) {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Preflight string `json:"preflight"`
	}{head{protocolVersion, "containers.engine_use", cid}, grant, containersID, "docker", preflight})
}

func (c *Client) containers(ctx context.Context, body any) ([]byte, Code) {
	b, ok := line(body)
	if !ok {
		return nil, CodeInternal
	}
	return c.exchange(ctx, containersDeadline, b)
}
