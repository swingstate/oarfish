package brokerclient

// The updates of the operating system (os.state, os.refresh, os.apply,
// os.repair; ADR 0014, class os).

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"time"
)

const (
	OpOSState   = "os.state"
	opOSCheck   = "os.check"
	opOSRefresh = "os.refresh"
	opOSApply   = "os.apply"
	opOSRepair  = "os.repair"

	CodeOSNeedsSystem Code = "os_needs_system"
	CodeOSBroken      Code = "os_broken"
	CodeOSNoFallback  Code = "os_no_fallback"
	CodeOSBootBack    Code = "os_boot_restored"

	// OSDeadline bounds one request; the operations run on after it.
	OSDeadline = 15 * time.Second

	maxOSAnswer   = 80 << 10
	maxOSPackages = 300
)

type OSAction string

const (
	OSRefresh OSAction = "refresh"
	OSApply   OSAction = "apply"
	OSRepair  OSAction = "repair"
)

// OSGroups are the groups an apply names.
var OSGroups = []string{"security", "all", "tailscale", "kernel"}

type OSPackage struct {
	Name  string `json:"name"`
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Bytes uint64 `json:"bytes"`
}

type OSPlan struct {
	V           int         `json:"v"`
	ID          string      `json:"id"`
	CheckedAt   string      `json:"checked_at"`
	RefreshedAt string      `json:"refreshed_at"`
	Incomplete  bool        `json:"incomplete"`
	Broken      bool        `json:"broken"`
	Reboot      bool        `json:"reboot"`
	Boot        string      `json:"boot"`
	Total       int         `json:"total"`
	KeptBack    int         `json:"kept_back"`
	FreeBytes   uint64      `json:"free_bytes"`
	Packages    []OSPackage `json:"packages"`
}

type OSRunning struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

type OSState struct {
	Plan    *OSPlan    `json:"plan,omitempty"`
	Running *OSRunning `json:"running,omitempty"`
}

var (
	osName    = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,99}(:[a-z0-9-]{1,16})?$`)
	osVersion = regexp.MustCompile(`^[A-Za-z0-9.+:~-]{1,100}$`)
)

// OSState reads the plan and what runs.
func (c *Client) OSState(ctx context.Context, cid string) (OSState, Code) {
	var none OSState
	if !validCorrelationID(cid) {
		return none, CodeInternal
	}
	b, ok := line(head{protocolVersion, OpOSState, cid})
	if !ok {
		return none, CodeInternal
	}
	raw, code := c.exchangeUpTo(ctx, OSDeadline, b, maxOSAnswer)
	if code != "" {
		return none, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "os"})
	if !ok || string(m["v"]) != "1" {
		return none, CodeInternal
	}
	got, ok := codeIn(m, packageCodeSet)
	if !ok || (m["os"] != nil) != (got == CodeSuccess) {
		return none, CodeInternal
	}
	if got != CodeSuccess {
		return none, got
	}
	var st OSState
	if json.Unmarshal(m["os"], &st) != nil || !validOSState(st) {
		return none, CodeInternal
	}
	return st, CodeSuccess
}

func validOSState(st OSState) bool {
	if r := st.Running; r != nil && (!validCorrelationID(r.ID) || r.Name != opOSCheck && r.Name != opOSRefresh && r.Name != opOSApply && r.Name != opOSRepair) {
		return false
	}
	p := st.Plan
	if p == nil {
		return true
	}
	if len(p.ID) != 64 || !isLowerHex(p.ID) || len(p.Packages) > maxOSPackages || !slices.Contains([]string{"", "ready", "waiting", "failed", "direct"}, p.Boot) {
		return false
	}
	for _, k := range p.Packages {
		if !osName.MatchString(k.Name) || k.From != "" && !osVersion.MatchString(k.From) || !osVersion.MatchString(k.To) {
			return false
		}
	}
	return true
}

// OSCheck starts the scheduled look of the plugin monitor: the lists are read
// anew and planned, nothing is installed. It needs no grant; the broker refuses
// it while the plugin is off and within 12 hours of the last look.
func (c *Client) OSCheck(ctx context.Context, cid string) Code {
	if !validCorrelationID(cid) {
		return CodeInternal
	}
	return c.packageExchange(ctx, head{protocolVersion, opOSCheck, cid})
}

// OSChange starts one of the three operations. plan and group belong to apply.
func (c *Client) OSChange(ctx context.Context, action OSAction, plan, group, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) {
		return CodeInternal
	}
	body := struct {
		head
		Grant string `json:"grant"`
		Plan  string `json:"plan,omitempty"`
		Group string `json:"group,omitempty"`
	}{Grant: grant, Plan: plan, Group: group}
	op := map[OSAction]string{OSRefresh: opOSRefresh, OSApply: opOSApply, OSRepair: opOSRepair}[action]
	if op == "" || (action == OSApply) != (plan != "" && group != "") || action != OSApply && (plan != "" || group != "") {
		return CodeInternal
	}
	body.head = head{protocolVersion, op, cid}
	return c.packageExchange(ctx, body)
}
