package brokerclient

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
	"github.com/swingstate/oarfish/backend/internal/containerview"
)

// The settings and the log of one container (ADR 0019 A21): content, read
// with the grant of the administration mode.

// ContainerInspect asks what a container is set up with.
func (c *Client) ContainerInspect(ctx context.Context, engine, id, grant, cid string) (*containerview.Details, Code) {
	var d containerview.Details
	code := c.readContent(ctx, "containers.inspect", engine, id, grant, cid, 0, "details", &d)
	if code != CodeSuccess {
		return nil, code
	}
	if !d.Valid() {
		return nil, CodeInternal
	}
	return &d, code
}

// ContainerLogs asks for the last lines a container wrote.
func (c *Client) ContainerLogs(ctx context.Context, engine, id string, lines int, grant, cid string) (*containerview.Log, Code) {
	if !slices.Contains(containerview.LineCounts, lines) {
		return nil, CodeInternal
	}
	var l containerview.Log
	code := c.readContent(ctx, "containers.logs", engine, id, grant, cid, lines, "log", &l)
	if code != CodeSuccess {
		return nil, code
	}
	if !l.Valid() {
		return nil, CodeInternal
	}
	return &l, code
}

func (c *Client) readContent(ctx context.Context, op, engine, id, grant, cid string, lines int, member string, into any) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !slices.Contains(ContainerEngines, engine) || !ValidContainerID(id) {
		return CodeInternal
	}
	raw, code := c.containers(ctx, struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Container string `json:"container"`
		Lines     int    `json:"lines,omitempty"`
	}{head{protocolVersion, op, cid}, grant, containersID, engine, id, lines})
	if code != "" {
		return code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", member})
	if !ok || string(m["v"]) != "1" {
		return CodeInternal
	}
	got, ok := codeIn(m, containerCodeSet)
	if !ok || (m[member] != nil) != (got == CodeSuccess) || got == CodeSuccess && json.Unmarshal(m[member], into) != nil {
		return CodeInternal
	}
	return got
}

// ContainerRecover has the root side finish an update that a power cut left
// open. It answers success when nothing is open and accepted when it started.
func (c *Client) ContainerRecover(ctx context.Context, cid string) Code {
	if !validCorrelationID(cid) {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Plugin string `json:"plugin"`
		Engine string `json:"engine"`
	}{head{protocolVersion, "containers.recover", cid}, containersID, "podman"})
}

// ContainerSettings asks for the settings of an app. The value of a secret
// variable is not in the answer.
func (c *Client) ContainerSettings(ctx context.Context, id, grant, cid string) (*appsettings.View, Code) {
	var v appsettings.View
	code := c.readContent(ctx, "containers.settings", "podman", id, grant, cid, 0, "settings", &v)
	if code != CodeSuccess {
		return nil, code
	}
	if !v.Valid() {
		return nil, CodeInternal
	}
	return &v, code
}

// ContainerSettingsSet changes the settings of an app. CodeAccepted means that
// it runs; its steps and its end are read with OperationStatus and cid.
func (c *Client) ContainerSettingsSet(ctx context.Context, id string, s appsettings.Settings, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !ValidContainerID(id) || !s.Valid() {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant     string               `json:"grant"`
		Plugin    string               `json:"plugin"`
		Engine    string               `json:"engine"`
		Container string               `json:"container"`
		Settings  appsettings.Settings `json:"settings"`
	}{head{protocolVersion, "containers.settings_set", cid}, grant, containersID, "podman", id, s})
}
