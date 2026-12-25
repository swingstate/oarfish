package brokerclient

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/unitname"
)

// The broker's status and the operations of the plugin system (ADR 0015 P4,
// P6; the operations of G8.2, their caller in the core is G8.3). Every
// request made for a plugin names it in the member plugin; the core is the
// only caller.

// PluginOp is one operation of the plugin system. Nothing else is sent.
type PluginOp string

const (
	PluginInstall    PluginOp = "plugin.install"
	PluginGrant      PluginOp = "plugin.grant"
	PluginRevoke     PluginOp = "plugin.revoke"
	PluginActivate   PluginOp = "plugin.activate"
	PluginDeactivate PluginOp = "plugin.deactivate"
	PluginRemove     PluginOp = "plugin.remove"
	PluginPurge      PluginOp = "plugin.purge"
	PluginRun        PluginOp = "plugin.run"
	PluginStop       PluginOp = "plugin.stop"
	PluginStopAll    PluginOp = "plugin.stop_all"
	PluginList       PluginOp = "plugin.list"
)

// The codes of the plugin operations (ADR 0011-current section 8, G8.2).
const (
	CodePluginsDisabled      Code = "plugins_disabled"
	CodePluginUnknown        Code = "plugin_unknown"
	CodePluginInactive       Code = "plugin_inactive"
	CodeCapabilityNotGranted Code = "capability_not_granted"
	CodePlatformNotAllowed   Code = "platform_not_allowed"
	CodeOperationUnknown     Code = "operation_unknown"
)

// PluginCodes is the closed set of an answer to a plugin operation.
var PluginCodes = []Code{
	CodeSuccess, CodeBadRequest, CodeAlreadyInState, CodePluginsDisabled, CodePluginUnknown, CodePluginInactive,
	CodeCapabilityNotGranted, CodePlatformNotAllowed, CodeAdminRequired, CodeRateLimited, CodeJobFailed, CodeTimeout,
	CodeStateUnexpected, CodeInternal, CodeOperationUnknown,
}

var pluginCodeSet = setOf(PluginCodes)

// PluginDeadline bounds one plugin operation: plugin.run and plugin.purge
// wait for systemd-run (20 s at the broker), the others for a stop.
const PluginDeadline = 25 * time.Second

// StatusDeadline bounds the status request.
const StatusDeadline = 5 * time.Second

// Status is what the core reads of the broker's status: the operations of
// its catalogue and the emergency switch. PluginSystem is false for a broker
// that does not report the switch (before G8.2).
type Status struct {
	Operations      []string
	PluginsDisabled bool
	PluginSystem    bool
	// AdminMinutes: admin.open takes the member minutes (ADR 0014 A15).
	AdminMinutes bool
}

// adminMinutesCatalogue is the first catalogue whose broker takes minutes.
const adminMinutesCatalogue = 20

// PluginState is one entry of plugin.list.
type PluginState struct {
	ID        string   `json:"id"`
	Installed bool     `json:"installed"`
	Active    bool     `json:"active"`
	Granted   []string `json:"granted"`
	Sandbox   string   `json:"sandbox"`
	// LinkHosts are the hosts a link_external of the plugin may name (G9.2);
	// absent from a broker before it.
	LinkHosts []string `json:"link_hosts,omitempty"`
}

// PluginAPI is what the plugin host needs of the broker.
type PluginAPI interface {
	Available() bool
	Status(ctx context.Context, cid string) (Status, Code)
	PluginList(ctx context.Context, cid string) ([]PluginState, Code)
	// PluginDo sends a plugin operation. caps is for install, grant and revoke,
	// grant for the operations of level Change; RetryAfterS is set with
	// rate_limited.
	PluginDo(ctx context.Context, op PluginOp, id string, caps []string, grant, cid string) Answer
	// DoForPlugin is a service operation made for a plugin.
	DoForPlugin(ctx context.Context, op Op, unit, grant, cid, plugin string) Answer
}

var _ PluginAPI = (*Client)(nil)

var rePluginID = regexp.MustCompile(`^[a-z][a-z0-9]{1,23}$`)
var reCapability = regexp.MustCompile(`^[a-z][a-z._]{1,62}(:[A-Za-z0-9@:._-]{1,64})?$`)
var reLinkHost = regexp.MustCompile(`^[a-z0-9-]{1,63}(\.[a-z0-9-]{1,63}){1,5}$`)

type head struct {
	V             int    `json:"v"`
	Op            string `json:"op"`
	CorrelationID string `json:"correlation_id"`
}

// Status reads the broker's status. Connecting starts the broker (socket
// activation); the core asks only for a viewer or an action.
func (c *Client) Status(ctx context.Context, cid string) (Status, Code) {
	if !validCorrelationID(cid) {
		return Status{}, CodeInternal
	}
	b, ok := line(head{protocolVersion, "status", cid})
	if !ok {
		return Status{}, CodeInternal
	}
	raw, code := c.exchange(ctx, StatusDeadline, b)
	if code != "" {
		return Status{}, code
	}
	s, ok := decodeStatus(raw)
	if !ok {
		return Status{}, CodeInternal
	}
	return s, CodeSuccess
}

var statusKeys = []string{"v", "code", "protocol_min", "protocol_max", "build_id", "power_requested", "busy", "catalogue_version", "operations", "plugins_disabled"}

func decodeStatus(raw []byte) (Status, bool) {
	m, ok := strictMembers(raw, statusKeys)
	if !ok || string(m["v"]) != "1" || string(m["code"]) != `"success"` {
		return Status{}, false
	}
	var s Status
	if ops, has := m["operations"]; has {
		var list []string
		if json.Unmarshal(ops, &list) != nil || len(list) > 256 {
			return Status{}, false
		}
		for _, o := range list {
			if len(o) > 32 {
				return Status{}, false
			}
		}
		s.Operations = list
	}
	if raw, has := m["catalogue_version"]; has {
		n, ok := wholeNumber(raw)
		if !ok {
			return Status{}, false
		}
		s.AdminMinutes = n >= adminMinutesCatalogue
	}
	if pd, has := m["plugins_disabled"]; has {
		var b *bool
		if json.Unmarshal(pd, &b) != nil || b == nil {
			return Status{}, false
		}
		s.PluginsDisabled, s.PluginSystem = *b, true
	}
	return s, true
}

// PluginList reads plugin.list.
func (c *Client) PluginList(ctx context.Context, cid string) ([]PluginState, Code) {
	if !validCorrelationID(cid) {
		return nil, CodeInternal
	}
	b, ok := line(head{protocolVersion, string(PluginList), cid})
	if !ok {
		return nil, CodeInternal
	}
	raw, code := c.exchange(ctx, StatusDeadline, b)
	if code != "" {
		return nil, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "plugins"})
	if !ok || string(m["v"]) != "1" {
		return nil, CodeInternal
	}
	got, ok := codeIn(m, pluginCodeSet)
	if !ok {
		return nil, CodeInternal
	}
	_, has := m["plugins"]
	if got != CodeSuccess {
		if has {
			return nil, CodeInternal
		}
		return nil, got
	}
	list, ok := decodePluginStates(m["plugins"])
	if !ok {
		return nil, CodeInternal
	}
	return list, CodeSuccess
}

func decodePluginStates(raw json.RawMessage) ([]PluginState, bool) {
	if raw == nil {
		return []PluginState{}, true // an empty table: the member is left out
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var list []PluginState
	if dec.Decode(&list) != nil || len(list) > 64 {
		return nil, false
	}
	for _, p := range list {
		if !rePluginID.MatchString(p.ID) || p.Granted == nil || len(p.Granted) > 16 || (p.Active && !p.Installed) || len(p.LinkHosts) > 4 {
			return nil, false
		}
		for _, host := range p.LinkHosts {
			if !reLinkHost.MatchString(host) {
				return nil, false
			}
		}
		for _, g := range p.Granted {
			if !reCapability.MatchString(g) {
				return nil, false
			}
		}
	}
	return list, true
}

// PluginDo sends one plugin operation (not list). A request that does not
// have the shape of its operation is not sent (internal).
func (c *Client) PluginDo(ctx context.Context, op PluginOp, id string, caps []string, grant, cid string) Answer {
	b, ok := pluginRequest(op, id, caps, grant, cid)
	if !ok {
		return Answer{Code: CodeInternal}
	}
	raw, code := c.exchange(ctx, PluginDeadline, b)
	if code != "" {
		return Answer{Code: code}
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return Answer{Code: CodeInternal}
	}
	got, ok := codeIn(m, pluginCodeSet)
	if !ok {
		return Answer{Code: CodeInternal}
	}
	a := Answer{Code: got}
	rawRetry, has := m["retry_after_s"]
	if has != (got == CodeRateLimited) {
		return Answer{Code: CodeInternal}
	}
	if has {
		n, ok := wholeNumber(rawRetry)
		if !ok || n < 1 {
			return Answer{Code: CodeInternal}
		}
		a.RetryAfterS = n
	}
	return a
}

func pluginRequest(op PluginOp, id string, caps []string, grant, cid string) ([]byte, bool) {
	if !validCorrelationID(cid) {
		return nil, false
	}
	h := head{protocolVersion, string(op), cid}
	if op == PluginStopAll {
		return line(h)
	}
	if !rePluginID.MatchString(id) {
		return nil, false
	}
	switch op {
	case PluginRun, PluginStop:
		return line(struct {
			head
			Plugin string `json:"plugin"`
		}{h, id})
	case PluginActivate, PluginDeactivate, PluginRemove, PluginPurge:
		if !ValidGrant(grant) {
			return nil, false
		}
		return line(struct {
			head
			Grant  string `json:"grant"`
			Plugin string `json:"plugin"`
		}{h, grant, id})
	case PluginInstall, PluginGrant, PluginRevoke:
		if !ValidGrant(grant) || caps == nil || len(caps) > 16 {
			return nil, false
		}
		for i, c := range caps {
			if !reCapability.MatchString(c) || slices.Contains(caps[:i], c) {
				return nil, false
			}
		}
		return line(struct {
			head
			Grant        string   `json:"grant"`
			Plugin       string   `json:"plugin"`
			Capabilities []string `json:"capabilities"`
		}{h, grant, id, caps})
	}
	return nil, false
}

// DoForPlugin sends a service operation made for a plugin: the request of Do
// with the member plugin (ADR 0015 P4).
func (c *Client) DoForPlugin(ctx context.Context, op Op, unit, grant, cid, plugin string) Answer {
	if op != OpStart && op != OpStop && op != OpRestart || !unitname.Valid(unit) || !validCorrelationID(cid) ||
		!ValidGrant(grant) || !rePluginID.MatchString(plugin) {
		return Answer{Code: CodeInternal}
	}
	b, ok := line(struct {
		V             int    `json:"v"`
		Op            Op     `json:"op"`
		Unit          string `json:"unit"`
		CorrelationID string `json:"correlation_id"`
		Grant         string `json:"grant"`
		Plugin        string `json:"plugin"`
	}{protocolVersion, op, unit, cid, grant, plugin})
	if !ok {
		return Answer{Code: CodeInternal}
	}
	raw, code := c.exchange(ctx, c.deadline, b)
	if code != "" {
		return Answer{Code: code}
	}
	m, ok := strictMembers(raw, []string{"v", "code", "state", "retry_after_s"})
	if !ok {
		return Answer{Code: CodeInternal}
	}
	if got, ok := codeIn(m, pluginCodeSet); ok && got != CodeSuccess && !codeSet[got] {
		return Answer{Code: got} // a refusal of the check of P4
	}
	a, ok := decodeAnswer(raw)
	if !ok {
		return Answer{Code: CodeInternal}
	}
	return a
}

// strictMembers splits one answer line into its members: one JSON object,
// keys of the list in their exact letter case, each at most once, nothing
// after it.
func strictMembers(line []byte, keys []string) (map[string]json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(line))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, false
	}
	m := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok || !slices.Contains(keys, key) {
			return nil, false
		}
		if _, dup := m[key]; dup {
			return nil, false
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil || string(v) == "null" {
			return nil, false
		}
		m[key] = v
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	return m, true
}
